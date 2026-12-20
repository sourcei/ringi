package main

import (
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestListenAddr(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{"default", nil, nil, ":8080"},
		{"PORT", nil, map[string]string{"PORT": "3000"}, ":3000"},
		{"RINGI_HTTP_ADDR beats PORT", nil, map[string]string{"PORT": "3000", "RINGI_HTTP_ADDR": "127.0.0.1:9000"}, "127.0.0.1:9000"},
		{"--port beats env", []string{"--port", "4000"}, map[string]string{"RINGI_HTTP_ADDR": ":9000"}, ":4000"},
		{"--addr", []string{"--addr", "127.0.0.1:5000"}, map[string]string{"PORT": "3000"}, "127.0.0.1:5000"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, err := parseSingle(c.args, env(c.env))
			if err != nil {
				t.Fatal(err)
			}
			got, err := listenAddr(o, env(c.env))
			if err != nil || got != c.want {
				t.Fatalf("listenAddr = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestParseSingleRejects(t *testing.T) {
	for _, args := range [][]string{
		{"--addr", ":1", "--port", "2"},
		{"--port", "70000"},
		{"extra"},
		{"--unknown"},
	} {
		if _, err := parseSingle(args, env(nil)); err == nil {
			t.Errorf("parseSingle(%v) should fail", args)
		}
	}
	o, _ := parseSingle(nil, env(map[string]string{"PORT": "web"}))
	if _, err := listenAddr(o, env(map[string]string{"PORT": "web"})); err == nil {
		t.Error("a non-numeric PORT should fail")
	}
}

func TestParseSingleFlags(t *testing.T) {
	o, err := parseSingle([]string{"--no-worker"}, env(map[string]string{"RINGI_AUTO_MIGRATE": "true"}))
	if err != nil || !o.noWorker || !o.migrate {
		t.Fatalf("got %+v, %v", o, err)
	}
	o, _ = parseSingle([]string{"--migrate=false"}, env(map[string]string{"RINGI_AUTO_MIGRATE": "true"}))
	if o.migrate {
		t.Fatal("--migrate=false should override RINGI_AUTO_MIGRATE")
	}
}
