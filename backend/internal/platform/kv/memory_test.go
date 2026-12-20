package kv

import (
	"context"
	"sync"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func TestMemorySetNXAndExpiry(t *testing.T) {
	ctx := context.Background()
	c := &fakeClock{t: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	m := NewMemory(c.now)

	if ok, _ := m.SetNX(ctx, "k", []byte("a"), time.Minute); !ok {
		t.Fatal("first SetNX should store")
	}
	if ok, _ := m.SetNX(ctx, "k", []byte("b"), time.Minute); ok {
		t.Fatal("second SetNX should not store")
	}
	if v, ok, _ := m.Get(ctx, "k"); !ok || string(v) != "a" {
		t.Fatalf("Get = %q, %v", v, ok)
	}
	c.t = c.t.Add(time.Minute)
	if _, ok, _ := m.Get(ctx, "k"); ok {
		t.Fatal("entry should expire after its ttl")
	}
	if ok, _ := m.SetNX(ctx, "k", []byte("c"), time.Minute); !ok {
		t.Fatal("SetNX should store again after expiry")
	}
	_ = m.Del(ctx, "k")
	if _, ok, _ := m.Get(ctx, "k"); ok {
		t.Fatal("Del should remove")
	}
}

func TestMemoryIncrWindow(t *testing.T) {
	ctx := context.Background()
	c := &fakeClock{t: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	m := NewMemory(c.now)

	for i := int64(1); i <= 3; i++ {
		n, left, _ := m.Incr(ctx, "rl", time.Minute)
		if n != i {
			t.Fatalf("Incr #%d = %d", i, n)
		}
		if left != time.Minute-time.Duration(i-1)*10*time.Second {
			t.Fatalf("left after #%d = %v", i, left)
		}
		c.t = c.t.Add(10 * time.Second)
	}
	if n, _ := m.Count(ctx, "rl"); n != 3 {
		t.Fatalf("Count = %d", n)
	}
	// The window doesn't slide with each hit: it resets a minute after the first.
	c.t = c.t.Add(30 * time.Second)
	if n, _, _ := m.Incr(ctx, "rl", time.Minute); n != 1 {
		t.Fatalf("Incr in a new window = %d", n)
	}
}

func TestMemoryConcurrentIncr(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(time.Now)
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_, _, _ = m.Incr(ctx, "c", time.Hour)
			}
		}()
	}
	wg.Wait()
	if n, _ := m.Count(ctx, "c"); n != 1000 {
		t.Fatalf("Count = %d, want 1000", n)
	}
}

func TestMemorySweepsExpired(t *testing.T) {
	ctx := context.Background()
	c := &fakeClock{t: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	m := NewMemory(c.now)
	for _, k := range []string{"a", "b", "c"} {
		_ = m.Set(ctx, k, []byte("x"), time.Second)
	}
	c.t = c.t.Add(2 * time.Minute)
	_ = m.Set(ctx, "d", []byte("x"), time.Hour)
	if len(m.items) != 1 {
		t.Fatalf("expired entries not swept: %d left", len(m.items))
	}
}
