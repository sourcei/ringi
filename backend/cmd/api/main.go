// Command api serves the Ringi HTTP API.
//
// Usage:
//
//	api                  serve HTTP (default)
//	api migrate <cmd>    run migrations: up, down, reset, status
//	api seed             create the demo tenant (development only)
//	api invite-organisation <email>  print a one-time link to create an organisation
//	api grant-platform-admin <org> <email>  let a user invite organisations from the web app
//	api vapid-keys       print a web push key pair
//	api rotate-master-key re-wrap tenant keys with a new master key
//	api version          print the release version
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
		err = cli.Run(ctx, args, cli.API, nil)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
