// This file assembles the production services and owns their resource lifetimes.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"mainplatform/cmd/app/model"
	"mainplatform/module/auth"
	authcontract "mainplatform/module/auth/contract"
	"mainplatform/module/discussion"
	discussioncontract "mainplatform/module/discussion/contract"
	"mainplatform/module/docgen"
	docgencontract "mainplatform/module/docgen/contract"
	"mainplatform/module/document"
	documentcontract "mainplatform/module/document/contract"
	"mainplatform/module/gateway"
	gatewaycontract "mainplatform/module/gateway/contract"
	"mainplatform/module/llmprovider"
	llmcontract "mainplatform/module/llmprovider/contract"
	"mainplatform/module/orchestrator"
	orchestratorcontract "mainplatform/module/orchestrator/contract"
	"mainplatform/module/redis"
	runstore "mainplatform/module/run"
	runcontract "mainplatform/module/run/contract"
	"mainplatform/module/session"
	"mainplatform/module/storage"
	"mainplatform/module/task"
	taskcontract "mainplatform/module/task/contract"
	"mainplatform/module/registration"
	registrationcontract "mainplatform/module/registration/contract"
)

func serve(ctx context.Context, cfg model.Config) error {
	disc, err := newDiscussion(cfg)
	if err != nil {
		return err
	}
	issuer, verifier, err := newTokens(ctx, cfg.JWT)
	if err != nil {
		return err
	}

	repos, err := storage.NewMySQL(ctx, cfg.MySQL)
	if err != nil {
		return fmt.Errorf("open message storage: %w", err)
	}
	defer closeResource("message storage", repos)

	cache, err := redis.NewRedisCache(ctx, cfg.Redis)
	if err != nil {
		return fmt.Errorf("open Redis session cache: %w", err)
	}
	defer closeResource("Redis session cache", cache)

	store, err := session.NewCachedStore(cache, repos.Messages)
	if err != nil {
		return fmt.Errorf("assemble session storage: %w", err)
	}

	history, err := session.New(store, cfg.Session)
	if err != nil {
		return fmt.Errorf("assemble session manager: %w", err)
	}

	tasks, err := task.NewMySQL(ctx, taskcontract.MySQLConfig(cfg.MySQL))
	if err != nil {
		return fmt.Errorf("open task repository: %w", err)
	}
	defer closeResource("task repository", tasks)

	runs, err := runstore.NewMySQL(ctx, runcontract.MySQLConfig(cfg.MySQL))
	if err != nil {
		return fmt.Errorf("open run repository: %w", err)
	}
	defer closeResource("run repository", runs)

	docs, err := document.NewMySQL(ctx, documentcontract.MySQLConfig(cfg.MySQL))
	if err != nil {
		return fmt.Errorf("open document repository: %w", err)
	}
	defer closeResource("document repository", docs)

	users, err := auth.NewMySQL(ctx, cfg.Login)
	if err != nil {
		return fmt.Errorf("open user repository: %w", err)
	}
	defer closeResource("user repository", users)
	
	registrar , err := registration.New(ctx , cfg.Registration)
	if err != nil {
		return fmt.Errorf("open registration repository: %w", err)
	}
	defer closeResource("registration service", registrar)
	

	server, err := newGateway(ctx, cfg, orchestratorcontract.Dependencies{
		Discussion: disc,
		Session:    history,
		Tasks:      tasks,
		Runs:       runs,
		Documents:  docs,
		Generator:  docgen.New(docgencontract.Config{}),
	}, users , issuer, verifier,registrar)
	if err != nil {
		return err
	}
	return server.Start(ctx)
}

func newDiscussion(cfg model.Config) (discussioncontract.Discussion, error) {

	adapters := make([]llmcontract.ProviderAdapter , 0 , len(cfg.LLM))
	for _ , providerCfg := range cfg.LLM {
		adapter, err := llmprovider.NewOpenAIAdapter(providerCfg)
		if err != nil {
			 return nil, fmt.Errorf("configure LLM adapter %q: %w", providerCfg.Name, err)
		}
		adapters = append(adapters, adapter)
	}
	
	
	retry, err := llmprovider.NewExponentialRetryPolicy(2, 500*time.Millisecond, 8*time.Second)
	if err != nil {
		return nil, fmt.Errorf("configure LLM retry policy: %w", err)
	}
	provider, err := llmprovider.NewProvider(cfg.Routes, adapters, retry)
	if err != nil {
		return nil, fmt.Errorf("configure LLM routes: %w", err)
	}
	disc, err := discussion.New(provider, cfg.Discussion)
	if err != nil {
		return nil, fmt.Errorf("configure discussion (DISCUSSION_ROLES_FILE): %w", err)
	}
	return disc, nil
}

func newTokens(ctx context.Context, cfg authcontract.Config) (authcontract.TokenIssuer, authcontract.Authenticator, error) {
	issuer, err := auth.NewIssuer(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("configure JWT issuer: %w", err)
	}
	verifier, err := auth.NewVerifier(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("configure JWT verifier: %w", err)
	}
	if cfg.Algorithm == "RS256" {
		probe, err := issuer.Issue(ctx, authcontract.Principal{Subject: "startup-check"})
		if err != nil {
			return nil, nil, fmt.Errorf("test JWT_PRIVATE_KEY_FILE signing: %w", err)
		}
		if _, err := verifier.Authenticate(ctx, probe.Value); err != nil {
			return nil, nil, fmt.Errorf("verify JWT_PRIVATE_KEY_FILE and JWT_PUBLIC_KEY_FILE key pair: %w", err)
		}
	}
	return issuer, verifier, nil
}

func newGateway(ctx context.Context, cfg model.Config, deps orchestratorcontract.Dependencies,
	users authcontract.UserRepository, issuer authcontract.TokenIssuer, verifier authcontract.Authenticator,registrar registrationcontract.RegisterService,
) (*gatewaycontract.Server, error) {
	coordinator, err := orchestrator.New(deps)
	if err != nil {
		return nil, fmt.Errorf("assemble task orchestrator: %w", err)
	}
	login, err := auth.NewLogin(ctx, cfg.Login, users, issuer)
	if err != nil {
		return nil, fmt.Errorf("assemble login: %w", err)
	}
	
	server, err := gateway.New(cfg.Gateway, coordinator, verifier,registrar , login)
	if err != nil {
		return nil, fmt.Errorf("assemble HTTP gateway: %w", err)
	}
	return server, nil
}

func closeResource(name string, resource any) {
	if closer, ok := resource.(io.Closer); ok {
		if err := closer.Close(); err != nil {
			slog.Error("close resource", "resource", name, "error", err)
		}
	}
}
