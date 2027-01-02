// Package planner implements project boards: columns and the issues in them.
// Projects and their members belong to the timesheet module and are read
// through the Projects interface.
package planner

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/planner/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Column categories.
const (
	CategoryTodo       = "todo"
	CategoryInProgress = "in_progress"
	CategoryDone       = "done"
)

// doneWindow is how long finished issues stay on the board.
const doneWindow = 14 * 24 * time.Hour

// Errors.
var (
	ErrNotFound       = problem.New(http.StatusNotFound, "not_found", "Not found")
	ErrArchived       = problem.New(http.StatusConflict, "project_archived", "This project is archived and can no longer change")
	ErrColumnNotEmpty = problem.New(http.StatusConflict, "column_not_empty", "Move the issues out of a column before removing it")
)

// Project is a project as boards show it.
type Project struct {
	ID            uuid.UUID
	Key           string
	Name          string
	TrackTime     bool
	Code          *string
	Description   *string
	ClientID      *uuid.UUID
	ClientName    *string
	BudgetMinutes *int32
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ArchivedAt    *time.Time
}

// Member is someone on a project.
type Member struct {
	ID   uuid.UUID
	Name string
	Code string
	Lead bool
}

// Access is a project and what the caller is on it.
type Access struct {
	Project Project
	Lead    bool // leads it, or is HR
	Self    *uuid.UUID
}

// Projects reads projects and their members.
type Projects interface {
	// Access returns a project the caller is on (HR: any), else not found.
	Access(ctx context.Context, tx pgx.Tx, p authz.Principal, id uuid.UUID) (Access, error)
	List(ctx context.Context, tx pgx.Tx, p authz.Principal, archived bool, pg page.Request) (items []Project, next *string, canCreate bool, err error)
	Members(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]Member, error)
	// Names returns employees' names, including people who left.
	Names(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Service implements the planner.
type Service struct {
	db       *db.DB
	clock    clock.Clock
	projects Projects
	audit    Auditor
	policy   Policy
}

// NewService returns a planner service.
func NewService(d *db.DB, c clock.Clock, projects Projects, a Auditor) *Service {
	return &Service{db: d, clock: c, projects: projects, audit: a}
}

type txFunc func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error

func (s *Service) tx(ctx context.Context, fn txFunc) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		err := fn(ctx, tx, store.New(tx), p)
		if db.IsNoRows(err) {
			return ErrNotFound
		}
		return err
	})
}

// writable returns the caller's access to a project that can still change.
func (s *Service) writable(ctx context.Context, tx pgx.Tx, p authz.Principal, projectID uuid.UUID) (Access, error) {
	a, err := s.projects.Access(ctx, tx, p, projectID)
	if err == nil && a.Project.ArchivedAt != nil {
		err = ErrArchived
	}
	return a, err
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, action, entity string, id uuid.UUID, data map[string]any) error {
	return s.audit.Record(ctx, tx, audit.Event{Action: "planner." + action, EntityType: entity, EntityID: id, Data: data})
}
