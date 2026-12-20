// Package db owns the PostgreSQL pool and tenant-scoped transactions.
//
// Every query against tenant-owned tables must run inside InTx, which sets
// app.tenant_id for the transaction (the set_config(..., true) form of SET
// LOCAL) so that row-level security policies apply.
package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNoTenant is returned when a tenant transaction is requested without a tenant.
var ErrNoTenant = errors.New("db: no tenant in context")

// DB wraps a pgx pool.
type DB struct {
	Pool *pgxpool.Pool
}

// Open connects to PostgreSQL and verifies the connection.
func Open(ctx context.Context, url string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db: parse url: %w", err)
	}
	// Rule 6: instants are UTC. Decode timestamptz in UTC regardless of the
	// server's local zone so API responses are stable.
	cfg.AfterConnect = func(_ context.Context, c *pgx.Conn) error {
		c.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("db: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return &DB{Pool: pool}, nil
}

// Close closes the pool.
func (d *DB) Close() { d.Pool.Close() }

type tenantKey struct{}

// WithTenantID returns a context carrying the tenant id.
func WithTenantID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, tenantKey{}, id)
}

// TenantID returns the tenant id from ctx.
func TenantID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(tenantKey{}).(uuid.UUID)
	return id, ok && id != uuid.Nil
}

// InTx runs fn in a transaction scoped to tenantID. The context passed to fn
// carries the tenant id. The transaction commits if fn returns nil.
func (d *DB) InTx(ctx context.Context, tenantID uuid.UUID, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenant
	}
	ctx = WithTenantID(ctx, tenantID)
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", tenantID.String()); err != nil {
			return fmt.Errorf("db: set tenant: %w", err)
		}
		return fn(ctx, tx)
	})
}

// InContextTx is InTx using the tenant from ctx.
func (d *DB) InContextTx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx) error) error {
	id, ok := TenantID(ctx)
	if !ok {
		return ErrNoTenant
	}
	return d.InTx(ctx, id, fn)
}

// IsUniqueViolation reports whether err is a unique constraint violation,
// optionally on the named constraint.
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return constraint == "" || pgErr.ConstraintName == constraint
}

// IsNoRows reports whether err means no row matched.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// ConstraintError returns the SQLSTATE code and constraint name of a
// PostgreSQL error, or empty strings.
func ConstraintError(err error) (code, constraint string) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return "", ""
	}
	return pgErr.Code, pgErr.ConstraintName
}

// IsForeignKeyViolation reports whether err is a foreign key violation.
func IsForeignKeyViolation(err error) bool {
	code, _ := ConstraintError(err)
	return code == "23503"
}
