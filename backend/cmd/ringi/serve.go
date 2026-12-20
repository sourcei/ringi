package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/sourcei/ringi/backend/internal/app"
	"github.com/sourcei/ringi/backend/internal/cli"
	"github.com/sourcei/ringi/backend/internal/platform/buildinfo"
	"github.com/sourcei/ringi/backend/internal/platform/config"
	"github.com/sourcei/ringi/backend/internal/platform/telemetry"
	"github.com/sourcei/ringi/backend/internal/web"
)

// singleOptions are the flags of `ringi serve`.
type singleOptions struct {
	addr     string
	port     int
	noWorker bool
	migrate  bool
}

func parseSingle(args []string, getenv func(string) string) (singleOptions, error) {
	var o singleOptions
	fs := flag.NewFlagSet("ringi serve", flag.ContinueOnError)
	fs.StringVar(&o.addr, "addr", "", "listen address, e.g. :3000 or 127.0.0.1:8080 (default $RINGI_HTTP_ADDR, then :$PORT, then :8080)")
	fs.IntVar(&o.port, "port", 0, "listen on this port on every interface; shorthand for --addr :PORT")
	fs.BoolVar(&o.noWorker, "no-worker", false, "don't run background jobs in this process (run `worker` separately)")
	fs.BoolVar(&o.migrate, "migrate", envTrue(getenv("RINGI_AUTO_MIGRATE")), "apply database migrations before serving (default $RINGI_AUTO_MIGRATE)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if o.addr != "" && o.port != 0 {
		return o, errors.New("use either --addr or --port, not both")
	}
	if o.port < 0 || o.port > 65535 {
		return o, fmt.Errorf("--port %d is out of range", o.port)
	}
	return o, nil
}

func envTrue(v string) bool {
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	return err == nil && b
}

// listenAddr picks the address: --addr, then --port, then the environment
// (cli.EnvAddr).
func listenAddr(o singleOptions, getenv func(string) string) (string, error) {
	switch {
	case o.addr != "":
		return o.addr, nil
	case o.port != 0:
		return ":" + strconv.Itoa(o.port), nil
	default:
		return cli.EnvAddr(getenv)
	}
}

// serveSingle runs the API, the embedded web app and (unless --no-worker)
// the background jobs in this process, on one port.
func serveSingle(ctx context.Context, args []string) error {
	o, err := parseSingle(args, os.Getenv)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	addr, err := listenAddr(o, os.Getenv)
	if err != nil {
		return err
	}
	if o.migrate {
		url, err := config.LoadMigrations()
		if err != nil {
			return fmt.Errorf("--migrate: %w", err)
		}
		if err := app.Migrate(ctx, url, "up"); err != nil {
			return fmt.Errorf("--migrate: %w", err)
		}
	}
	d, cleanup, err := cli.Deps(ctx, cli.Single, func(c *config.Config) {
		c.HTTPAddr = addr
		// One port by default: metrics only when asked for.
		if os.Getenv("RINGI_METRICS_ADDR") == "" {
			c.MetricsAddr = "off"
		}
		// Links in emails point here unless a public address is configured.
		if os.Getenv("RINGI_PUBLIC_URL") == "" {
			c.PublicURL = cli.LocalURL(addr)
		}
	})
	if err != nil {
		return err
	}
	defer cleanup()

	shutdownTracing, err := telemetry.SetupTracing(ctx, "ringi")
	if err != nil {
		return err
	}
	defer func() { _ = shutdownTracing(context.Background()) }()

	svcs, err := app.NewServices(d)
	if err != nil {
		return err
	}
	api, err := app.NewHandler(d, svcs)
	if err != nil {
		return err
	}
	files := web.Files()
	if !web.Included(files) {
		d.Log.Warn("this binary was built without the web app; only the API is served", "hint", "make build")
	}

	if !o.noWorker {
		stopWorker, err := cli.StartWorker(ctx, d.Config, d.Log, d.DB)
		if err != nil {
			return err
		}
		defer func() {
			if err := stopWorker(); err != nil {
				d.Log.Warn("worker stop", "err", err)
			}
		}()
	}
	d.Log.Info("ringi listening", "version", buildinfo.Version, "addr", addr, "url", d.Config.PublicURL,
		"web", web.Included(files), "worker", !o.noWorker, "shared_limits", os.Getenv("RINGI_REDIS_ADDR") != "",
		"metrics_addr", d.Config.MetricsAddr)
	return cli.Listen(ctx, d.Log, addr, d.Config.MetricsAddr, web.Handler(api, files))
}
