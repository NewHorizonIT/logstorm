package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"

	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
	"golang.org/x/time/rate"

	"github.com/logstorm/api/internal/config"
	"github.com/logstorm/api/internal/database"
	"github.com/logstorm/api/internal/logger"
	"github.com/logstorm/api/internal/migration"
	"github.com/logstorm/api/internal/modules/apikey"
	"github.com/logstorm/api/internal/modules/auth"
	"github.com/logstorm/api/internal/modules/project"
	"github.com/logstorm/api/internal/modules/user"
	"github.com/logstorm/api/internal/ratelimit"
)

var Module = fx.Module("bootstrap",
	fx.Provide(provideConfigFile),
	fx.Invoke(runMigrations),
	fx.Provide(
		config.Load,
		provideLoggingConfig,
		provideDatabaseConfig,
		provideClickHouseConfig,
		provideRateLimitConfig,
		provideProjectConfig,
		provideLogger,
		providePostgres,
		provideClickHouse,
		providePgPool,
		provideUserProvider,
		provideProjectVerifier,
		provideSDKRequestLimiter,
		provideSDKEventLimiter,
		provideAuthLoginLimiter,
		provideAuthRegisterLimiter,
		provideHealthHandler,
		provideConsumerStates,
		SetupRouter,
	),
	fx.Invoke(startServer),
)

// -- Config file -------------------------------------------------------------

func provideConfigFile() config.LoaderOptions {
	if cf := os.Getenv("APP_CONFIG_FILE"); cf != "" {
		return config.LoaderOptions{ConfigFile: cf}
	}
	return config.LoaderOptions{ConfigFile: "configs/config.yaml"}
}

// -- Migration ---------------------------------------------------------------

func runMigrations(_ *database.Postgres, _ database.ClickHouseClient, cfg *config.Config) error {
	return migration.Run(cfg.Database, cfg.ClickHouse)
}

// -- Config extractors -------------------------------------------------------

func provideLoggingConfig(cfg *config.Config) config.LoggingConfig {
	return cfg.Logging
}

func provideDatabaseConfig(cfg *config.Config) config.DatabaseConfig {
	return cfg.Database
}

func provideClickHouseConfig(cfg *config.Config) config.ClickHouseConfig {
	return cfg.ClickHouse
}

func provideRateLimitConfig(cfg *config.Config) config.RateLimitConfig {
	return cfg.RateLimit
}

func provideProjectConfig(cfg *config.Config) config.ProjectConfig {
	return cfg.Project
}

// -- Rate limiter providers --------------------------------------------------

// inactiveLimiterTTL is the duration after which an idle per-project limiter
// entry is evicted from the in-memory store.
const inactiveLimiterTTL = 10 * time.Minute

func provideSDKRequestLimiter(lc fx.Lifecycle, cfg config.RateLimitConfig) *ratelimit.SDKRequestLimiter {
	if !cfg.Enabled {
		return ratelimit.NewSDKRequestLimiter(nil, false)
	}
	store := ratelimit.NewInMemoryStore(
		rate.Limit(cfg.Ingestion.RequestsPerSecond),
		cfg.Ingestion.RequestBurst,
		inactiveLimiterTTL,
	)
	lc.Append(fx.Hook{
		OnStart: func(_ctx context.Context) error {
			store.Start(context.Background())
			return nil
		},
		OnStop: func(_ context.Context) error {
			store.Stop()
			return nil
		},
	})
	return ratelimit.NewSDKRequestLimiter(store, true)
}

func provideSDKEventLimiter(lc fx.Lifecycle, cfg config.RateLimitConfig) *ratelimit.SDKEventLimiter {
	if !cfg.Enabled {
		return ratelimit.NewSDKEventLimiter(nil, false)
	}
	store := ratelimit.NewInMemoryStore(
		rate.Limit(cfg.Ingestion.EventsPerSecond),
		cfg.Ingestion.EventBurst,
		inactiveLimiterTTL,
	)
	lc.Append(fx.Hook{
		OnStart: func(_ctx context.Context) error {
			store.Start(context.Background())
			return nil
		},
		OnStop: func(_ context.Context) error {
			store.Stop()
			return nil
		},
	})
	return ratelimit.NewSDKEventLimiter(store, true)
}

func provideAuthLoginLimiter(lc fx.Lifecycle, cfg config.RateLimitConfig) *ratelimit.AuthLoginLimiter {
	if !cfg.Enabled || cfg.Auth.LoginRequestsPerMinute == 0 {
		return ratelimit.NewAuthLoginLimiter(nil, false)
	}
	store := ratelimit.NewInMemoryStore(
		rate.Limit(float64(cfg.Auth.LoginRequestsPerMinute)/60.0),
		cfg.Auth.LoginBurst,
		inactiveLimiterTTL,
	)
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			store.Start(context.Background())
			return nil
		},
		OnStop: func(_ context.Context) error {
			store.Stop()
			return nil
		},
	})
	return ratelimit.NewAuthLoginLimiter(store, true)
}

func provideAuthRegisterLimiter(lc fx.Lifecycle, cfg config.RateLimitConfig) *ratelimit.AuthRegisterLimiter {
	if !cfg.Enabled || cfg.Auth.RegisterRequestsPerMinute == 0 {
		return ratelimit.NewAuthRegisterLimiter(nil, false)
	}
	store := ratelimit.NewInMemoryStore(
		rate.Limit(float64(cfg.Auth.RegisterRequestsPerMinute)/60.0),
		cfg.Auth.RegisterBurst,
		inactiveLimiterTTL,
	)
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			store.Start(context.Background())
			return nil
		},
		OnStop: func(_ context.Context) error {
			store.Stop()
			return nil
		},
	})
	return ratelimit.NewAuthRegisterLimiter(store, true)
}

// -- Domain providers -------------------------------------------------------

func provideUserProvider(userService *user.UserService) auth.UserProvider {
	return userService
}

// provideProjectVerifier adapts project.ProjectService to apikey.ProjectVerifier,
// translating project.ErrProjectNotFound → apikey.ErrProjectNotFound at the module boundary.
func provideProjectVerifier(svc *project.ProjectService) apikey.ProjectVerifier {
	return &projectVerifierAdapter{svc: svc}
}

type projectVerifierAdapter struct {
	svc *project.ProjectService
}

func (a *projectVerifierAdapter) VerifyProjectOwnership(ctx context.Context, projectID, ownerID uuid.UUID) error {
	if err := a.svc.VerifyProjectOwnership(ctx, projectID, ownerID); err != nil {
		if errors.Is(err, project.ErrProjectNotFound) {
			return apikey.ErrProjectNotFound
		}
		return err
	}
	return nil
}

// -- Infrastructure providers with lifecycle ---------------------------------

func provideLogger(lc fx.Lifecycle, cfg config.LoggingConfig) (*logger.Logger, error) {
	l, err := logger.New(cfg)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{
		OnStop: func(_ context.Context) error {
			return l.Close()
		},
	})
	return l, nil
}

func providePostgres(lc fx.Lifecycle, cfg config.DatabaseConfig) (*database.Postgres, error) {
	pg, err := database.Connect(cfg)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	if err := pg.Ping(); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	lc.Append(fx.Hook{
		OnStop: func(_ context.Context) error {
			pg.Close()
			return nil
		},
	})
	return pg, nil
}

func provideClickHouse(lc fx.Lifecycle, cfg config.ClickHouseConfig) (database.ClickHouseClient, error) {
	ch, err := database.NewClickHouse(cfg)
	if err != nil {
		return nil, fmt.Errorf("connect clickhouse: %w", err)
	}
	if err := ch.Ping(); err != nil {
		ch.Close()
		return nil, fmt.Errorf("ping clickhouse: %w", err)
	}
	if err := ch.HealthCheck(); err != nil {
		ch.Close()
		return nil, fmt.Errorf("clickhouse health check: %w", err)
	}
	lc.Append(fx.Hook{
		OnStop: func(_ context.Context) error {
			return ch.Close()
		},
	})
	return ch, nil
}

func providePgPool(pg *database.Postgres) *pgxpool.Pool {
	return pg.Pool
}

// -- HTTP server lifecycle ----------------------------------------------------
func startServer(lc fx.Lifecycle, cfg *config.Config, log *logger.Logger, router *gin.Engine, consumers consumerStates) {
	addr := net.JoinHostPort(cfg.Server.Host, strconv.Itoa(cfg.Server.Port))
	srv := &http.Server{Addr: addr, Handler: router}
	waitCtx, cancelWait := context.WithCancel(context.Background())

	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			go func() {
				start := time.Now()
				pending := waitConsumersReady(waitCtx, cfg.Health.StartupTimeout, consumers)
				if waitCtx.Err() != nil {
					return // shutting down before we ever listened
				}
				if len(pending) > 0 {
					log.Zerolog.Warn().Strs("consumers", pending).Dur("waited", time.Since(start)).
						Msg("consumers not assigned before startup timeout; starting server anyway")
				}
				log.Zerolog.Info().Str("address", addr).Dur("waited", time.Since(start)).Msg("server starting")
				if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					log.Zerolog.Error().Err(err).Msg("server error")
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			log.Zerolog.Info().Msg("server stopping")
			cancelWait()
			return srv.Shutdown(ctx)
		},
	})
}
