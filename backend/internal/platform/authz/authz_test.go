package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

func TestPrincipalRoles(t *testing.T) {
	p := Principal{Roles: []Role{RoleEmployee, RoleManager}}
	if !p.Has(RoleManager) || p.Has(RoleHRAdmin) {
		t.Fatal("Has")
	}
	if err := p.RequireAny(RoleHRAdmin, RoleManager); err != nil {
		t.Fatalf("RequireAny allowed role: %v", err)
	}
	if err := p.RequireAny(RoleHRAdmin, RoleTenantAdmin); !errors.Is(err, problem.ErrForbidden) {
		t.Fatalf("RequireAny = %v, want ErrForbidden", err)
	}
	if err := (Principal{}).RequireAny(RoleEmployee); err == nil {
		t.Fatal("principal without roles passed")
	}
}

func TestPrincipalContext(t *testing.T) {
	if _, err := MustFromContext(context.Background()); !errors.Is(err, problem.ErrUnauthorized) {
		t.Fatalf("got %v, want ErrUnauthorized", err)
	}
	ctx := WithPrincipal(context.Background(), Principal{Roles: []Role{RoleEmployee}})
	if p, err := MustFromContext(ctx); err != nil || !p.Has(RoleEmployee) {
		t.Fatal("principal not round-tripped")
	}
	for _, r := range AllRoles {
		if !r.Valid() {
			t.Fatalf("%s invalid", r)
		}
	}
	if Role("superuser").Valid() {
		t.Fatal("unknown role valid")
	}
}
