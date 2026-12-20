package attendance

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
)

// ComputeSweepArgs is a periodic platform job that queues one attendance job per
// active tenant.
type ComputeSweepArgs struct{}

// Kind implements river.JobArgs.
func (ComputeSweepArgs) Kind() string { return "attendance.compute_sweep" }

// PlatformJob marks the sweep as cross-tenant (it only lists tenant ids).
func (ComputeSweepArgs) PlatformJob() bool { return true }

// ComputeArgs recomputes attendance for one tenant.
type ComputeArgs struct {
	jobs.TenantArgs
}

// Kind implements river.JobArgs.
func (ComputeArgs) Kind() string { return "attendance.compute" }

// InsertOpts dedupes per tenant within an hour.
func (ComputeArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}

// ComputeSweepWorker fans out attendance jobs.
type ComputeSweepWorker struct {
	river.WorkerDefaults[ComputeSweepArgs]
	DB *db.DB
}

// Work lists tenants and enqueues one job each.
func (w *ComputeSweepWorker) Work(ctx context.Context, _ *river.Job[ComputeSweepArgs]) error {
	tenants, err := jobs.ActiveTenants(ctx, w.DB.Pool)
	if err != nil || len(tenants) == 0 {
		return err
	}
	params := make([]river.InsertManyParams, 0, len(tenants))
	for _, t := range tenants {
		params = append(params, river.InsertManyParams{Args: ComputeArgs{TenantArgs: jobs.TenantArgs{TenantID: t}}})
	}
	_, err = river.ClientFromContext[pgx.Tx](ctx).InsertMany(ctx, params)
	return err
}

// ComputeWorker runs one tenant's attendance days inside its transaction.
type ComputeWorker struct {
	river.WorkerDefaults[ComputeArgs]
	DB      *db.DB
	Service *Service
}

// Timeout allows large tenants time to finish.
func (w *ComputeWorker) Timeout(*river.Job[ComputeArgs]) time.Duration { return 10 * time.Minute }

// Work recomputes recent days whose shifts have ended.
func (w *ComputeWorker) Work(ctx context.Context, job *river.Job[ComputeArgs]) error {
	return w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		res, err := w.Service.RunDaily(ctx, tx)
		if err == nil && res.Days > 0 {
			slog.InfoContext(ctx, "attendance computed", "tenant_id", job.Args.TenantID, "people", res.People, "days", res.Days)
		}
		return err
	})
}
