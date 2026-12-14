// This file defines the configuration for the HTTP server and its background workers.
package model

import "time"

type Config struct {
	Address        string
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	IdleTimeout    time.Duration
	AdvanceTimeout time.Duration
	AllowedOrigins []string
	MaxBodyBytes   int64
}
