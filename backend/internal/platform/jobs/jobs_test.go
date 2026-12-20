package jobs_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/platform/testenv"
)

// countUsersArgs is a tenant job that counts the users it can see.
type countUsersArgs struct {
	jobs.TenantArgs
	Tag string `json:"tag"`
}

func (countUsersArgs) Kind() string { return "test.count_users" }

type result struct {
	tag      string
	tenant   uuid.UUID
	users    int
	isSystem bool
}

type countUsersWorker struct {
	river.WorkerDefaults[countUsersArgs]
	db  *db.DB
	out chan result
}

func (w *countUsersWorker) Work(ctx context.Context, job *river.Job[countUsersArgs]) error {
	tenant, _ := db.TenantID(ctx)
	var n int
	err := w.db.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	})
	if err != nil {
		return err
	}
	w.out <- result{tag: job.Args.Tag, tenant: tenant, users: n, isSystem: authz.IsSystem(ctx)}
	return nil
}

func seedTenant(t *testing.T, d *db.DB, users int) uuid.UUID {
	t.Helper()
	id := ids.New()
	now := time.Now().UTC()
	err := d.InTx(context.Background(), id, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO tenants (id, name, slug, created_at, updated_at) VALUES ($1, 'T', $2, $3, $3)`,
			id, "jobs-"+id.String()[24:], now); err != nil {
			return err
		}
		for i := 0; i < users; i++ {
			if _, err := tx.Exec(ctx, `INSERT INTO users (id, tenant_id, email, full_name, created_at, updated_at) VALUES ($1, $2, $3, 'U', $4, $4)`,
				ids.New(), id, uuid.NewString()+"@example.com", now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTenantJobs(t *testing.T) {
	env := testenv.Get(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	worker := &countUsersWorker{db: env.DB, out: make(chan result, 10)}
	workers := river.NewWorkers()
	river.AddWorker(workers, worker)
	river.AddWorker(workers, &jobs.PingWorker{})
	client, err := jobs.NewWorkerClient(env.DB.Pool, log, workers,
		map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 2}}, jobs.PingArgs{}.Kind())
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = client.Stop(stopCtx)
	})
	enq := jobs.NewEnqueuer(client)

	tenantA := seedTenant(t, env.DB, 1)
	tenantB := seedTenant(t, env.DB, 3)

	wait := func(tag string) result {
		t.Helper()
		deadline := time.After(15 * time.Second)
		for {
			select {
			case r := <-worker.out:
				if r.tag == tag {
					return r
				}
			case <-deadline:
				t.Fatalf("job %q did not run", tag)
			}
		}
	}

	t.Run("worker runs in the job's tenant and sees only its rows", func(t *testing.T) {
		for _, tc := range []struct {
			tenant uuid.UUID
			users  int
		}{{tenantA, 1}, {tenantB, 3}} {
			tag := uuid.NewString()
			err := env.DB.InTx(ctx, tc.tenant, func(ctx context.Context, tx pgx.Tx) error {
				return enq.EnqueueTx(ctx, tx, countUsersArgs{TenantArgs: jobs.TenantArgs{TenantID: tc.tenant}, Tag: tag}, nil)
			})
			if err != nil {
				t.Fatal(err)
			}
			r := wait(tag)
			if r.tenant != tc.tenant || r.users != tc.users {
				t.Fatalf("job ran as tenant %s seeing %d users; want %s seeing %d", r.tenant, r.users, tc.tenant, tc.users)
			}
			if !r.isSystem {
				t.Fatal("job context is not marked as system work")
			}
		}
	})

	t.Run("a job enqueued in a rolled-back transaction never runs", func(t *testing.T) {
		tag := "rolled-back-" + uuid.NewString()
		boom := errors.New("boom")
		err := env.DB.InTx(ctx, tenantA, func(ctx context.Context, tx pgx.Tx) error {
			if err := enq.EnqueueTx(ctx, tx, countUsersArgs{TenantArgs: jobs.TenantArgs{TenantID: tenantA}, Tag: tag}, nil); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatal(err)
		}
		var n int
		if err := env.DB.Pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE args->>'tag' = $1`, tag).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("%d jobs persisted from a rolled-back transaction", n)
		}
	})

	t.Run("tenant A cannot enqueue a job for tenant B", func(t *testing.T) {
		err := env.DB.InTx(ctx, tenantA, func(ctx context.Context, tx pgx.Tx) error {
			return enq.EnqueueTx(ctx, tx, countUsersArgs{TenantArgs: jobs.TenantArgs{TenantID: tenantB}, Tag: "x"}, nil)
		})
		if !errors.Is(err, jobs.ErrTenantMismatch) {
			t.Fatalf("got %v, want ErrTenantMismatch", err)
		}
	})

	t.Run("a tenant job without a tenant is cancelled, not run", func(t *testing.T) {
		tag := "no-tenant-" + uuid.NewString()
		res, err := client.Insert(ctx, countUsersArgs{Tag: tag}, nil)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			var state string
			if err := env.DB.Pool.QueryRow(ctx, `SELECT state FROM river_job WHERE id = $1`, res.Job.ID).Scan(&state); err != nil {
				t.Fatal(err)
			}
			if state == "cancelled" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("job state %q, want cancelled", state)
			}
			time.Sleep(100 * time.Millisecond)
		}
		select {
		case r := <-worker.out:
			if r.tag == tag {
				t.Fatal("tenantless job reached the worker")
			}
		default:
		}
	})

	t.Run("platform jobs run without a tenant", func(t *testing.T) {
		res, err := client.Insert(ctx, jobs.PingArgs{Message: "hello"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(15 * time.Second)
		for {
			var state string
			if err := env.DB.Pool.QueryRow(ctx, `SELECT state FROM river_job WHERE id = $1`, res.Job.ID).Scan(&state); err != nil {
				t.Fatal(err)
			}
			if state == "completed" {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("ping job state %q, want completed", state)
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
}
