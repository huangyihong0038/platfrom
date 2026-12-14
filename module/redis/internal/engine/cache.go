// Package engine stores complete session snapshots in Redis.
package engine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"mainplatform/module/redis/internal/engine/model"
	sessioncontract "mainplatform/module/session/contract"
)

// RedisCache stores each ordered session history as a single Redis string.
type RedisCache struct {
	client    *goredis.Client
	keyPrefix string
	ttl       time.Duration
}

// NewRedisCache opens and verifies the connection used by the cache.
func NewRedisCache(ctx context.Context, cfg model.Config) (*RedisCache, error) {
	if cfg.TTL < 0 {
		return nil, model.ErrInvalidTTL
	}
	options, err := goredis.ParseURL(cfg.URL)
	if err != nil {
		// The URL parser may include credentials in the error it returns.
		return nil, model.ErrInvalidURL
	}
	options.ContextTimeoutEnabled = true
	client := goredis.NewClient(options)
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping Redis session cache: %w", err)
	}
	if cfg.KeyPrefix == "" {
		cfg.KeyPrefix = model.DefaultKeyPrefix
	}
	return &RedisCache{client: client, keyPrefix: cfg.KeyPrefix, ttl: cfg.TTL}, nil
}

// List returns the cached snapshot. A missing key or empty array is a cache miss.
func (c *RedisCache) List(ctx context.Context, sessionID string) ([]sessioncontract.Message, error) {
	payload, err := c.client.Get(ctx, c.key(sessionID)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get Redis session snapshot: %w", err)
	}

	var messages []sessioncontract.Message
	if err := json.Unmarshal(payload, &messages); err != nil {
		return nil, fmt.Errorf("%w: %w", model.ErrCorruptSnapshot, err)
	}
	if messages == nil {
		return nil, fmt.Errorf("%w: expected a JSON array", model.ErrCorruptSnapshot)
	}
	if len(messages) == 0 {
		return nil, nil
	}
	return messages, nil
}

// Replace publishes the whole snapshot and resets its TTL. An empty snapshot deletes the key.
func (c *RedisCache) Replace(ctx context.Context, sessionID string, messages []sessioncontract.Message) error {
	key := c.key(sessionID)
	if len(messages) == 0 {
		if err := c.client.Del(ctx, key).Err(); err != nil {
			return fmt.Errorf("delete Redis session snapshot: %w", err)
		}
		return nil
	}

	payload, err := json.Marshal(messages)
	if err != nil {
		return fmt.Errorf("encode Redis session snapshot: %w", err)
	}
	if err := c.client.Set(ctx, key, payload, c.ttl).Err(); err != nil {
		return fmt.Errorf("set Redis session snapshot: %w", err)
	}
	return nil
}

// Close releases the Redis client and its connections.
func (c *RedisCache) Close() error {
	return c.client.Close()
}

func (c *RedisCache) key(sessionID string) string {
	return c.keyPrefix + ":" + base64.RawURLEncoding.EncodeToString([]byte(sessionID))
}
