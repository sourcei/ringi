package cli

import (
	"fmt"
	"io/fs"
	"slices"
	"testing"
)

func TestLoadEnvFile(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		env      map[string]string
		files    []string
		wantFile string
		wantArgs []string
		wantErr  bool
	}{
		{name: "default present", args: []string{"serve"}, files: []string{".env"}, wantFile: ".env", wantArgs: []string{"serve"}},
		{name: "default missing is fine", args: []string{"serve"}, wantArgs: []string{"serve"}},
		{name: "flag", args: []string{"--env-file", "prod.env", "serve", "--port", "1"}, files: []string{"prod.env"}, wantFile: "prod.env", wantArgs: []string{"serve", "--port", "1"}},
		{name: "flag equals", args: []string{"--env-file=prod.env"}, files: []string{"prod.env"}, wantFile: "prod.env", wantArgs: []string{}},
		{name: "flag missing file", args: []string{"--env-file", "nope.env"}, wantErr: true},
		{name: "flag without path", args: []string{"--env-file"}, wantErr: true},
		{name: "env var", args: nil, env: map[string]string{"RINGI_ENV_FILE": "/etc/ringi.env"}, files: []string{"/etc/ringi.env"}, wantFile: "/etc/ringi.env"},
		{name: "env var missing file", env: map[string]string{"RINGI_ENV_FILE": "/nope"}, wantErr: true},
		{name: "flag beats env var", args: []string{"--env-file", "a.env"}, env: map[string]string{"RINGI_ENV_FILE": "b.env"}, files: []string{"a.env", "b.env"}, wantFile: "a.env", wantArgs: []string{}},
		{name: "flag after command is left alone", args: []string{"serve", "--env-file", "x"}, wantArgs: []string{"serve", "--env-file", "x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			loaded := ""
			load := func(p string) error {
				if !slices.Contains(c.files, p) {
					return fmt.Errorf("open %s: %w", p, fs.ErrNotExist)
				}
				loaded = p
				return nil
			}
			rest, err := LoadEnvFile(c.args, func(k string) string { return c.env[k] }, load)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if c.wantErr {
				return
			}
			if loaded != c.wantFile {
				t.Errorf("loaded %q, want %q", loaded, c.wantFile)
			}
			if len(rest) != len(c.wantArgs) || (len(rest) > 0 && !slices.Equal(rest, c.wantArgs)) {
				t.Errorf("args %q, want %q", rest, c.wantArgs)
			}
		})
	}
}
