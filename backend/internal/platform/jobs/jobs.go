// Package jobs wraps River (Postgres-backed job queue) so that background work
// is tenant-scoped exactly like HTTP requests.
//
//   - Tenant job args embed TenantArgs, so every job carries tenant_id.
//   - Enqueuer.EnqueueTx inserts the job in the caller's transaction: the job
//     exists only if the state change commits. It refuses to enqueue a job for
//     a tenant other than the transaction's.
//   - The worker's tenant middleware reads tenant_id from the job and puts it on
//     the context, so workers call db.InContextTx and row-level security applies.
//   - Platform-wide jobs (no tenant) implement PlatformJob.
//
// River's own tables are platform tables without RLS.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
)

// TenantArgs is embedded in the args of every tenant-scoped job.
type TenantArgs struct {
	TenantID uuid.UUID `json:"tenant_id"`
}

// JobTenantID returns the job's tenant.
func (a TenantArgs) JobTenantID() uuid.UUID { return a.TenantID }

// TenantJob is a River job that belongs to one tenant.
type TenantJob interface {
	river.JobArgs
	JobTenantID() uuid.UUID
}

// PlatformJob marks job args that are not tenant-scoped (e.g. maintenance
// that spans tenants). Implement it with a method returning true.
type PlatformJob interface {
	river.JobArgs
	PlatformJob() bool
}

// Errors.
var (
	ErrTenantMismatch = errors.New("jobs: job tenant does not match the transaction's tenant")
	ErrNoTenant       = errors.New("jobs: tenant job has no tenant_id")
)

// Client is the River client type used by Ringi.
type Client = river.Client[pgx.Tx]

// NewInsertOnlyClient returns a client that can enqueue but not work jobs
// (used by the API process).
func NewInsertOnlyClient(pool *pgxpool.Pool, log *slog.Logger) (*Client, error) {
	return river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: log})
}

// NewWorkerClient returns a client that works jobs from the given queues.
// Platform job kinds are listed so the tenant middleware lets them through.
func NewWorkerClient(pool *pgxpool.Pool, log *slog.Logger, workers *river.Workers, queues map[string]river.QueueConfig, platformKinds ...string) (*Client, error) {
	platform := map[string]bool{}
	for _, k := range platformKinds {
		platform[k] = true
	}
	return river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger:     log,
		Queues:     queues,
		Workers:    workers,
		Middleware: []rivertype.Middleware{&tenantMiddleware{platform: platform}},
	})
}

// Enqueuer inserts tenant jobs transactionally.
type Enqueuer struct {
	client *Client
}

// NewEnqueuer wraps a River client.
func NewEnqueuer(c *Client) *Enqueuer { return &Enqueuer{client: c} }

// SetClient sets the client after construction (the worker builds services,
// and their workers, before its client exists).
func (e *Enqueuer) SetClient(c *Client) { e.client = c }

// EnqueueTx inserts args within tx. ctx must carry the transaction's tenant
// (as passed by db.InTx), and it must equal the job's tenant.
func (e *Enqueuer) EnqueueTx(ctx context.Context, tx pgx.Tx, args TenantJob, opts *river.InsertOpts) error {
	txTenant, ok := db.TenantID(ctx)
	if !ok {
		return db.ErrNoTenant
	}
	if args.JobTenantID() != txTenant {
		return fmt.Errorf("%w (%s)", ErrTenantMismatch, args.Kind())
	}
	_, err := e.client.InsertTx(ctx, tx, args, opts)
	return err
}

// EnqueuePlatformTx inserts a platform job within tx.
func (e *Enqueuer) EnqueuePlatformTx(ctx context.Context, tx pgx.Tx, args PlatformJob, opts *river.InsertOpts) error {
	_, err := e.client.InsertTx(ctx, tx, args, opts)
	return err
}

// tenantMiddleware puts the job's tenant on the worker context.
type tenantMiddleware struct {
	river.WorkerMiddlewareDefaults
	platform map[string]bool
}

func (m *tenantMiddleware) Work(ctx context.Context, job *rivertype.JobRow, doInner func(context.Context) error) error {
	ctx = authz.AsSystem(ctx)
	if m.platform[job.Kind] {
		return doInner(ctx)
	}
	var env struct {
		TenantID uuid.UUID `json:"tenant_id"`
	}
	if err := json.Unmarshal(job.EncodedArgs, &env); err != nil || env.TenantID == uuid.Nil {
		// Retrying will not help: cancel so it surfaces as a failed job.
		return river.JobCancel(fmt.Errorf("%w (kind %s, job %d)", ErrNoTenant, job.Kind, job.ID))
	}
	return doInner(db.WithTenantID(ctx, env.TenantID))
}

// ActiveTenants lists active tenant ids, for platform jobs that fan out into
// one tenant job each. It reveals ids only (see active_tenant_ids()).
func ActiveTenants(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT active_tenant_ids()`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
