// This file defines principal, token, and login results shared with the gateway.
package model

import "time"

type Principal struct {
	Subject string   `json:"subject"`
	Roles   []string `json:"roles"`
}

type Token struct {
	Value     string
	ExpiresAt time.Time
}

type LoginResult struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Principal Principal `json:"principal"`
}
