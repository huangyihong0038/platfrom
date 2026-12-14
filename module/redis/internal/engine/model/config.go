// This file defines the Redis connection and snapshot settings.
package model

import "time"

const DefaultKeyPrefix = "mainplatform:session:cache"

// Config controls the Redis connection and the lifetime of cached snapshots.
type Config struct {
	URL       string
	KeyPrefix string        // Defaults to DefaultKeyPrefix.
	TTL       time.Duration // Zero keeps snapshots until they are replaced or deleted.
}
