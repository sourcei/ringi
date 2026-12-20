package kv

import (
	"context"
	"strconv"
	"sync"
	"time"
)

// Memory is a Store held in this process. It is safe for concurrent use.
// Expired entries are dropped when read and swept every minute of use.
type Memory struct {
	mu      sync.Mutex
	items   map[string]entry
	now     func() time.Time
	swept   time.Time
	maxKeys int
}

type entry struct {
	val     []byte
	expires time.Time
}

// NewMemory returns an empty in-process store. now is the time source
// (time.Now in production; a fake in tests).
func NewMemory(now func() time.Time) *Memory {
	return &Memory{items: map[string]entry{}, now: now, maxKeys: 1_000_000}
}

// get returns a live entry; the caller holds mu.
func (m *Memory) get(key string, now time.Time) (entry, bool) {
	e, ok := m.items[key]
	if !ok {
		return entry{}, false
	}
	if !now.Before(e.expires) {
		delete(m.items, key)
		return entry{}, false
	}
	return e, true
}

// sweep drops expired entries at most once a minute; the caller holds mu.
func (m *Memory) sweep(now time.Time) {
	if now.Sub(m.swept) < time.Minute && len(m.items) < m.maxKeys {
		return
	}
	m.swept = now
	for k, e := range m.items {
		if !now.Before(e.expires) {
			delete(m.items, k)
		}
	}
}

func (m *Memory) put(key string, val []byte, ttl time.Duration, now time.Time) {
	m.sweep(now)
	m.items[key] = entry{val: append([]byte(nil), val...), expires: now.Add(ttl)}
}

func (m *Memory) SetNX(_ context.Context, key string, val []byte, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if _, ok := m.get(key, now); ok {
		return false, nil
	}
	m.put(key, val, ttl, now)
	return true, nil
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.get(key, m.now())
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), e.val...), true, nil
}

func (m *Memory) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.put(key, val, ttl, m.now())
	return nil
}

func (m *Memory) Del(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, key)
	return nil
}

func (m *Memory) Incr(_ context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	e, ok := m.get(key, now)
	if !ok {
		m.put(key, []byte("1"), window, now)
		return 1, window, nil
	}
	n, _ := strconv.ParseInt(string(e.val), 10, 64)
	n++
	m.items[key] = entry{val: []byte(strconv.FormatInt(n, 10)), expires: e.expires}
	return n, e.expires.Sub(now), nil
}

func (m *Memory) Count(_ context.Context, key string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.get(key, m.now())
	if !ok {
		return 0, nil
	}
	n, _ := strconv.ParseInt(string(e.val), 10, 64)
	return n, nil
}

func (m *Memory) Ping(context.Context) error { return nil }
