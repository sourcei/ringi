package app_test

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/sourcei/ringi/backend/internal/platform/testenv"
	"github.com/sourcei/ringi/backend/migrations"
)

// TestPlannerMigrationBackfill upgrades a database that already has projects,
// as an owner that is not a superuser and so is subject to forced RLS.
func TestPlannerMigrationBackfill(t *testing.T) {
	env := testenv.Get(t)
	ctx := context.Background()
	open := func(user *url.Userinfo, name string) *sql.DB {
		t.Helper()
		u, err := url.Parse(env.OwnerURL)
		if err != nil {
			t.Fatal(err)
		}
		if user != nil {
			u.User = user
		}
		u.Path = "/" + name
		d, err := sql.Open("pgx", u.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	exec := func(d *sql.DB, q string, args ...any) {
		t.Helper()
		if _, err := d.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	root := open(nil, "ringi")
	exec(root, `CREATE ROLE mig_owner LOGIN PASSWORD 'mig-test-password'`)
	exec(root, `CREATE DATABASE mig_test OWNER mig_owner`)
	super := open(nil, "mig_test")
	exec(super, `ALTER SCHEMA public OWNER TO mig_owner`)
	owner := open(url.UserPassword("mig_owner", "mig-test-password"), "mig_test")

	p, err := goose.NewProvider(goose.DialectPostgres, owner, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 21); err != nil {
		t.Fatal(err)
	}
	exec(super, `INSERT INTO tenants (id, name, slug, created_at, updated_at)
		SELECT gen_random_uuid(), s, s, now(), now() FROM unnest(ARRAY['one', 'two']) s`)
	for i, label := range []string{"Portal|PRT", "Prt site|PRT", "2024 plan|", "計画|", "X|"} {
		name, code, _ := strings.Cut(label, "|")
		exec(super, `INSERT INTO projects (id, tenant_id, name, code, created_at, updated_at)
			SELECT gen_random_uuid(), id, $1, nullif($2, ''), now() + make_interval(secs => $3), now() FROM tenants WHERE slug = 'one'`, name, code, i)
	}
	exec(super, `INSERT INTO projects (id, tenant_id, name, created_at, updated_at) SELECT gen_random_uuid(), id, 'PRT', now(), now() FROM tenants WHERE slug = 'two'`)

	if _, err := p.UpTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	var keys string
	if err := super.QueryRowContext(ctx, `SELECT string_agg(key, ',' ORDER BY t.slug, p.created_at) FROM projects p JOIN tenants t ON t.id = p.tenant_id`).Scan(&keys); err != nil {
		t.Fatal(err)
	}
	if keys != "PRT,PRT2,PLAN,PRJ,PRJ2,PRT" {
		t.Fatalf("keys: %s", keys)
	}
	var columns int
	var forced bool
	if err := super.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM issue_columns), (SELECT relforcerowsecurity FROM pg_class WHERE relname = 'projects')`).Scan(&columns, &forced); err != nil {
		t.Fatal(err)
	}
	if columns != 24 || !forced {
		t.Fatalf("columns %d (want 24), RLS forced on projects: %v", columns, forced)
	}
	if _, err := p.DownTo(ctx, 21); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 22); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
