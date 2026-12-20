package db_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/testenv"
)

// tenantlessTables are platform tables that are not tenant-owned
// (organisation_invites precede any tenant; see migration 00015). River's
// river_* tables are also exempt (see isTenantless).
var tenantlessTables = map[string]bool{"goose_db_version": true, "tenants": true, "organisation_invites": true}

func isTenantless(table string) bool {
	return tenantlessTables[table] || strings.HasPrefix(table, "river_")
}

// TestAppRoleCannotBypassRLS guards rule 1: the application role is neither a
// superuser nor BYPASSRLS, and owns no tables.
func TestAppRoleCannotBypassRLS(t *testing.T) {
	env := testenv.Get(t)
	var super, bypass bool
	var user string
	err := env.DB.Pool.QueryRow(context.Background(),
		`SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&user, &super, &bypass)
	if err != nil {
		t.Fatal(err)
	}
	if user != "ringi_app" || super || bypass {
		t.Fatalf("app connects as %q (superuser=%v, bypassrls=%v); want ringi_app without either", user, super, bypass)
	}
	var owned int
	if err := env.DB.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tableowner = current_user`).Scan(&owned); err != nil {
		t.Fatal(err)
	}
	if owned != 0 {
		t.Fatalf("ringi_app owns %d tables; table owners skip non-forced RLS", owned)
	}
}

// TestEveryTableHasTenantRLS fails when a migration adds a table without
// tenant_id, without RLS enabled and forced, or without a policy that uses
// app.tenant_id. Add genuinely tenantless tables to tenantlessTables.
func TestEveryTableHasTenantRLS(t *testing.T) {
	env := testenv.Get(t)
	rows, err := env.DB.Pool.Query(context.Background(), `
		SELECT c.relname, c.relrowsecurity, c.relforcerowsecurity,
		       EXISTS (SELECT 1 FROM information_schema.columns col
		               WHERE col.table_schema = 'public' AND col.table_name = c.relname
		                 AND col.column_name = 'tenant_id' AND col.is_nullable = 'NO' AND col.data_type = 'uuid'),
		       EXISTS (SELECT 1 FROM pg_policies p
		               WHERE p.schemaname = 'public' AND p.tablename = c.relname
		                 AND p.qual LIKE '%app.tenant_id%' AND p.with_check LIKE '%app.tenant_id%')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var name string
		var rls, force, hasTenant, hasPolicy bool
		if err := rows.Scan(&name, &rls, &force, &hasTenant, &hasPolicy); err != nil {
			t.Fatal(err)
		}
		seen++
		if isTenantless(name) {
			continue
		}
		if !hasTenant {
			t.Errorf("table %s: missing tenant_id uuid NOT NULL", name)
		}
		if !rls || !force {
			t.Errorf("table %s: row level security must be ENABLEd and FORCEd (enabled=%v forced=%v)", name, rls, force)
		}
		if !hasPolicy {
			t.Errorf("table %s: no policy using current_setting('app.tenant_id') for USING and WITH CHECK", name)
		}
	}
	if seen < 5 {
		t.Fatalf("expected at least 5 tables, saw %d", seen)
	}
}

func TestTenantIsolation(t *testing.T) {
	env := testenv.Get(t)
	ctx := context.Background()
	now := time.Now().UTC()
	tenantA, tenantB := ids.New(), ids.New()
	userA := ids.New()

	mustTx := func(tenant uuid.UUID, fn func(ctx context.Context, tx pgx.Tx) error) {
		t.Helper()
		if err := env.DB.InTx(ctx, tenant, fn); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		mustTx(id, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO tenants (id, name, slug, created_at, updated_at) VALUES ($1, 'T', $2, $3, $3)`,
				id, "rls-"+id.String()[:8]+id.String()[24:], now)
			return err
		})
	}
	mustTx(tenantA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO users (id, tenant_id, email, full_name, created_at, updated_at) VALUES ($1, $2, 'a@example.com', 'A', $3, $3)`, userA, tenantA, now)
		return err
	})

	t.Run("tenant B sees no tenant A rows", func(t *testing.T) {
		mustTx(tenantB, func(ctx context.Context, tx pgx.Tx) error {
			var users, tenants int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE tenant_id = $1`, tenantA).Scan(&users); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM tenants WHERE id <> $1`, tenantB).Scan(&tenants); err != nil {
				return err
			}
			if users != 0 || tenants != 0 {
				t.Errorf("tenant B saw %d of A's users and %d other tenants", users, tenants)
			}
			return nil
		})
	})

	t.Run("tenant B cannot update or delete tenant A rows", func(t *testing.T) {
		mustTx(tenantB, func(ctx context.Context, tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE users SET full_name = 'pwned' WHERE id = $1`, userA)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("update affected %d rows", tag.RowsAffected())
			}
			tag, err = tx.Exec(ctx, `DELETE FROM users WHERE id = $1`, userA)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 0 {
				t.Errorf("delete affected %d rows", tag.RowsAffected())
			}
			return nil
		})
	})

	t.Run("tenant B cannot insert rows for tenant A", func(t *testing.T) {
		err := env.DB.InTx(ctx, tenantB, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO users (id, tenant_id, email, full_name, created_at, updated_at) VALUES ($1, $2, 'x@example.com', 'X', $3, $3)`, ids.New(), tenantA, now)
			return err
		})
		if err == nil {
			t.Fatal("insert with another tenant's id succeeded")
		}
	})

	t.Run("no tenant context sees nothing", func(t *testing.T) {
		var n int
		if err := env.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("query without tenant context returned %d users", n)
		}
	})

	t.Run("tenant setting does not leak to the next transaction", func(t *testing.T) {
		mustTx(tenantA, func(context.Context, pgx.Tx) error { return nil })
		var setting *string
		if err := env.DB.Pool.QueryRow(ctx, `SELECT nullif(current_setting('app.tenant_id', true), '')`).Scan(&setting); err != nil {
			t.Fatal(err)
		}
		if setting != nil {
			t.Fatalf("app.tenant_id leaked outside the transaction: %q", *setting)
		}
	})

	t.Run("audit log is append-only for the app role", func(t *testing.T) {
		mustTx(tenantA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO audit_events (id, tenant_id, occurred_at, actor_type, action, entity_type) VALUES ($1, $2, $3, 'system', 'test', 'test')`, ids.New(), tenantA, now)
			return err
		})
		for _, stmt := range []string{`UPDATE audit_events SET action = 'x'`, `DELETE FROM audit_events`} {
			err := env.DB.InTx(ctx, tenantA, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, stmt)
				return err
			})
			if err == nil {
				t.Errorf("%q succeeded; audit_events must be append-only", stmt)
			}
		}
	})

	t.Run("InTx requires a tenant", func(t *testing.T) {
		if err := env.DB.InTx(ctx, uuid.Nil, func(context.Context, pgx.Tx) error { return nil }); !errors.Is(err, db.ErrNoTenant) {
			t.Fatalf("got %v, want ErrNoTenant", err)
		}
	})
}
