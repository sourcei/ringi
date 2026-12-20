// Package dotenv reads KEY=VALUE files (".env") into the process environment.
// Variables already set in the environment win, so a file never overrides
// what a container, systemd unit or shell exported.
//
// Format, one entry per line:
//
//	# comment
//	KEY=value
//	export KEY=value
//	KEY="double quoted, with \n \t \" \\ escapes"
//	KEY='single quoted, taken literally'
//	KEY=value # trailing comment (unquoted values only, needs a space before #)
package dotenv

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Parse reads entries from r. Later entries for the same key win.
func Parse(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if n == 1 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, raw, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !validKey(key) {
			return nil, fmt.Errorf("line %d: expected KEY=value", n)
		}
		val, err := value(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("line %d (%s): %w", n, key, err)
		}
		out[key] = val
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func validKey(k string) bool {
	if k == "" {
		return false
	}
	for i, c := range k {
		switch {
		case c == '_', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

func value(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	switch raw[0] {
	case '\'':
		end := strings.IndexByte(raw[1:], '\'')
		if end < 0 {
			return "", errors.New("missing closing '")
		}
		return raw[1 : end+1], trailing(raw[end+2:])
	case '"':
		var b strings.Builder
		for i := 1; i < len(raw); i++ {
			c := raw[i]
			switch {
			case c == '"':
				return b.String(), trailing(raw[i+1:])
			case c == '\\' && i+1 < len(raw):
				i++
				switch raw[i] {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				case 'r':
					b.WriteByte('\r')
				default:
					b.WriteByte(raw[i])
				}
			default:
				b.WriteByte(c)
			}
		}
		return "", errors.New(`missing closing "`)
	}
	if i := strings.Index(raw, " #"); i >= 0 {
		raw = raw[:i]
	}
	if i := strings.Index(raw, "\t#"); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(raw), nil
}

func trailing(rest string) error {
	rest = strings.TrimSpace(rest)
	if rest == "" || strings.HasPrefix(rest, "#") {
		return nil
	}
	return errors.New("unexpected text after closing quote")
}

// Apply sets each entry that lookup reports as unset. It returns the keys it set.
func Apply(vals map[string]string, lookup func(string) (string, bool), set func(string, string) error) ([]string, error) {
	var applied []string
	for k, v := range vals {
		if _, exists := lookup(k); exists {
			continue
		}
		if err := set(k, v); err != nil {
			return applied, err
		}
		applied = append(applied, k)
	}
	return applied, nil
}

// Load reads path into the process environment without overriding variables
// that are already set. A missing file returns an error wrapping os.ErrNotExist.
func Load(path string) error {
	f, err := os.Open(path) //nolint:gosec // the operator chooses the file
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	vals, err := Parse(f)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	_, err = Apply(vals, os.LookupEnv, os.Setenv)
	return err
}
