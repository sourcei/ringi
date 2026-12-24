// Package about serves the server's version and where its source code is.
//
// Ringi is AGPL-3.0. Section 13 requires anyone who runs a modified version
// for others over a network to offer those users its source; the web app
// links to SourceURL on every page so operators can meet that by pointing it
// at their fork.
package about

import (
	"context"

	"github.com/sourcei/ringi/backend/internal/api"
)

// Handler implements the about endpoint. It holds no tenant data.
type Handler struct {
	version   string
	sourceURL string
}

// NewHandler returns a Handler for the given release and source address.
func NewHandler(version, sourceURL string) *Handler {
	return &Handler{version: version, sourceURL: sourceURL}
}

// GetAbout returns the version and source address.
func (h *Handler) GetAbout(_ context.Context, _ api.GetAboutRequestObject) (api.GetAboutResponseObject, error) {
	return api.GetAbout200JSONResponse{Version: h.version, SourceUrl: h.sourceURL}, nil
}
