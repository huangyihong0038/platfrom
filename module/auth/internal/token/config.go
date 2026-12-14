// This file applies the shared JWT configuration defaults.
package token

import (
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"mainplatform/module/auth/internal/model"
)

func normalizeConfig(cfg model.Config) (model.Config, error) {
	switch cfg.Algorithm {
	case "":
		cfg.Algorithm = jwt.SigningMethodHS256.Alg()
	case jwt.SigningMethodHS256.Alg(), jwt.SigningMethodRS256.Alg():
	default:
		return model.Config{}, fmt.Errorf("%w: algorithm must be HS256 or RS256", model.ErrInvalidConfig)
	}
	if cfg.Algorithm == jwt.SigningMethodHS256.Alg() && len(cfg.Secret) < 32 {
		return model.Config{}, fmt.Errorf("%w: HS256 secret must have at least 32 bytes", model.ErrInvalidConfig)
	}
	if strings.TrimSpace(cfg.Issuer) == "" {
		return model.Config{}, fmt.Errorf("%w: issuer is required", model.ErrInvalidConfig)
	}
	if cfg.AccessTTL == 0 {
		cfg.AccessTTL = time.Hour
	}
	if cfg.Leeway == 0 {
		cfg.Leeway = time.Minute
	}
	if cfg.AccessTTL < time.Second || cfg.Leeway < 0 {
		return model.Config{}, fmt.Errorf("%w: access TTL must be at least one second and leeway must be nonnegative", model.ErrInvalidConfig)
	}
	return cfg, nil
}
