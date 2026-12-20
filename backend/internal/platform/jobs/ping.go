package jobs

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"
)

// PingArgs is a platform job that does nothing but log. It verifies the
// enqueue → work pipeline end to end and gives the worker a registered kind.
type PingArgs struct {
	Message string `json:"message"`
}

// Kind implements river.JobArgs.
func (PingArgs) Kind() string { return "platform.ping" }

// PlatformJob marks ping as not tenant-scoped.
func (PingArgs) PlatformJob() bool { return true }

// PingWorker handles PingArgs.
type PingWorker struct {
	river.WorkerDefaults[PingArgs]
}

// Work logs the ping.
func (PingWorker) Work(ctx context.Context, job *river.Job[PingArgs]) error {
	slog.InfoContext(ctx, "ping job", "message", job.Args.Message, "job_id", job.ID)
	return nil
}
