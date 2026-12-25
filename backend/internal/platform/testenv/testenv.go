// Package testenv starts throwaway PostgreSQL and Redis containers for
// integration tests. Migrations run as the owner (superuser); tests connect as
// ringi_app, the same restricted role production uses, so RLS is exercised.
package testenv

import (
	"os"
	"path/filepath"

	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/sourcei/ringi/backend/internal/app"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/config"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/platform/kv"
	"github.com/sourcei/ringi/backend/internal/platform/storage"
)

// AppPassword is the ringi_app password inside test containers.
const AppPassword = "app-test-password"

// Env is a running test environment.
type Env struct {
	OwnerURL string
	AppURL   string
	DB       *db.DB
	Redis    *redis.Client
}

var (
	once    sync.Once
	shared  *Env
	initErr error
)

// Get returns the package-wide environment, starting it on first use. Tests
// are skipped with -short or when Docker is unavailable.
func Get(t testing.TB) *Env {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test skipped in -short mode")
	}
	once.Do(func() { shared, initErr = start(context.Background()) })
	if initErr != nil {
		t.Fatalf("testenv: %v", initErr)
	}
	return shared
}

func start(ctx context.Context) (*Env, error) {
	pg, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("ringi"),
		tcpostgres.WithUsername("ringi_owner"),
		tcpostgres.WithPassword("owner-test-password"),
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(60*time.Second)),
		// Throwaway data lives in memory: faster, and no disk churn.
		testcontainers.WithTmpfs(map[string]string{"/var/lib/postgresql/data": "rw"}),
	)
	if err != nil {
		return nil, fmt.Errorf("start postgres: %w", err)
	}
	ownerURL, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, err
	}
	// up → reset → up proves every migration is reversible (rule 9).
	for _, cmd := range []string{"up", "reset", "up"} {
		if err := app.Migrate(ctx, ownerURL, cmd); err != nil {
			return nil, fmt.Errorf("migrate %s: %w", cmd, err)
		}
	}
	owner, err := db.Open(ctx, ownerURL)
	if err != nil {
		return nil, err
	}
	defer owner.Close()
	if _, err := owner.Pool.Exec(ctx, fmt.Sprintf("ALTER ROLE ringi_app LOGIN PASSWORD '%s'", AppPassword)); err != nil {
		return nil, err
	}
	u, _ := url.Parse(ownerURL)
	u.User = url.UserPassword("ringi_app", AppPassword)
	appURL := u.String()
	appDB, err := db.Open(ctx, appURL)
	if err != nil {
		return nil, err
	}

	rc, err := tcredis.Run(ctx, "redis:7-alpine")
	if err != nil {
		return nil, fmt.Errorf("start redis: %w", err)
	}
	redisURL, err := rc.ConnectionString(ctx)
	if err != nil {
		return nil, err
	}
	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		return nil, err
	}
	return &Env{OwnerURL: ownerURL, AppURL: appURL, DB: appDB, Redis: redis.NewClient(opts)}, nil
}

// Config returns a configuration suitable for tests (fast password hashing).
func Config() config.Config {
	return config.Config{
		Env:       "test",
		PublicURL: "https://hr.example.com",
		SourceURL: "https://git.example.com/acme/ringi",
		// Tests run a fake identity provider on 127.0.0.1.
		SSOAllowPrivateIssuers: true,
		JWTSecret:              []byte("test-secret-test-secret-test-secret-0123"),
		AccessTokenTTL:         15 * time.Minute,
		RefreshTokenTTL:        24 * time.Hour,
		Argon2:                 config.Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1},
		MasterKey:              []byte("test-master-key-0123456789abcdef"),
		Storage:                storage.Config{Driver: "local", Dir: filepath.Join(os.TempDir(), "ringi-test-files")},
		MaxUploadBytes:         1 << 20,
	}
}

// Deps returns app dependencies backed by the environment and the given clock.
func (e *Env) Deps(c clock.Clock) app.Deps {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	riverClient, err := jobs.NewInsertOnlyClient(e.DB.Pool, log)
	if err != nil {
		panic(err)
	}
	return app.Deps{
		Jobs:   jobs.NewEnqueuer(riverClient),
		Config: Config(),
		Log:    log,
		DB:     e.DB,
		KV:     kv.NewRedis(e.Redis),
		Clock:  c,
	}
}
