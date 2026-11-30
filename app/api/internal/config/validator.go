package config

import (
	"fmt"

	"github.com/go-playground/validator/v10"
)

var validate = validator.New()

func Validate(cfg *Config) error {
	if err := validate.Struct(cfg); err != nil {
		return fmt.Errorf("config validation failed: %w", err)
	}

	// Cross Validation
	// MaxIdleConns <= MaxOpenConns
	if cfg.Database.MaxIdleConns > cfg.Database.MaxOpenConns {
		return fmt.Errorf("config validation failed: MaxIdleConns (%d) cannot be greater than MaxOpenConns (%d)",
			cfg.Database.MaxIdleConns, cfg.Database.MaxOpenConns)
	}

	// AccessTokenTTL < RefreshTokenTTL
	if cfg.Auth.AccessTokenTTL >= cfg.Auth.RefreshTokenTTL {
		return fmt.Errorf("config validation failed: AccessTokenTTL (%s) must be less than RefreshTokenTTL (%s)",
			cfg.Auth.AccessTokenTTL, cfg.Auth.RefreshTokenTTL)
	}

	// RateLimit: numeric limits must be positive when rate limiting is enabled
	if cfg.RateLimit.Enabled {
		rl := cfg.RateLimit.Ingestion
		if rl.RequestsPerSecond <= 0 {
			return fmt.Errorf("config validation failed: rate_limit.ingestion.requests_per_second must be > 0 when rate_limit is enabled")
		}
		if rl.RequestBurst <= 0 {
			return fmt.Errorf("config validation failed: rate_limit.ingestion.request_burst must be > 0 when rate_limit is enabled")
		}
		if rl.EventsPerSecond <= 0 {
			return fmt.Errorf("config validation failed: rate_limit.ingestion.events_per_second must be > 0 when rate_limit is enabled")
		}
		if rl.EventBurst <= 0 {
			return fmt.Errorf("config validation failed: rate_limit.ingestion.event_burst must be > 0 when rate_limit is enabled")
		}
	}

	return nil
}
