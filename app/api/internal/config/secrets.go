package config

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

var KnownInsecureSecrets = []string{
	"change-me-to-a-secure-32-char-secret!",
	"staging-jwt-secret-must-be-32-chars!",
	"test-secret-key-minimum-32-chars!!",
	"12345678901234567890123456789012",
	"secret",
	"staging_secret",
	"postgres",
	"password",
}

const (
	ReasonMissing      = "missing"
	ReasonKnownDefault = "known_default"
	ReasonWildcardCORS = "wildcard_cors"
)

type SecretViolation struct {
	Field  string
	Reason string
}

func (e *SecretViolation) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Reason)
}

func isHardenedEnv(env string) bool {
	return env == "staging" || env == "production"
}

func ValidateEnvironment(cfg *Config) error {
	env := cfg.App.Environment
	var errs []error

	if isHardenedEnv(env) {
		if strings.TrimSpace(cfg.ClickHouse.Password) == "" {
			errs = append(errs, &SecretViolation{Field: "clickhouse.password", Reason: ReasonMissing})
		}

		secrets := []struct {
			field string
			value string
		}{
			{"database.password", cfg.Database.Password},
			{"clickhouse.password", cfg.ClickHouse.Password},
			{"auth.jwt_secret", cfg.Auth.JWTSecret},
		}
		for _, s := range secrets {
			// Trim so a placeholder with a trailing newline (e.g. read from a secrets file) still matches.
			v := strings.TrimSpace(s.value)
			if v != "" && slices.Contains(KnownInsecureSecrets, v) {
				errs = append(errs, &SecretViolation{Field: s.field, Reason: ReasonKnownDefault})
			}
		}
	}

	if env == "production" && slices.Contains(cfg.CORS.AllowedOrigins, "*") {
		errs = append(errs, &SecretViolation{Field: "cors.allowed_origins", Reason: ReasonWildcardCORS})
	}

	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("config rejected for environment %q: %w", env, errors.Join(errs...))
}
