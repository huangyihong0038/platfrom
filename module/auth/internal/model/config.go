// This file defines the JWT and login configuration supplied at assembly.
package model

import "time"

type Config struct {
	Algorithm  string
	Secret     string
	PrivateKey string
	PublicKey  string
	Issuer     string
	AccessTTL  time.Duration
	Leeway     time.Duration
}

type LoginConfig struct {
	DSN          string
	BcryptCost   int
	SeedEmail    string
	SeedPassword string
	MaxOpenConns int
	MaxIdleConns int
}
