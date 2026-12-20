// Package cli holds the commands of the ringi binaries: api and worker (the
// dedicated processes used by the Docker setup) and ringi (one binary with
// the API, the embedded web app and the worker).
package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"

	"github.com/sourcei/ringi/backend/internal/app"
	"github.com/sourcei/ringi/backend/internal/auth"
	"github.com/sourcei/ringi/backend/internal/platform/buildinfo"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/config"
	"github.com/sourcei/ringi/backend/internal/platform/crypto"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/platform/kv"
	"github.com/sourcei/ringi/backend/internal/platform/telemetry"
	"github.com/sourcei/ringi/backend/internal/tenant"
)

// Mode is which binary is running the commands.
type Mode int

const (
	// API is the dedicated API process (cmd/api). It shares rate limits and
	// the Idempotency-Key cache with its replicas through Redis.
	API Mode = iota
	// Single is the ringi binary: API, web app and worker in one process.
	Single
)

func (m Mode) name() string {
	if m == Single {
		return "ringi"
	}
	return "api"
}

// Run runs one command; with no arguments it serves. serve replaces the
// API's serve command (the ringi binary passes its own, so that the API and
// worker binaries don't carry the embedded web app).
func Run(ctx context.Context, args []string, mode Mode, serve func(ctx context.Context, args []string) error) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	bin := mode.name()
	switch cmd {
	case "serve":
		if serve != nil {
			return serve(ctx, args[min(1, len(args)):])
		}
		return serveAPI(ctx)
	case "migrate":
		if len(args) < 2 {
			return fmt.Errorf("usage: %s migrate up|down|reset|status", bin)
		}
		url, err := config.LoadMigrations()
		if err != nil {
			return err
		}
		return app.Migrate(ctx, url, args[1])
	case "seed":
		return seed(ctx, mode)
	case "invite-organisation":
		if len(args) != 2 {
			return fmt.Errorf("usage: %s invite-organisation <admin-email>", bin)
		}
		return inviteOrganisation(ctx, mode, args[1])
	case "grant-platform-admin":
		if len(args) != 3 {
			return fmt.Errorf("usage: %s grant-platform-admin <organisation-identifier> <email>", bin)
		}
		return grantPlatformAdmin(ctx, args[1], args[2])
	case "rotate-master-key":
		return rotateMasterKey(ctx)
	case "version":
		fmt.Println(buildinfo.Version)
		return nil
	case "vapid-keys":
		// Prints a key pair for web push (RINGI_VAPID_*). Generate once and keep.
		priv, pub, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			return err
		}
		fmt.Printf("RINGI_VAPID_PUBLIC_KEY=%s\nRINGI_VAPID_PRIVATE_KEY=%s\n", pub, priv)
		return nil
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

// base opens the configuration, logger and database shared by every command.
func base(ctx context.Context, adjust ...func(*config.Config)) (config.Config, *slog.Logger, *db.DB, error) {
	cfg, err := config.Load()
	if err != nil {
		return config.Config{}, nil, nil, err
	}
	for _, f := range adjust {
		f(&cfg)
	}
	log := telemetry.NewLogger(cfg.LogLevel, cfg.LogFormat)
	slog.SetDefault(log)
	database, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return config.Config{}, nil, nil, err
	}
	return cfg, log, database, nil
}

// store picks the key-value store for rate limits and the Idempotency-Key
// cache. The API process always uses Redis. The single binary keeps them in
// memory unless RINGI_REDIS_ADDR is set explicitly.
func store(mode Mode, cfg config.Config) (kv.Store, func()) {
	if mode == Single && os.Getenv("RINGI_REDIS_ADDR") == "" {
		return kv.NewMemory(clock.System{}.Now), func() {}
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr, Password: cfg.RedisPassword})
	return kv.NewRedis(rdb), func() { _ = rdb.Close() }
}

// Deps opens everything the API needs; adjust can change the loaded
// configuration before anything uses it.
func Deps(ctx context.Context, mode Mode, adjust ...func(*config.Config)) (app.Deps, func(), error) {
	cfg, log, database, err := base(ctx, adjust...)
	if err != nil {
		return app.Deps{}, nil, err
	}
	kvStore, closeKV := store(mode, cfg)
	cleanup := func() {
		closeKV()
		database.Close()
	}
	riverClient, err := jobs.NewInsertOnlyClient(database.Pool, log)
	if err != nil {
		cleanup()
		return app.Deps{}, nil, err
	}
	return app.Deps{Config: cfg, Log: log, DB: database, KV: kvStore, Clock: clock.System{}, Jobs: jobs.NewEnqueuer(riverClient)}, cleanup, nil
}

// serveAPI runs the dedicated API process.
func serveAPI(ctx context.Context) error {
	d, cleanup, err := Deps(ctx, API)
	if err != nil {
		return err
	}
	defer cleanup()
	shutdownTracing, err := telemetry.SetupTracing(ctx, "ringi-api")
	if err != nil {
		return err
	}
	defer func() { _ = shutdownTracing(context.Background()) }()
	svcs, err := app.NewServices(d)
	if err != nil {
		return err
	}
	handler, err := app.NewHandler(d, svcs)
	if err != nil {
		return err
	}
	d.Log.Info("api listening", "version", buildinfo.Version, "addr", d.Config.HTTPAddr, "metrics_addr", d.Config.MetricsAddr)
	return Listen(ctx, d.Log, d.Config.HTTPAddr, d.Config.MetricsAddr, handler)
}

// Listen serves handler on addr and Prometheus metrics on metricsAddr (unless
// it is "off") until ctx ends, then shuts both down gracefully.
func Listen(ctx context.Context, log *slog.Logger, addr, metricsAddr string, handler http.Handler) error {
	srv := &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second,
	}
	servers := []*http.Server{srv}
	if metricsAddr != "off" && metricsAddr != "" {
		metricsMux := http.NewServeMux()
		metricsMux.Handle("/metrics", promhttp.Handler())
		servers = append(servers, &http.Server{Addr: metricsAddr, Handler: metricsMux, ReadHeaderTimeout: 5 * time.Second})
	}
	errCh := make(chan error, len(servers))
	for _, s := range servers {
		go func() { errCh <- s.ListenAndServe() }()
	}
	select {
	case <-ctx.Done():
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			_ = shutdown(servers)
			return err
		}
	}
	log.Info("shutting down")
	return shutdown(servers)
}

func shutdown(servers []*http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var first error
	for _, s := range servers {
		if err := s.Shutdown(ctx); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// seed creates the demo tenant used by `make dev`. It is idempotent.
func seed(ctx context.Context, mode Mode) error {
	d, cleanup, err := Deps(ctx, mode)
	if err != nil {
		return err
	}
	defer cleanup()
	if d.Config.IsProduction() {
		return errors.New("refusing to seed demo data in production")
	}
	svcs, err := app.NewServices(d)
	if err != nil {
		return err
	}
	const slug = "demo"
	if _, err := svcs.Tenants.ResolveSlug(ctx, slug); err == nil {
		d.Log.Info("demo tenant already exists", "slug", slug)
		return grantPlatformAdmin(ctx, slug, "admin@demo.ringi.local")
	} else if !errors.Is(err, tenant.ErrNotFound) {
		return err
	}
	password := os.Getenv("RINGI_DEMO_PASSWORD")
	if password == "" {
		password = "ringi-demo-password" //nolint:gosec // documented development-only default
	}
	t, u, err := svcs.Auth.Register(ctx, auth.RegisterParams{
		Bootstrap:  true, // the demo tenant needs no invitation
		TenantName: "Demo Company", TenantSlug: slug, TimeZone: "Asia/Kolkata", Locale: "en",
		AdminEmail: "admin@demo.ringi.local", AdminPassword: password, AdminFullName: "Demo Admin",
	})
	if err != nil {
		return err
	}
	d.Log.Info("demo tenant created", "tenant_id", t.ID, "slug", t.Slug, "admin_email", u.Email)
	if err := seedDemoOrg(ctx, svcs, d.DB, t.ID, u.ID, password); err != nil {
		return fmt.Errorf("seed demo org: %w", err)
	}
	d.Log.Info("demo organisation seeded")
	// The demo admin can invite organisations from the web app.
	return grantPlatformAdmin(ctx, slug, u.Email)
}

// grantPlatformAdmin gives a user the platform_admin role, which lets them
// invite organisations from the web app. Nothing in the API can grant it.
func grantPlatformAdmin(ctx context.Context, slug, email string) error {
	url, err := config.LoadMigrations()
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := auth.GrantPlatformAdmin(ctx, pool, slug, email, clock.System{}.Now()); err != nil {
		return err
	}
	fmt.Printf("%s in %s is a platform admin. They need to sign in again to see Organisations.\n", email, slug)
	return nil
}

// rotateMasterKey re-wraps tenant keys from RINGI_MASTER_KEY_PREVIOUS to
// RINGI_MASTER_KEY.
func rotateMasterKey(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(cfg.MasterKeyPrevious) == 0 {
		return errors.New("set RINGI_MASTER_KEY to the new key and RINGI_MASTER_KEY_PREVIOUS to the old one")
	}
	url, err := config.LoadMigrations()
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	n, err := crypto.RotateMasterKey(ctx, pool, cfg.MasterKey, cfg.MasterKeyPrevious)
	fmt.Printf("re-wrapped %d tenant keys\n", n)
	return err
}

// inviteOrganisation prints a one-time link for email to create an
// organisation. Sign-up is by invitation only.
func inviteOrganisation(ctx context.Context, mode Mode, email string) error {
	url, err := config.LoadMigrations()
	if err != nil {
		return err
	}
	publicURL := os.Getenv("RINGI_PUBLIC_URL")
	if publicURL == "" {
		publicURL = defaultPublicURL(mode, os.Getenv)
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	raw, err := auth.CreateOrganisationInvite(ctx, pool, email, clock.System{}.Now())
	if err != nil {
		return err
	}
	fmt.Printf("Send this link to %s. It works once, within %d days:\n\n%s/register#invite=%s\n",
		email, int(auth.OrganisationInviteTTL.Hours()/24), strings.TrimRight(publicURL, "/"), raw)
	return nil
}
