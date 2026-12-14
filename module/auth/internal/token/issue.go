// This file issues signed JWT access tokens from authenticated principals.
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

type JWTIssuer struct {
	method jwt.SigningMethod
	key    any
	issuer string
	ttl    time.Duration
}

func NewIssuer(cfg model.Config) (*JWTIssuer, error) {
	cfg, err := normalizeConfig(cfg)
	if err != nil {
		return nil, err
	}
	issuer := &JWTIssuer{issuer: cfg.Issuer, ttl: cfg.AccessTTL, method: jwt.SigningMethodHS256, key: []byte(cfg.Secret)}
	if cfg.Algorithm == jwt.SigningMethodRS256.Alg() {
		key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(cfg.PrivateKey))
		if err != nil || key.N.BitLen() < 2048 {
			return nil, fmt.Errorf("%w: RS256 requires a PEM RSA private key of at least 2048 bits", model.ErrInvalidConfig)
		}
		issuer.method, issuer.key = jwt.SigningMethodRS256, key
	}
	return issuer, nil
}

func (i *JWTIssuer) Issue(ctx context.Context, principal model.Principal) (model.Token, error) {
	if err := ctx.Err(); err != nil {
		return model.Token{}, err
	}
	if strings.TrimSpace(principal.Subject) == "" {
		return model.Token{}, fmt.Errorf("%w: subject is required", model.ErrInvalidToken)
	}

	now := time.Now().UTC()
	claims := tokenmodel.Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   principal.Subject,
			Issuer:    i.issuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(i.ttl)),
		},
		Roles: append([]string{}, principal.Roles...),
	}
	value, err := jwt.NewWithClaims(i.method, claims).SignedString(i.key)
	if err != nil {
		return model.Token{}, fmt.Errorf("sign access token: %w", err)
	}
	return model.Token{Value: value, ExpiresAt: claims.ExpiresAt.Time}, nil
}
