// Package files stores uploaded files: bytes in the configured storage
// driver, metadata in the files table. Modules that attach files (leave)
// check their own permissions, then open files through this package.
package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/files/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/platform/storage"
)

// Purposes.
const PurposeLeaveAttachment = "leave_attachment"

// Errors.
var (
	ErrNotFound    = problem.New(http.StatusNotFound, "not_found", "File not found")
	ErrTooLarge    = problem.New(http.StatusRequestEntityTooLarge, "file_too_large", "The file is too large")
	ErrBadType     = problem.New(http.StatusUnsupportedMediaType, "file_type_not_allowed", "Upload a PDF, JPEG, PNG or WebP file")
	ErrEmpty       = problem.Validation(problem.FieldError{Field: "file", Code: "required"})
	ErrNotYourFile = problem.Validation(problem.FieldError{Field: "attachment_id", Code: "invalid"})
)

// Allowed types are detected from the bytes, never trusted from the client.
var allowed = []string{"application/pdf", "image/jpeg", "image/png", "image/webp"}

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Service stores and opens files.
type Service struct {
	db      *db.DB
	store   storage.Store
	clock   clock.Clock
	audit   Auditor
	maxSize int64
}

// NewService returns a file service.
func NewService(d *db.DB, s storage.Store, c clock.Clock, a Auditor, maxSize int64) *Service {
	return &Service{db: d, store: s, clock: c, audit: a, maxSize: maxSize}
}

// File is stored file metadata.
type File struct {
	ID          uuid.UUID
	OwnerUserID uuid.UUID
	Purpose     string
	Name        string
	ContentType string
	Size        int64
	CreatedAt   time.Time
}

func fromRow(r store.File) File {
	return File{ID: r.ID, OwnerUserID: r.OwnerUserID, Purpose: r.Purpose, Name: r.FileName, ContentType: r.ContentType, Size: r.SizeBytes, CreatedAt: r.CreatedAt}
}

// Upload stores a file owned by the caller. The bytes are written before the
// metadata commits; an orphaned object after a failed commit is harmless.
func (s *Service) Upload(ctx context.Context, purpose, name string, r io.Reader) (File, error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return File{}, err
	}
	if purpose != PurposeLeaveAttachment {
		return File{}, problem.Validation(problem.FieldError{Field: "purpose", Code: "invalid"})
	}
	data, err := io.ReadAll(io.LimitReader(r, s.maxSize+1))
	if err != nil {
		return File{}, err
	}
	if len(data) == 0 {
		return File{}, ErrEmpty
	}
	if int64(len(data)) > s.maxSize {
		return File{}, ErrTooLarge
	}
	ct := http.DetectContentType(data)
	if i := strings.Index(ct, ";"); i >= 0 {
		ct = ct[:i]
	}
	if !slices.Contains(allowed, ct) {
		return File{}, ErrBadType
	}
	name = cleanName(name, ct)
	sum := sha256.Sum256(data)
	id := ids.New()
	key := p.TenantID.String() + "/" + purpose + "/" + id.String()
	if err := s.store.Put(ctx, key, bytes.NewReader(data), int64(len(data)), ct); err != nil {
		return File{}, err
	}
	var out File
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).CreateFile(ctx, store.CreateFileParams{ID: id, TenantID: p.TenantID, OwnerUserID: p.UserID, Purpose: purpose,
			FileName: name, ContentType: ct, SizeBytes: int64(len(data)), Sha256: sum[:], StorageKey: key, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		out = fromRow(row)
		return s.audit.Record(ctx, tx, audit.Event{Action: "file.uploaded", EntityType: "file", EntityID: id,
			Data: map[string]any{"purpose": purpose, "size": len(data), "content_type": ct}})
	})
	return out, err
}

// cleanName keeps a safe display name with an extension matching the type.
func cleanName(name, ct string) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	base = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`"/\<>:|?*`, r) {
			return -1
		}
		return r
	}, base)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem == "" || stem == "." {
		stem = "attachment"
	}
	if len(stem) > 200 {
		stem = stem[:200]
	}
	ext := ".bin"
	if exts, _ := mime.ExtensionsByType(ct); len(exts) > 0 {
		ext = exts[0]
		for _, e := range exts {
			if e == ".jpg" || e == ".pdf" || e == ".png" || e == ".webp" {
				ext = e
			}
		}
	}
	return stem + ext
}

// CheckAttachable verifies a file belongs to a user and has a purpose, within tx.
func (s *Service) CheckAttachable(ctx context.Context, tx pgx.Tx, id, ownerUserID uuid.UUID, purpose string) error {
	f, err := store.New(tx).GetFile(ctx, id)
	if db.IsNoRows(err) || (err == nil && (f.OwnerUserID != ownerUserID || f.Purpose != purpose)) {
		return ErrNotYourFile
	}
	return err
}

// Meta returns file metadata within tx.
func (s *Service) Meta(ctx context.Context, tx pgx.Tx, id uuid.UUID) (File, error) {
	f, err := store.New(tx).GetFile(ctx, id)
	if db.IsNoRows(err) {
		return File{}, ErrNotFound
	}
	return fromRow(f), err
}

// Open returns a file's bytes. Callers check permission first, within tx.
func (s *Service) Open(ctx context.Context, tx pgx.Tx, id uuid.UUID) (File, io.ReadCloser, error) {
	f, err := store.New(tx).GetFile(ctx, id)
	if db.IsNoRows(err) {
		return File{}, nil, ErrNotFound
	}
	if err != nil {
		return File{}, nil, err
	}
	r, err := s.store.Get(ctx, f.StorageKey)
	if errors.Is(err, storage.ErrNotFound) {
		return File{}, nil, ErrNotFound
	}
	return fromRow(f), r, err
}
