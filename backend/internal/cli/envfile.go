package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/sourcei/ringi/backend/internal/platform/dotenv"
)

// LoadEnvFile reads settings from an env file before any command runs, so
// the binaries can be started outside Docker without exporting every
// variable. Variables already in the environment always win.
//
// The file is, in order: `--env-file PATH` given before the command,
// RINGI_ENV_FILE, or ".env" in the working directory if it exists. A file
// named explicitly must exist. It returns args without the --env-file flag.
func LoadEnvFile(args []string, getenv func(string) string, load func(string) error) ([]string, error) {
	path, rest, err := envFileFlag(args)
	if err != nil {
		return nil, err
	}
	explicit := true
	if path == "" {
		path = getenv("RINGI_ENV_FILE")
	}
	if path == "" {
		path, explicit = ".env", false
	}
	if err := load(path); err != nil {
		if !explicit && errors.Is(err, fs.ErrNotExist) {
			return rest, nil
		}
		return nil, fmt.Errorf("env file: %w", err)
	}
	return rest, nil
}

// envFileFlag takes --env-file from the front of args.
func envFileFlag(args []string) (path string, rest []string, err error) {
	if len(args) == 0 {
		return "", args, nil
	}
	a := args[0]
	switch {
	case a == "--env-file" || a == "-env-file":
		if len(args) < 2 || args[1] == "" {
			return "", nil, errors.New("--env-file needs a path")
		}
		return args[1], args[2:], nil
	case strings.HasPrefix(a, "--env-file="), strings.HasPrefix(a, "-env-file="):
		_, p, _ := strings.Cut(a, "=")
		if p == "" {
			return "", nil, errors.New("--env-file needs a path")
		}
		return p, args[1:], nil
	}
	return "", args, nil
}

// LoadDefaultEnvFile is LoadEnvFile with the process environment.
func LoadDefaultEnvFile(args []string) ([]string, error) {
	return LoadEnvFile(args, os.Getenv, dotenv.Load)
}
