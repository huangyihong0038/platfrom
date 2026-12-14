// This file defines MySQL connection and pool settings.
package model

import "time"

// MaxIDBytes bounds the session and message identifiers indexed by MySQL.
const MaxIDBytes = 1024

// MySQLConfig configures the connection pool for the selected MySQL database.
type MySQLConfig struct {
	DSN             string        // Must select an existing MySQL database.
	MaxOpenConns    int           // Zero leaves the number of open connections unlimited.
	MaxIdleConns    int           // Zero uses the database/sql default.
	ConnMaxLifetime time.Duration // Zero leaves connections without a lifetime limit.
}
