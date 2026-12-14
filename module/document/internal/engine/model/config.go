// This file defines the configuration for the MySQL document repository.
package model

import "time"

type MySQLConfig struct {
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}
