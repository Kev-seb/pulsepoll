package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limiter is a fixed-window rate limiter kept in Redis, so limits hold across
// every backend instance rather than per process.
type Limiter struct{ rdb *redis.Client }

func NewLimiter(rdb *redis.Client) *Limiter { return &Limiter{rdb: rdb} }

// Allow counts one hit for key. It returns whether the hit is within limit and,
// if not, how long until the window resets.
func (l *Limiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	now := time.Now()
	slot := now.UnixNano() / int64(window)
	k := fmt.Sprintf("rl:%s:%d", key, slot)

	pipe := l.rdb.Pipeline()
	incr := pipe.Incr(ctx, k)
	pipe.Expire(ctx, k, window)
	if _, err := pipe.Exec(ctx); err != nil {
		return true, 0, err
	}
	if incr.Val() > int64(limit) {
		reset := time.Unix(0, (slot+1)*int64(window))
		return false, reset.Sub(now), nil
	}
	return true, 0, nil
}
