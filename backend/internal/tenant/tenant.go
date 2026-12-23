// Package tenant owns the tenants table.
package tenant

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/tenant/store"
)

// Tenant is an organisation using Ringi.
type Tenant struct {
	ID        uuid.UUID
	Name      string
	Slug      string
	TimeZone  string
	Locale    string
	Status    string
	Palette   string
	CreatedAt time.Time
}

// CreateParams are the inputs for creating a tenant.
type CreateParams struct {
	ID       uuid.UUID
	Name     string
	Slug     string
	TimeZone string
	Locale   string
}

// Errors.
var (
	ErrSlugTaken = problem.New(http.StatusConflict, "tenant_slug_taken", "This tenant identifier is already in use")
	ErrNotFound  = problem.New(http.StatusNotFound, "tenant_not_found", "Tenant not found")
)

// Service manages tenants.
type Service struct {
	db    *db.DB
	clock clock.Clock
}

// NewService returns a tenant service.
func NewService(d *db.DB, c clock.Clock) *Service { return &Service{db: d, clock: c} }

// Create inserts a tenant inside tx. The transaction must already be scoped to
// p.ID (the new tenant), which the RLS WITH CHECK clause enforces.
func (s *Service) Create(ctx context.Context, tx pgx.Tx, p CreateParams) (Tenant, error) {
	row, err := store.New(tx).CreateTenant(ctx, store.CreateTenantParams{
		ID: p.ID, Name: p.Name, Slug: p.Slug, TimeZone: p.TimeZone, Locale: p.Locale, CreatedAt: s.clock.Now(),
	})
	if db.IsUniqueViolation(err, "tenants_slug_key") {
		return Tenant{}, ErrSlugTaken
	}
	if err != nil {
		return Tenant{}, err
	}
	return fromRow(row), nil
}

// Get returns the tenant visible in tx (i.e. the current tenant only).
func (s *Service) Get(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Tenant, error) {
	row, err := store.New(tx).GetTenant(ctx, id)
	if db.IsNoRows(err) {
		return Tenant{}, ErrNotFound
	}
	if err != nil {
		return Tenant{}, err
	}
	return fromRow(row), nil
}

// ResolveSlug maps an active tenant's slug to its id without a tenant context.
func (s *Service) ResolveSlug(ctx context.Context, slug string) (uuid.UUID, error) {
	id, err := store.New(s.db.Pool).ResolveTenantSlug(ctx, slug)
	if db.IsNoRows(err) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func fromRow(r store.Tenant) Tenant {
	return Tenant{ID: r.ID, Name: r.Name, Slug: r.Slug, TimeZone: r.TimeZone, Locale: r.Locale, Status: r.Status, Palette: r.Palette, CreatedAt: r.CreatedAt}
}
