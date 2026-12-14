// This file defines the private JWT claims used by the signer and verifier.
package model

import "github.com/golang-jwt/jwt/v5"

type Claims struct {
	jwt.RegisteredClaims
	Roles []string `json:"roles"`
}
