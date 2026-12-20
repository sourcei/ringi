// Package crypto implements field-level encryption with per-tenant keys
// (rule 12): bank details and government ids are sealed with AES-256-GCM.
//
// Envelope encryption: each tenant has a random 256-bit data key stored in
// tenant_keys, wrapped (AES-GCM) by the process master key from config. Field
// ciphertexts bind additional data (tenant, table, column, row) so a value
// cannot be copied to another row or tenant and still decrypt.
package crypto

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sourcei/ringi/backend/internal/platform/db"
)

const (
	formatV1 = 1
	keyLen   = 32
)

// ErrDecrypt is returned when a ciphertext cannot be opened.
var ErrDecrypt = errors.New("crypto: cannot decrypt value")

// Keyring seals and opens tenant field values.
type Keyring struct {
	master cipher.AEAD
	// previous master keys, tried when unwrapping during a key rotation.
	previous []cipher.AEAD
	db       *db.DB
	mu       sync.RWMutex
	cache    map[uuid.UUID]cipher.AEAD
}

// NewKeyring returns a keyring using a 32-byte master key. New tenant keys
// are created in their own committed transaction on d, so a caller's rollback
// can never discard a key that values were already sealed with.
//
// previous master keys (during a rotation) are tried when unwrapping a tenant
// key; new keys are always wrapped with masterKey. See RotateMasterKey.
func NewKeyring(masterKey []byte, d *db.DB, previous ...[]byte) (*Keyring, error) {
	aead, err := masterAEAD(masterKey)
	if err != nil {
		return nil, err
	}
	k := &Keyring{master: aead, db: d, cache: map[uuid.UUID]cipher.AEAD{}}
	for _, p := range previous {
		a, err := masterAEAD(p)
		if err != nil {
			return nil, err
		}
		k.previous = append(k.previous, a)
	}
	return k, nil
}

func masterAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != keyLen {
		return nil, fmt.Errorf("crypto: master key must be %d bytes", keyLen)
	}
	return newGCM(key)
}

func keyAAD(tenantID uuid.UUID) []byte { return []byte("tenant-key:" + tenantID.String()) }

// unwrap opens a wrapped tenant key with the master key, or a previous one.
// current reports whether the current master key opened it.
func unwrap(wrapped []byte, tenantID uuid.UUID, master cipher.AEAD, previous []cipher.AEAD) (raw []byte, current bool, err error) {
	for i, m := range append([]cipher.AEAD{master}, previous...) {
		ns := m.NonceSize()
		if len(wrapped) < ns {
			return nil, false, ErrDecrypt
		}
		if raw, err := m.Open(nil, wrapped[:ns], wrapped[ns:], keyAAD(tenantID)); err == nil {
			return raw, i == 0, nil
		}
	}
	return nil, false, ErrDecrypt
}

func wrap(raw []byte, tenantID uuid.UUID, master cipher.AEAD) ([]byte, error) {
	nonce := make([]byte, master.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return master.Seal(append([]byte{}, nonce...), nonce, raw, keyAAD(tenantID)), nil
}

// RotateMasterKey re-wraps every tenant key with newKey. It needs a
// connection as the schema owner, because the app role may not update
// tenant_keys. Keys already wrapped with newKey are skipped, so it is safe to
// run again after an interruption. A tenant whose key none of the given keys
// opens is reported in the returned error and the rest are still re-wrapped.
// It returns how many keys it re-wrapped.
func RotateMasterKey(ctx context.Context, owner *pgxpool.Pool, newKey []byte, oldKeys ...[]byte) (int, error) {
	k, err := NewKeyring(newKey, nil, oldKeys...)
	if err != nil {
		return 0, err
	}
	rows, err := owner.Query(ctx, `SELECT id FROM tenants ORDER BY id`)
	if err != nil {
		return 0, err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, id := range tenants {
		err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
				return err
			}
			var wrapped []byte
			err := tx.QueryRow(ctx, `SELECT wrapped_key FROM tenant_keys WHERE tenant_id = $1 FOR UPDATE`, id).Scan(&wrapped)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // no encrypted fields yet
			}
			if err != nil {
				return err
			}
			raw, current, err := unwrap(wrapped, id, k.master, k.previous)
			if err != nil {
				return fmt.Errorf("tenant %s: no given master key opens its key: %w", id, err)
			}
			if current {
				return nil
			}
			rewrapped, err := wrap(raw, id, k.master)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE tenant_keys SET wrapped_key = $2, key_version = key_version + 1 WHERE tenant_id = $1`, id, rewrapped); err != nil {
				return err
			}
			n++
			return nil
		})
		if errors.Is(err, ErrDecrypt) {
			failed = append(failed, err)
			continue
		}
		if err != nil {
			return n, err
		}
	}
	return n, errors.Join(failed...)
}

// AAD builds additional authenticated data for a field.
func AAD(table, column string, rowID uuid.UUID) string {
	return table + "." + column + ":" + rowID.String()
}

// Seal encrypts plaintext for the transaction's tenant.
func (k *Keyring) Seal(ctx context.Context, tx pgx.Tx, plaintext []byte, aad string) ([]byte, error) {
	tenantID, aead, err := k.tenantKey(ctx, tx)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append([]byte{formatV1}, nonce...)
	return aead.Seal(out, nonce, plaintext, []byte(tenantID.String()+"|"+aad)), nil
}

// Open decrypts a value sealed for the transaction's tenant.
func (k *Keyring) Open(ctx context.Context, tx pgx.Tx, ciphertext []byte, aad string) ([]byte, error) {
	tenantID, aead, err := k.tenantKey(ctx, tx)
	if err != nil {
		return nil, err
	}
	ns := aead.NonceSize()
	if len(ciphertext) < 1+ns || ciphertext[0] != formatV1 {
		return nil, ErrDecrypt
	}
	pt, err := aead.Open(nil, ciphertext[1:1+ns], ciphertext[1+ns:], []byte(tenantID.String()+"|"+aad))
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

// SealString is Seal for strings.
func (k *Keyring) SealString(ctx context.Context, tx pgx.Tx, s, aad string) ([]byte, error) {
	return k.Seal(ctx, tx, []byte(s), aad)
}

// OpenString is Open for strings.
func (k *Keyring) OpenString(ctx context.Context, tx pgx.Tx, ct []byte, aad string) (string, error) {
	b, err := k.Open(ctx, tx, ct, aad)
	return string(b), err
}

func (k *Keyring) tenantKey(ctx context.Context, tx pgx.Tx) (uuid.UUID, cipher.AEAD, error) {
	tenantID, ok := db.TenantID(ctx)
	if !ok {
		return uuid.Nil, nil, db.ErrNoTenant
	}
	k.mu.RLock()
	aead, ok := k.cache[tenantID]
	k.mu.RUnlock()
	if ok {
		return tenantID, aead, nil
	}

	var wrapped []byte
	err := tx.QueryRow(ctx, `SELECT wrapped_key FROM tenant_keys WHERE tenant_id = $1`, tenantID).Scan(&wrapped)
	if errors.Is(err, pgx.ErrNoRows) {
		wrapped, err = k.createKey(ctx, tenantID)
	}
	if err != nil {
		return uuid.Nil, nil, fmt.Errorf("crypto: load tenant key: %w", err)
	}
	raw, _, err := unwrap(wrapped, tenantID, k.master, k.previous)
	if err != nil {
		return uuid.Nil, nil, fmt.Errorf("crypto: unwrap tenant key (wrong master key?): %w", ErrDecrypt)
	}
	aead, err = newGCM(raw)
	if err != nil {
		return uuid.Nil, nil, err
	}
	k.mu.Lock()
	k.cache[tenantID] = aead
	k.mu.Unlock()
	return tenantID, aead, nil
}

func (k *Keyring) createKey(ctx context.Context, tenantID uuid.UUID) ([]byte, error) {
	raw := make([]byte, keyLen)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	wrapped, err := wrap(raw, tenantID, k.master)
	if err != nil {
		return nil, err
	}
	var stored []byte
	// Separate transaction: committed before any value is sealed with the key.
	// A concurrent creator may win; keep whichever row exists.
	err = k.db.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_keys (tenant_id, wrapped_key, key_version, created_at)
			VALUES ($1, $2, 1, now()) ON CONFLICT (tenant_id) DO NOTHING`, tenantID, wrapped); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT wrapped_key FROM tenant_keys WHERE tenant_id = $1`, tenantID).Scan(&stored)
	})
	return stored, err
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Last4 returns the last four characters of s for masked display.
func Last4(s string) string {
	r := []rune(s)
	if len(r) <= 4 {
		return string(r)
	}
	return string(r[len(r)-4:])
}
