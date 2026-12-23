package tenant

import (
	"context"

	"github.com/sourcei/ringi/backend/internal/api"
)

// Handler implements the organisation settings operations of
// api.StrictServerInterface.
type Handler struct{ svc *Appearance }

// NewHandler returns the organisation settings HTTP handler.
func NewHandler(s *Appearance) *Handler { return &Handler{svc: s} }

// GetOrganisationAppearance implements api.StrictServerInterface.
func (h *Handler) GetOrganisationAppearance(ctx context.Context, _ api.GetOrganisationAppearanceRequestObject) (api.GetOrganisationAppearanceResponseObject, error) {
	p, err := h.svc.Palette(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetOrganisationAppearance200JSONResponse{Palette: api.Palette(p)}, nil
}

// UpdateOrganisationAppearance implements api.StrictServerInterface.
func (h *Handler) UpdateOrganisationAppearance(ctx context.Context, r api.UpdateOrganisationAppearanceRequestObject) (api.UpdateOrganisationAppearanceResponseObject, error) {
	p, err := h.svc.SetPalette(ctx, string(r.Body.Palette))
	if err != nil {
		return nil, err
	}
	return api.UpdateOrganisationAppearance200JSONResponse{Palette: api.Palette(p)}, nil
}
