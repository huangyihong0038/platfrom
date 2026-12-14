// Package redis assembles the Redis cache used by the session module.
package redis

import (
	"context"

	"mainplatform/module/redis/contract"
	"mainplatform/module/redis/internal/engine"
	sessioncontract "mainplatform/module/session/contract"
)

var _ sessioncontract.Cache = (*contract.RedisCache)(nil)

// NewRedisCache connects to Redis and returns a cache that the caller must close.
func NewRedisCache(ctx context.Context, cfg contract.Config) (*contract.RedisCache, error) {
	return engine.NewRedisCache(ctx, cfg)
}
