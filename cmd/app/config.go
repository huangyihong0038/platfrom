// This file loads environment settings and validates them before opening services.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	goredis "github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"mainplatform/cmd/app/model"
	authcontract "mainplatform/module/auth/contract"
	registrationcontract "mainplatform/module/registration/contract"
	discussioncontract "mainplatform/module/discussion/contract"
	gatewaycontract "mainplatform/module/gateway/contract"
	llmcontract "mainplatform/module/llmprovider/contract"
	rediscontract "mainplatform/module/redis/contract"
	sessioncontract "mainplatform/module/session/contract"
	storagecontract "mainplatform/module/storage/contract"
)

func loadConfig(getenv func(string) string) (model.Config, error) {
	env := environment{getenv: getenv}
	cfg := model.Config{
		Gateway: gatewaycontract.Config{
			Address:        cmp.Or(env.value("APP_ADDR"), ":8080"),
			ReadTimeout:    env.duration("APP_READ_TIMEOUT", 10*time.Second),
			WriteTimeout:   env.duration("APP_WRITE_TIMEOUT", time.Minute),
			IdleTimeout:    env.duration("APP_IDLE_TIMEOUT", time.Minute),
			AdvanceTimeout: env.duration("APP_ADVANCE_TIMEOUT", 5*time.Minute),
			MaxBodyBytes:   env.integer("APP_MAX_BODY_BYTES", 1<<20, 64),
		},
		MySQL: storagecontract.MySQLConfig{
			DSN:             env.required("MYSQL_DSN"),
			MaxOpenConns:    int(env.integer("MYSQL_MAX_OPEN_CONNS", 0, strconv.IntSize)),
			MaxIdleConns:    int(env.integer("MYSQL_MAX_IDLE_CONNS", 0, strconv.IntSize)),
			ConnMaxLifetime: env.duration("MYSQL_CONN_MAX_LIFETIME", 0),
		},
		Redis: rediscontract.Config{
			URL:       env.required("REDIS_URL"),
			KeyPrefix: cmp.Or(env.value("REDIS_KEY_PREFIX"), "mainplatform:session"),
			TTL:       env.duration("REDIS_TTL", 0),
		},
		Session: sessioncontract.Config{
			DefaultBudget: int(env.integer("SESSION_DEFAULT_BUDGET", sessioncontract.DefaultBudget, strconv.IntSize)),
		},
		JWT: authcontract.Config{
			Algorithm: cmp.Or(env.value("JWT_ALGORITHM"), "HS256"),
			Issuer:    cmp.Or(env.value("JWT_ISSUER"), "mainplatform"),
			AccessTTL: env.duration("JWT_ACCESS_TTL", time.Hour),
			Leeway:    env.duration("JWT_LEEWAY", time.Minute),
		},
		LLM: env.llmProviders(),
		Discussion: discussioncontract.Config{
			MaxRounds:   int(env.integer("DISCUSSION_MAX_ROUNDS", 0, strconv.IntSize)),
			Concurrency: int(env.integer("DISCUSSION_CONCURRENCY", 0, strconv.IntSize)),
		},
	}
	for _, origin := range strings.Split(env.value("APP_ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			cfg.Gateway.AllowedOrigins = append(cfg.Gateway.AllowedOrigins, origin)
		}
	}
	cfg.Login = authcontract.LoginConfig{
		DSN:          cfg.MySQL.DSN,
		MaxOpenConns: cfg.MySQL.MaxOpenConns,
		MaxIdleConns: cfg.MySQL.MaxIdleConns,
		BcryptCost:   int(env.integer("AUTH_BCRYPT_COST", 12, strconv.IntSize)),
		SeedEmail:    authcontract.NormalizeEmail(getenv("AUTH_SEED_EMAIL")),
		SeedPassword: getenv("AUTH_SEED_PASSWORD"),
	}
	if cfg.Login.BcryptCost != 0 && (cfg.Login.BcryptCost < 12 || cfg.Login.BcryptCost > bcrypt.MaxCost) {
		env.errors = append(env.errors, fmt.Errorf("AUTH_BCRYPT_COST must be between 12 and %d", bcrypt.MaxCost))
	}
	if (cfg.Login.SeedEmail == "") != (cfg.Login.SeedPassword == "") {
		env.errors = append(env.errors, errors.New("AUTH_SEED_EMAIL and AUTH_SEED_PASSWORD must be set together"))
	}
	if len(cfg.Login.SeedEmail) > authcontract.MaxEmailBytes || len(cfg.Login.SeedPassword) > 72 {
		env.errors = append(env.errors, errors.New("AUTH_SEED_EMAIL or AUTH_SEED_PASSWORD exceeds its length limit"))
	}

	cfg.Registration = registrationcontract.Config{
    	DSN:          cfg.MySQL.DSN,
    	MaxOpenConns: cfg.MySQL.MaxOpenConns,
    	MaxIdleConns: cfg.MySQL.MaxIdleConns,
    	BcryptCost:   cfg.Login.BcryptCost,
	}

	env.validateEndpoints(cfg)
	env.loadJWT(&cfg.JWT)
	cfg.Routes = env.routes(cfg.LLM)
	cfg.Discussion.Roles = env.roles()
	if err := errors.Join(env.errors...); err != nil {
		return model.Config{}, fmt.Errorf("invalid application configuration: %w", err)
	}
	return cfg, nil
}

type environment struct {
	getenv func(string) string
	errors []error
}

func (e *environment) value(name string) string {
	return strings.TrimSpace(e.getenv(name))
}

func (e *environment) required(name string) string {
	value := e.value(name)
	if value == "" {
		e.errors = append(e.errors, fmt.Errorf("%s is required", name))
	}
	return value
}

func (e *environment) integer(name string, fallback int64, bits int) int64 {
	value := e.value(name)
	if value == "" {
		return fallback
	}
	number, err := strconv.ParseInt(value, 10, bits)
	if err != nil || number < 0 {
		e.errors = append(e.errors, fmt.Errorf("%s must be a nonnegative integer", name))
		return fallback
	}
	return number
}

func (e *environment) duration(name string, fallback time.Duration) time.Duration {
	value := e.value(name)
	if value == "" {
		return fallback
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration < 0 {
		e.errors = append(e.errors, fmt.Errorf("%s must be a nonnegative duration", name))
		return fallback
	}
	return duration
}

func (e *environment) validateEndpoints(cfg model.Config) {
	if _, port, err := net.SplitHostPort(cfg.Gateway.Address); err != nil || port == "" {
		e.errors = append(e.errors, errors.New("APP_ADDR must include a host and port or use :port"))
	} else if _, err := net.LookupPort("tcp", port); err != nil {
		e.errors = append(e.errors, errors.New("APP_ADDR has an invalid port"))
	}
	if cfg.MySQL.DSN != "" {
		dsn, err := mysql.ParseDSN(cfg.MySQL.DSN)
		if err != nil || dsn.DBName == "" {
			e.errors = append(e.errors, errors.New("MYSQL_DSN must be a valid MySQL DSN that selects a database"))
		}
	}
	if cfg.Redis.URL != "" {
		if _, err := goredis.ParseURL(cfg.Redis.URL); err != nil {
			e.errors = append(e.errors, errors.New("REDIS_URL must be a valid Redis URL"))
		}
	}
}

func (e *environment) loadJWT(cfg *authcontract.Config) {
	if cfg.AccessTTL != 0 && cfg.AccessTTL < time.Second {
		e.errors = append(e.errors, errors.New("JWT_ACCESS_TTL must be at least one second"))
	}
	switch cfg.Algorithm {
	case "HS256":
		cfg.Secret = e.getenv("JWT_SECRET")
		if strings.TrimSpace(cfg.Secret) == "" || len(cfg.Secret) < 32 {
			e.errors = append(e.errors, errors.New("JWT_SECRET must contain at least 32 bytes for HS256"))
		}
	case "RS256":
		cfg.PrivateKey = string(e.readFile("JWT_PRIVATE_KEY_FILE"))
		cfg.PublicKey = string(e.readFile("JWT_PUBLIC_KEY_FILE"))
	default:
		e.errors = append(e.errors, errors.New("JWT_ALGORITHM must be HS256 or RS256"))
	}
}

func (e *environment) routes(providers []llmcontract.ProviderConfig) map[llmcontract.AgentRole]llmcontract.Route {
	routes := map[llmcontract.AgentRole]llmcontract.Route{
		llmcontract.RoleAnalyst: {
            Provider: "deepseek", Model: "deepseek-flash",
        },
        llmcontract.RoleArchitect: {
            Provider: "deepseek", Model: "deepseek-v4-pro",
        },
        llmcontract.RoleReviewer: {
            Provider: "kimi", Model: "kimi-k3",
        },
        llmcontract.RoleController: {
            Provider: "deepseek", Model: "deepseek-flash",
        },
	}
	
	registered := make(map[string]struct{}, len(providers))
    for _, provider := range providers {
        registered[provider.Name] = struct{}{}
    }
	for role , route := range routes {
		key := "LLM_ROUTE_" + strings.ToUpper(string(role))
		value := e.value(key)
		if value != "" {
			provider, modelName, found := strings.Cut(value, ":")
			provider, modelName = strings.TrimSpace(provider), strings.TrimSpace(modelName)
			if !found || provider == "" || modelName == "" {
				e.errors = append(e.errors, fmt.Errorf(
                "%s must use provider:model format", key,
            	))
            	continue
			}
			route.Provider = provider
        	route.Model = modelName
		}
		if _, ok := registered[route.Provider]; !ok {
        	e.errors = append(e.errors, fmt.Errorf("%s uses an unconfigured provider %q", key, route.Provider,
			))
        	continue
    	}
    	routes[role] = route
	}
	return routes
}

func (e *environment) roles() []discussioncontract.RoleConfig {
	data := e.readFile("DISCUSSION_ROLES_FILE")
	if data == nil {
		return nil
	}
	var settings struct {
		Roles []model.DiscussionRole `json:"roles"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		e.errors = append(e.errors, fmt.Errorf("DISCUSSION_ROLES_FILE must contain valid role JSON: %w", err))
		return nil
	}
	if len(settings.Roles) == 0 {
		e.errors = append(e.errors, errors.New("DISCUSSION_ROLES_FILE must contain at least one role"))
		return nil
	}
	roles := make([]discussioncontract.RoleConfig, len(settings.Roles))
	for index, role := range settings.Roles {
		roles[index] = discussioncontract.RoleConfig(role)
	}
	return roles
}

func (e *environment) readFile(name string) []byte {
	path := e.required(name)
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		e.errors = append(e.errors, fmt.Errorf("read %s: %w", name, err))
		return nil
	}
	return data
}

func (e *environment) llmProviders() []llmcontract.ProviderConfig {
    timeout := e.duration("LLM_TIMEOUT", 30*time.Second)
    list := e.value("LLM_PROVIDERS")

    if list == "" {
        return nil
    }

    names := strings.Split(list, ",")
    providers := make([]llmcontract.ProviderConfig, 0, len(names))
    seen := make(map[string]bool, len(names))

    for _, name := range names {
        name = strings.TrimSpace(name)
        if name == "" {
            e.errors = append(e.errors, fmt.Errorf("LLM_PROVIDERS contains an empty name"))
            continue
        }

        prefix := "LLM_PROVIDER_" + strings.ToUpper(name)
        if seen[prefix] {
            e.errors = append(e.errors, fmt.Errorf("LLM_PROVIDERS contains duplicate provider %q", name))
            continue
        }
        seen[prefix] = true

        providers = append(providers, llmcontract.ProviderConfig{
            Name:    name,
            BaseURL: e.required(prefix + "_BASE_URL"),
            APIKey:  e.required(prefix + "_API_KEY"),
            Timeout: timeout,
        })
    }

    return providers
}
