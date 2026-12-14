// This file defines the MySQL pool and password hashing settings for registration.
package model

type Config struct {
	DSN          string
	BcryptCost   int // Zero selects 12, matching login's password policy.
	MaxOpenConns int
	MaxIdleConns int
}
