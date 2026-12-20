// Command ringi is Ringi in one binary: the API, the web app (embedded at
// build time) and the background worker in one process, on one port. It needs
// only PostgreSQL. To scale out, run the dedicated api, worker and web
// processes instead (the Docker setup).
//
// Usage:
//
//	ringi [--env-file FILE] [serve] [--addr :8080 | --port 8080] [--no-worker] [--migrate]
//	ringi migrate <cmd>    run migrations: up, down, reset, status
//	ringi seed             create the demo tenant (development only)
//	ringi invite-organisation <email>  print a one-time link to create an organisation
//	ringi grant-platform-admin <org> <email>  let a user invite organisations from the web app
//	ringi vapid-keys       print a web push key pair
//	ringi rotate-master-key re-wrap tenant keys with a new master key
//	ringi version          print the release version
//
// Settings come from the environment. A .env file in the working directory
// (or the file named by --env-file or RINGI_ENV_FILE) is read first;
// variables already set in the environment win.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/sourcei/ringi/backend/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	args, err := cli.LoadDefaultEnvFile(os.Args[1:])
	if err == nil {
		err = cli.Run(ctx, args, cli.Single, serveSingle)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
