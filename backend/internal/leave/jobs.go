package leave

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
)

// AccrualSweepArgs is a periodic platform job that queues one accrual job per
// active tenant.
type AccrualSweepArgs struct{}

// Kind implements river.JobArgs.
func (AccrualSweepArgs) Kind() string { return "leave.accrual_sweep" }

// PlatformJob marks the sweep as cross-tenant (it only lists tenant ids).
func (AccrualSweepArgs) PlatformJob() bool { return true }

// AccrueArgs runs accruals for one tenant.
type AccrueArgs struct {
	jobs.TenantArgs
}

// Kind implements river.JobArgs.
func (AccrueArgs) Kind() string { return "leave.accrue" }

// InsertOpts dedupes per tenant within an hour.
func (AccrueArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Hour}}
}

// AccrualSweepWorker fans out accrual jobs.
type AccrualSweepWorker struct {
	river.WorkerDefaults[AccrualSweepArgs]
	DB *db.DB
}

// Work lists tenants and enqueues one job each.
func (w *AccrualSweepWorker) Work(ctx context.Context, _ *river.Job[AccrualSweepArgs]) error {
	tenants, err := jobs.ActiveTenants(ctx, w.DB.Pool)
	if err != nil || len(tenants) == 0 {
		return err
	}
	params := make([]river.InsertManyParams, 0, len(tenants))
	for _, t := range tenants {
		params = append(params, river.InsertManyParams{Args: AccrueArgs{TenantArgs: jobs.TenantArgs{TenantID: t}}})
	}
	_, err = river.ClientFromContext[pgx.Tx](ctx).InsertMany(ctx, params)
	return err
}

// AccrueWorker runs one tenant's accruals inside its transaction.
type AccrueWorker struct {
	river.WorkerDefaults[AccrueArgs]
	DB      *db.DB
	Service *Service
}

// Timeout allows large tenants time to finish.
func (w *AccrueWorker) Timeout(*river.Job[AccrueArgs]) time.Duration { return 10 * time.Minute }

// Work posts accruals due by today in the tenant's time zone.
func (w *AccrueWorker) Work(ctx context.Context, job *river.Job[AccrueArgs]) error {
	return w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		today, err := w.Service.today(ctx, tx)
		if err != nil {
			return err
		}
		res, err := w.Service.RunAccruals(ctx, tx, today)
		if err == nil && res != (AccrualResult{}) {
			slog.InfoContext(ctx, "leave accruals posted", "tenant_id", job.Args.TenantID, "accruals", res.Accruals, "lapses", res.Lapses, "expiries", res.Expiries)
		}
		return err
	})
}
