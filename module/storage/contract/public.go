// Package contract exposes the storage repositories, configuration, and errors.
package contract

import "mainplatform/module/storage/internal/engine/model"

type (
	Repos       = model.Repos
	MySQLConfig = model.MySQLConfig
)

const MaxIDBytes = model.MaxIDBytes

var (
	ErrInvalidMySQLConfig = model.ErrInvalidMySQLConfig
	ErrIDTooLong          = model.ErrIDTooLong
)
