// Package kv is the small key-value store behind rate limits and the
// Idempotency-Key cache.
//
// Two implementations:
//   - Redis, shared by every API process; used when the API, worker and web
//     run as dedicated processes (the Docker setup).
//   - Memory, private to one process; used by the single ringi binary, which
//     is one process by design. Counters and cached responses are lost on
//     restart, which only resets rate-limit windows and lets a client retry a
//     POST that had finished just before the restart.
//
// Neither is durable data: records expire within a day.
package kv

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// Store is a key-value store with expiry.
type Store interface {
	// SetNX stores val under key for ttl unless key exists; it reports
	// whether it stored.
	SetNX(ctx context.Context, key string, val []byte, ttl time.Duration) (bool, error)
	// Get returns the value under key, or found=false.
	Get(ctx context.Context, key string) (val []byte, found bool, err error)
	// Set stores val under key for ttl, replacing any value.
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	// Del removes key.
	Del(ctx context.Context, key string) error
	// Incr adds one to the counter under key, starting a window of length
	// window if the key is new, and returns the new count and the time left
	// in the window.
	Incr(ctx context.Context, key string, window time.Duration) (n int64, left time.Duration, err error)
	// Count returns the counter under key, or 0.
	Count(ctx context.Context, key string) (int64, error)
	// Ping checks the store is reachable.
	Ping(ctx context.Context) error
}

// Redis is a Store on a Redis server.
type Redis struct{ C redis.UniversalClient }

// NewRedis wraps a Redis client.
func NewRedis(c redis.UniversalClient) *Redis { return &Redis{C: c} }

func (r *Redis) SetNX(ctx context.Context, key string, val []byte, ttl time.Duration) (bool, error) {
	return r.C.SetNX(ctx, key, val, ttl).Result()
}

func (r *Redis) Get(ctx context.Context, key string) ([]byte, bool, error) {
	b, err := r.C.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

func (r *Redis) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return r.C.Set(ctx, key, val, ttl).Err()
}

func (r *Redis) Del(ctx context.Context, key string) error { return r.C.Del(ctx, key).Err() }

func (r *Redis) Incr(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	pipe := r.C.TxPipeline()
	n := pipe.Incr(ctx, key)
	pipe.ExpireNX(ctx, key, window)
	ttl := pipe.PTTL(ctx, key)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, 0, err
	}
	return n.Val(), ttl.Val(), nil
}

func (r *Redis) Count(ctx context.Context, key string) (int64, error) {
	n, err := r.C.Get(ctx, key).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return n, err
}

func (r *Redis) Ping(ctx context.Context) error { return r.C.Ping(ctx).Err() }
