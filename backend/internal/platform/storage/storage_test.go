package storage

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestLocalRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, err := New(ctx, Config{Driver: "local", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "tenant/a/file", strings.NewReader("hello"), 5, "text/plain"); err != nil {
		t.Fatal(err)
	}
	r, err := s.Get(ctx, "tenant/a/file")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "hello" {
		t.Fatalf("got %q", b)
	}
	if err := s.Delete(ctx, "tenant/a/file"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "tenant/a/file"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := s.Put(ctx, "../escape", strings.NewReader("x"), 1, ""); err == nil {
		t.Fatal("path traversal accepted")
	}
	if _, err := New(ctx, Config{Driver: "ftp"}); err == nil {
		t.Fatal("unknown driver accepted")
	}
}
