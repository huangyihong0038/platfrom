// Package model holds the configuration and errors for the Session manager.
package model

const DefaultBudget = 8000

type Config struct {
	// DefaultBudget is used when Trim receives a nonpositive budget. Zero selects 8000.
	DefaultBudget int
}
