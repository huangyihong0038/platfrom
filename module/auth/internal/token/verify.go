// This file verifies JWT signatures and claims without querying user storage.
package token

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"mainplatform/module/auth/internal/model"
	tokenmodel "mainplatform/module/auth/internal/token/model"
)

type JWTVerifier struct {
	parser *jwt.Parser
	key    any
	issuer string
	leeway time.Duration
}

func NewVerifier(cfg model.Config) (*JWTVerifier, error) {
	cfg, err := normalizeConfig(cfg)
	if err != nil {
		return nil, err
	}
	verifier := &JWTVerifier{
		parser: jwt.NewParser(jwt.WithValidMethods([]string{cfg.Algorithm}), jwt.WithStrictDecoding(), jwt.WithoutClaimsValidation()),
		key:    []byte(cfg.Secret),
		issuer: cfg.Issuer,
		leeway: cfg.Leeway,
	}
	if cfg.Algorithm == jwt.SigningMethodRS256.Alg() {
		key, err := jwt.ParseRSAPublicKeyFromPEM([]byte(cfg.PublicKey))
		if err != nil || key.N.BitLen() < 2048 {
			return nil, fmt.Errorf("%w: RS256 requires a PEM RSA public key of at least 2048 bits", model.ErrInvalidConfig)
		}
		verifier.key = key
	}
	return verifier, nil
}

func (v *JWTVerifier) Authenticate(ctx context.Context, value string) (model.Principal, error) {
	if err := ctx.Err(); err != nil {
		return model.Principal{}, err
	}
	var claims tokenmodel.Claims
	_, err := v.parser.ParseWithClaims(value, &claims, func(_ *jwt.Token) (any, error) {
		return v.key, nil
	})
	if err != nil {
		return model.Principal{}, model.ErrInvalidToken
	}

	now := time.Now()
	latest := now.Add(v.leeway)
	if claims.Issuer != v.issuer || strings.TrimSpace(claims.Subject) == "" || claims.Roles == nil ||
		claims.IssuedAt == nil || claims.ExpiresAt == nil || !claims.ExpiresAt.After(claims.IssuedAt.Time) ||
		latest.Before(claims.IssuedAt.Time) || (claims.NotBefore != nil && latest.Before(claims.NotBefore.Time)) {
		return model.Principal{}, model.ErrInvalidToken
	}
	if !now.Before(claims.ExpiresAt.Add(v.leeway)) {
		return model.Principal{}, model.ErrExpiredToken
	}
	return model.Principal{Subject: claims.Subject, Roles: claims.Roles}, nil
}
