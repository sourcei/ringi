package auth

import (
	"strings"
	"testing"

	"github.com/sourcei/ringi/backend/internal/platform/config"
)

func TestHasherRoundTrip(t *testing.T) {
	h := NewHasher(config.Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1})
	enc, err := h.Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=1024,t=1,p=1$") {
		t.Fatalf("unexpected encoding %q", enc)
	}
	if ok, err := h.Verify("correct horse battery staple", enc); err != nil || !ok {
		t.Fatalf("Verify(correct) = %v, %v", ok, err)
	}
	if ok, _ := h.Verify("wrong password", enc); ok {
		t.Fatal("Verify(wrong) = true")
	}
	enc2, _ := h.Hash("correct horse battery staple")
	if enc == enc2 {
		t.Fatal("hashes must use a random salt")
	}
}

func TestHasherUsesStoredParams(t *testing.T) {
	old := NewHasher(config.Argon2Params{MemoryKiB: 1024, Iterations: 2, Parallelism: 1})
	enc, _ := old.Hash("pw-123456789")
	current := NewHasher(config.Argon2Params{MemoryKiB: 2048, Iterations: 1, Parallelism: 2})
	if ok, err := current.Verify("pw-123456789", enc); err != nil || !ok {
		t.Fatalf("hash made with old params must still verify: %v %v", ok, err)
	}
}

func TestHasherRejectsMalformed(t *testing.T) {
	h := NewHasher(config.Argon2Params{MemoryKiB: 1024, Iterations: 1, Parallelism: 1})
	for _, enc := range []string{"", "plain", "$bcrypt$x$y$z$w", "$argon2id$v=19$m=x,t=1,p=1$c2FsdA$aGFzaA"} {
		if _, err := h.Verify("x", enc); err == nil {
			t.Errorf("Verify(%q) should fail", enc)
		}
	}
}
