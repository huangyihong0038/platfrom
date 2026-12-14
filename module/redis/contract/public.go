// Package contract exposes the Redis session cache type, settings, and errors.
package contract

import (
	"mainplatform/module/redis/internal/engine"
	"mainplatform/module/redis/internal/engine/model"
)

type (
	Config     = model.Config
	RedisCache = engine.RedisCache
)

const DefaultKeyPrefix = model.DefaultKeyPrefix

var (
	ErrInvalidURL      = model.ErrInvalidURL
	ErrInvalidTTL      = model.ErrInvalidTTL
	ErrCorruptSnapshot = model.ErrCorruptSnapshot
)
