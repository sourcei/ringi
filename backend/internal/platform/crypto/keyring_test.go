package crypto_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sourcei/ringi/backend/internal/platform/crypto"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/testenv"
)

func newTenant(t *testing.T, d *db.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	err := d.InTx(context.Background(), id, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO tenants (id, name, slug, created_at, updated_at) VALUES ($1, 'K', $2, $3, $3)`,
			id, "k-"+id.String()[:8], time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestKeyringRoundTripAndIsolation(t *testing.T) {
	env := testenv.Get(t)
	master := []byte("0123456789abcdef0123456789abcdef")
	k, err := crypto.NewKeyring(master, env.DB)
	if err != nil {
		t.Fatal(err)
	}
	ta, tb := newTenant(t, env.DB), newTenant(t, env.DB)
	row := uuid.New()
	aad := crypto.AAD("employee_bank_accounts", "account_number_enc", row)

	var ct []byte
	err = env.DB.InTx(context.Background(), ta, func(ctx context.Context, tx pgx.Tx) error {
		ct, err = k.SealString(ctx, tx, "1234567890", aad)
		if err != nil {
			return err
		}
		if bytes.Contains(ct, []byte("1234567890")) {
			t.Error("ciphertext contains plaintext")
		}
		got, err := k.OpenString(ctx, tx, ct, aad)
		if got != "1234567890" {
			t.Errorf("round trip = %q", got)
		}
		if _, err := k.OpenString(ctx, tx, ct, crypto.AAD("employee_bank_accounts", "account_number_enc", uuid.New())); !errors.Is(err, crypto.ErrDecrypt) {
			t.Errorf("opened with another row's AAD: %v", err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Tenant B cannot read tenant A's key row, and A's ciphertext does not open as B.
	err = env.DB.InTx(context.Background(), tb, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tenant_keys WHERE tenant_id = $1`, ta).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Error("tenant B can see tenant A's key")
		}
		if _, err := k.OpenString(ctx, tx, ct, aad); !errors.Is(err, crypto.ErrDecrypt) {
			t.Errorf("tenant B opened tenant A's value: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// A fresh keyring (process restart) with the same master key still opens
	// the value; a different master key does not.
	k2, _ := crypto.NewKeyring(master, env.DB)
	k3, _ := crypto.NewKeyring([]byte("ffffffffffffffffffffffffffffffff"), env.DB)
	err = env.DB.InTx(context.Background(), ta, func(ctx context.Context, tx pgx.Tx) error {
		if got, err := k2.OpenString(ctx, tx, ct, aad); err != nil || got != "1234567890" {
			t.Errorf("after restart: %q %v", got, err)
		}
		if _, err := k3.OpenString(ctx, tx, ct, aad); !errors.Is(err, crypto.ErrDecrypt) {
			t.Errorf("wrong master key opened value: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A key created inside a transaction that rolls back must survive, otherwise
// the cached key would differ from the one stored later.
func TestKeyringKeySurvivesCallerRollback(t *testing.T) {
	env := testenv.Get(t)
	master := []byte("0123456789abcdef0123456789abcdef")
	k, _ := crypto.NewKeyring(master, env.DB)
	ta := newTenant(t, env.DB)
	aad := crypto.AAD("t", "c", uuid.New())
	var ct []byte
	rollback := errors.New("rollback")
	err := env.DB.InTx(context.Background(), ta, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		ct, err = k.SealString(ctx, tx, "secret", aad)
		if err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	fresh, _ := crypto.NewKeyring(master, env.DB)
	err = env.DB.InTx(context.Background(), ta, func(ctx context.Context, tx pgx.Tx) error {
		got, err := fresh.OpenString(ctx, tx, ct, aad)
		if got != "secret" {
			t.Errorf("value sealed before rollback no longer opens: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLast4(t *testing.T) {
	if crypto.Last4("AB12") != "AB12" || crypto.Last4("1234567") != "4567" || crypto.Last4("12") != "12" {
		t.Fatal("Last4")
	}
}

func TestRotateMasterKey(t *testing.T) {
	env := testenv.Get(t)
	ctx := context.Background()
	oldKey := []byte("old-master-key-0123456789abcdef!")
	newKey := []byte("new-master-key-0123456789abcdef!")
	k, _ := crypto.NewKeyring(oldKey, env.DB)
	ta := newTenant(t, env.DB)
	aad := crypto.AAD("t", "c", uuid.New())
	var ct []byte
	if err := env.DB.InTx(ctx, ta, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		ct, err = k.SealString(ctx, tx, "IBAN-123", aad)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	open := func(k *crypto.Keyring) (string, error) {
		var got string
		err := env.DB.InTx(ctx, ta, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			got, err = k.OpenString(ctx, tx, ct, aad)
			return err
		})
		return got, err
	}

	// During the switch the app runs with the new key and the old as previous.
	during, _ := crypto.NewKeyring(newKey, env.DB, oldKey)
	if got, err := open(during); err != nil || got != "IBAN-123" {
		t.Fatalf("with previous key: %q %v", got, err)
	}

	owner, err := pgxpool.New(ctx, env.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	// Other tests' tenants use other master keys; those are reported, but
	// must not stop this tenant from being re-wrapped.
	mine := func(err error) bool { return err != nil && strings.Contains(err.Error(), ta.String()) }
	if _, err := crypto.RotateMasterKey(ctx, owner, newKey, oldKey); mine(err) {
		t.Fatal(err)
	}
	// Running again is a no-op for this tenant.
	if _, err := crypto.RotateMasterKey(ctx, owner, newKey, oldKey); mine(err) {
		t.Fatal(err)
	}

	// Afterwards the new key alone opens the value and the old one doesn't.
	after, _ := crypto.NewKeyring(newKey, env.DB)
	if got, err := open(after); err != nil || got != "IBAN-123" {
		t.Fatalf("new key after rotation: %q %v", got, err)
	}
	stale, _ := crypto.NewKeyring(oldKey, env.DB)
	if _, err := open(stale); !errors.Is(err, crypto.ErrDecrypt) {
		t.Fatalf("old key still opens after rotation: %v", err)
	}
	// A wrong old key is reported, not silently skipped.
	other := newTenant(t, env.DB)
	k2, _ := crypto.NewKeyring([]byte("third-key-0123456789abcdef012345"), env.DB)
	if err := env.DB.InTx(ctx, other, func(ctx context.Context, tx pgx.Tx) error {
		_, err := k2.SealString(ctx, tx, "x", aad)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := crypto.RotateMasterKey(ctx, owner, newKey, oldKey); err == nil || !strings.Contains(err.Error(), other.String()) {
		t.Fatalf("a tenant key no given key opens was not reported: %v", err)
	}
}
