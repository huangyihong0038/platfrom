// This file defines the persisted user and the canonical email used for credential lookup.
package model

import (
	"strings"
	"time"
)

type UserStatus string

const (
	StatusActive   UserStatus = "active"
	StatusDisabled UserStatus = "disabled"
	MaxEmailBytes             = 254
)

type User struct {
	ID           string
	Name         string
	Email        string
	PasswordHash string `json:"-"`
	Roles        []string
	Status       UserStatus
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
