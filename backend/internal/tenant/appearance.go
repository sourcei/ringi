package tenant

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/tenant/store"
)

// Palettes the web app knows. The database CHECK constraint matches.
const (
	PaletteSlate = "slate"
	PalettePaper = "paper"
)

// Auditor records audit events in the caller's transaction.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Appearance manages the organisation's appearance settings.
type Appearance struct {
	db     *db.DB
	clock  clock.Clock
	audit  Auditor
	policy Policy
}

// NewAppearance returns the appearance service.
func NewAppearance(d *db.DB, c clock.Clock, a Auditor) *Appearance {
	return &Appearance{db: d, clock: c, audit: a}
}

// Palette returns the current organisation's default palette.
func (s *Appearance) Palette(ctx context.Context) (palette string, err error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return "", err
	}
	if err := s.policy.CanReadAppearance(p); err != nil {
		return "", err
	}
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).GetTenant(ctx, p.TenantID)
		if db.IsNoRows(err) {
			return ErrNotFound
		}
		palette = row.Palette
		return err
	})
	return palette, err
}

// SetPalette changes the organisation's default palette and records it.
func (s *Appearance) SetPalette(ctx context.Context, palette string) (string, error) {
	if palette != PaletteSlate && palette != PalettePaper {
		return "", problem.Validation(problem.FieldError{Field: "palette", Code: "invalid"})
	}
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return "", err
	}
	if err := s.policy.CanManageAppearance(p); err != nil {
		return "", err
	}
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		before, err := q.GetTenant(ctx, p.TenantID)
		if db.IsNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		row, err := q.UpdateTenantPalette(ctx, store.UpdateTenantPaletteParams{ID: p.TenantID, Palette: palette, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{
			Action: "organisation.appearance.updated", EntityType: "tenant", EntityID: row.ID,
			Data: map[string]any{"palette": row.Palette, "previous_palette": before.Palette},
		})
	})
	return palette, err
}
