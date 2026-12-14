// This file defines connection pool settings for the MySQL run repository.
package model

import "time"

// MySQLConfig configures a connection pool for an existing MySQL database.
type MySQLConfig struct {
	DSN             string        // Must select an existing database.
	MaxOpenConns    int           // Zero leaves the number of open connections unlimited.
	MaxIdleConns    int           // Zero uses the database/sql default.
	ConnMaxLifetime time.Duration // Zero leaves connections without a lifetime limit.
}
