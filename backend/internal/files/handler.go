package files

import (
	"context"
	"errors"
	"io"

	"github.com/sourcei/ringi/backend/internal/api"
)

// Handler implements the file operations of api.StrictServerInterface.
type Handler struct{ svc *Service }

// NewHandler returns the files HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

// UploadFile stores one multipart file.
func (h *Handler) UploadFile(ctx context.Context, r api.UploadFileRequestObject) (api.UploadFileResponseObject, error) {
	var purpose string
	for {
		part, err := r.Body.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, ErrEmpty
		}
		if err != nil {
			return nil, ErrEmpty
		}
		switch part.FormName() {
		case "purpose":
			b, _ := io.ReadAll(io.LimitReader(part, 64))
			purpose = string(b)
		case "file":
			f, err := h.svc.Upload(ctx, purpose, part.FileName(), part)
			if err != nil {
				return nil, err
			}
			return api.UploadFile201JSONResponse{Id: f.ID, FileName: f.Name, ContentType: f.ContentType, SizeBytes: f.Size, CreatedAt: f.CreatedAt}, nil
		}
	}
}
