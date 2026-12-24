package config

import (
	"strings"
	"testing"
)

func TestSourceURL(t *testing.T) {
	t.Setenv("RINGI_DATABASE_URL", "postgres://x")
	for _, tc := range []struct {
		value string
		ok    bool
	}{
		{"", true}, // default: the upstream repository
		{"https://git.example.com/acme/ringi", true},
		{"ftp://example.com/ringi", false},
		{"not a url", false},
	} {
		if tc.value != "" {
			t.Setenv("RINGI_SOURCE_URL", tc.value)
		}
		c, err := Load()
		bad := err != nil && strings.Contains(err.Error(), "RINGI_SOURCE_URL")
		if bad == tc.ok {
			t.Errorf("RINGI_SOURCE_URL=%q: error %v", tc.value, err)
		}
		if tc.value == "" && c.SourceURL != "https://github.com/sourcei/ringi" {
			t.Errorf("default source URL %q", c.SourceURL)
		}
	}
}
