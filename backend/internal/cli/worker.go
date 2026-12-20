package cli

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/app"
	"github.com/sourcei/ringi/backend/internal/attendance"
	"github.com/sourcei/ringi/backend/internal/auth"
	"github.com/sourcei/ringi/backend/internal/leave"
	"github.com/sourcei/ringi/backend/internal/notify"
	"github.com/sourcei/ringi/backend/internal/platform/buildinfo"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/config"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/tenant"
	"github.com/sourcei/ringi/backend/internal/workflow"
)

// RunWorker runs the dedicated worker process until ctx ends.
//
// Tenant jobs are scoped by jobs' tenant middleware; workers open
// transactions with db.InContextTx so row-level security applies.
func RunWorker(ctx context.Context) error {
	cfg, log, database, err := base(ctx)
	if err != nil {
		return err
	}
	defer database.Close()
	stop, err := StartWorker(ctx, cfg, log, database)
	if err != nil {
		return err
	}
	log.Info("worker started", "version", buildinfo.Version)
	<-ctx.Done()
	log.Info("worker shutting down")
	return stop()
}

// StartWorker registers the job workers and periodic jobs and starts
// processing. The returned stop waits up to 30 seconds for running jobs.
func StartWorker(ctx context.Context, cfg config.Config, log *slog.Logger, database *db.DB) (stop func() error, err error) {
	// Services enqueue follow-up jobs through the worker's own client, which
	// exists only after the workers are registered.
	enqueuer := jobs.NewEnqueuer(nil)
	svcs, err := app.NewServices(app.Deps{Config: cfg, Log: log, DB: database, Clock: clock.System{}, Jobs: enqueuer})
	if err != nil {
		return nil, err
	}

	workers := river.NewWorkers()
	river.AddWorker(workers, &jobs.PingWorker{})
	mailer := notify.NewMailer(cfg.SMTP, log)
	river.AddWorker(workers, &notify.EmailWorker{DB: database, Mailer: mailer, Recipients: svcs.Auth, PublicURL: cfg.PublicURL})
	river.AddWorker(workers, &auth.SendLinkWorker{DB: database, Mailer: app.LinkMailer{Mailer: mailer}, PublicURL: cfg.PublicURL,
		Tenants: tenant.NewService(database, clock.System{}), Clock: clock.System{}})
	if cfg.Push.Enabled() {
		river.AddWorker(workers, &notify.PushWorker{DB: database, Sender: notify.NewPushSender(cfg.Push), Recipients: svcs.Auth, Clock: clock.System{}, Log: log})
	}
	river.AddWorker(workers, &workflow.SweepWorker{DB: database})
	river.AddWorker(workers, &workflow.EscalateWorker{DB: database, Engine: svcs.Workflow})
	river.AddWorker(workers, &leave.AccrualSweepWorker{DB: database})
	river.AddWorker(workers, &leave.AccrueWorker{DB: database, Service: svcs.Leave})
	river.AddWorker(workers, &attendance.ComputeSweepWorker{DB: database})
	river.AddWorker(workers, &attendance.ComputeWorker{DB: database, Service: svcs.Attendance})

	client, err := jobs.NewWorkerClient(database.Pool, log, workers,
		map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		jobs.PingArgs{}.Kind(), workflow.EscalationSweepArgs{}.Kind(), leave.AccrualSweepArgs{}.Kind(),
		attendance.ComputeSweepArgs{}.Kind(),
	)
	if err != nil {
		return nil, err
	}
	enqueuer.SetClient(client)
	client.PeriodicJobs().Add(river.NewPeriodicJob(river.PeriodicInterval(15*time.Minute),
		func() (river.JobArgs, *river.InsertOpts) { return workflow.EscalationSweepArgs{}, nil },
		&river.PeriodicJobOpts{RunOnStart: true}))
	// Accruals are idempotent, so running hourly just picks up a new day (or
	// month, or year) soon after it starts in each tenant's time zone.
	client.PeriodicJobs().Add(river.NewPeriodicJob(river.PeriodicInterval(time.Hour),
		func() (river.JobArgs, *river.InsertOpts) { return leave.AccrualSweepArgs{}, nil },
		&river.PeriodicJobOpts{RunOnStart: true}))
	// Attendance: each run recomputes the last week's finished shifts, so an
	// hourly run settles a night shift soon after it ends wherever the
	// tenant is, and late corrections or leave are picked up.
	client.PeriodicJobs().Add(river.NewPeriodicJob(river.PeriodicInterval(time.Hour),
		func() (river.JobArgs, *river.InsertOpts) { return attendance.ComputeSweepArgs{}, nil },
		&river.PeriodicJobOpts{RunOnStart: true}))
	if err := client.Start(ctx); err != nil {
		return nil, err
	}
	return func() error {
		stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return client.Stop(stopCtx)
	}, nil
}
