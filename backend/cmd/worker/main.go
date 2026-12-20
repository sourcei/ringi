// Command worker runs background jobs with River (jobs stored in PostgreSQL).
// It is the dedicated worker process; the ringi binary runs the same workers
// in its own process.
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
	_, err := cli.LoadDefaultEnvFile(os.Args[1:])
	if err == nil {
		err = cli.RunWorker(ctx)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
