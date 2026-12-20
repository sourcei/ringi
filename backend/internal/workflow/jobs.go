package workflow

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
)

// EscalationSweepArgs is a periodic platform job that queues one escalation
// job per active tenant.
type EscalationSweepArgs struct{}

// Kind implements river.JobArgs.
func (EscalationSweepArgs) Kind() string { return "workflow.escalation_sweep" }

// PlatformJob marks the sweep as cross-tenant (it only lists tenant ids).
func (EscalationSweepArgs) PlatformJob() bool { return true }

// EscalateArgs escalates one tenant's overdue tasks.
type EscalateArgs struct {
	jobs.TenantArgs
}

// Kind implements river.JobArgs.
func (EscalateArgs) Kind() string { return "workflow.escalate" }

// InsertOpts dedupes per tenant while one is queued.
func (EscalateArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: 10 * time.Minute}}
}

// SweepWorker fans out escalation jobs.
type SweepWorker struct {
	river.WorkerDefaults[EscalationSweepArgs]
	DB *db.DB
}

// Work lists tenants and enqueues one job each.
func (w *SweepWorker) Work(ctx context.Context, _ *river.Job[EscalationSweepArgs]) error {
	tenants, err := jobs.ActiveTenants(ctx, w.DB.Pool)
	if err != nil {
		return err
	}
	client := river.ClientFromContext[pgx.Tx](ctx)
	params := make([]river.InsertManyParams, 0, len(tenants))
	for _, t := range tenants {
		params = append(params, river.InsertManyParams{Args: EscalateArgs{TenantArgs: jobs.TenantArgs{TenantID: t}}})
	}
	if len(params) == 0 {
		return nil
	}
	_, err = client.InsertMany(ctx, params)
	return err
}

// EscalateWorker escalates a tenant's overdue tasks.
type EscalateWorker struct {
	river.WorkerDefaults[EscalateArgs]
	DB     *db.DB
	Engine *Engine
}

// Work runs the escalation inside the tenant's transaction.
func (w *EscalateWorker) Work(ctx context.Context, job *river.Job[EscalateArgs]) error {
	return w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		n, err := w.Engine.Escalate(ctx, tx)
		if n > 0 {
			slog.InfoContext(ctx, "escalated approval tasks", "count", n, "tenant_id", job.Args.TenantID)
		}
		return err
	})
}
