package cli

import "testing"

func TestLocalURL(t *testing.T) {
	for addr, want := range map[string]string{
		":3000":          "http://localhost:3000",
		"0.0.0.0:8080":   "http://localhost:8080",
		"127.0.0.1:9000": "http://127.0.0.1:9000",
		"[::]:8080":      "http://localhost:8080",
	} {
		if got := LocalURL(addr); got != want {
			t.Errorf("LocalURL(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestDefaultPublicURL(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := defaultPublicURL(API, env(nil)); got != "http://localhost:3000" {
		t.Errorf("API default = %q", got)
	}
	if got := defaultPublicURL(Single, env(nil)); got != "http://localhost:8080" {
		t.Errorf("single default = %q", got)
	}
	if got := defaultPublicURL(Single, env(map[string]string{"PORT": "4000"})); got != "http://localhost:4000" {
		t.Errorf("single with PORT = %q", got)
	}
}
