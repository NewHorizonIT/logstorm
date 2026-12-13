package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	dockerConfig  = "../../configs/config.docker.yaml"
	stagingConfig = "../../configs/config.staging.yaml"

	strongJWT = "k3Jx9vQ2mZ8pL5nR7tW4yB6cD1fG0hAe"
	strongPG  = "pg-Strong-Passw0rd-for-tests"
	strongCH  = "ch-Strong-Passw0rd-for-tests"
)

// setSecrets sets (or blanks) the three secret env vars. An empty value is
// treated by Viper as unset, so the YAML value ("") is used instead.
func setSecrets(t *testing.T, pg, ch, jwt string) {
	t.Helper()
	t.Setenv("DATABASE_PASSWORD", pg)
	t.Setenv("CLICKHOUSE_PASSWORD", ch)
	t.Setenv("AUTH_JWT_SECRET", jwt)
}

// violations extracts every *SecretViolation from a (joined) error.
func violations(err error) []*SecretViolation {
	var out []*SecretViolation
	var walk func(error)
	walk = func(e error) {
		if e == nil {
			return
		}
		// Walk the tree by hand: errors.As would return only the first violation.
		if v, ok := e.(*SecretViolation); ok { //nolint:errorlint // intentional per-node check

			out = append(out, v)
			return
		}
		if j, ok := e.(interface{ Unwrap() []error }); ok {
			for _, inner := range j.Unwrap() {
				walk(inner)
			}
			return
		}
		walk(errors.Unwrap(e))
	}
	walk(err)
	return out
}

func TestCommittedConfigs_ContainNoSecrets(t *testing.T) {
	for _, file := range []string{dockerConfig, stagingConfig} {
		setSecrets(t, strongPG, strongCH, "")

		// JWT secret is blank in the file, so loading without the env must fail.
		_, err := Load(LoaderOptions{ConfigFile: file})
		require.Error(t, err, file)
		assert.Contains(t, err.Error(), "JWTSecret", file)
	}
}

func TestLoad_DockerConfig_WithEnvSecrets(t *testing.T) {
	setSecrets(t, strongPG, strongCH, strongJWT)

	cfg, err := Load(LoaderOptions{ConfigFile: dockerConfig})
	require.NoError(t, err)
	assert.Equal(t, strongPG, cfg.Database.Password)
	assert.Equal(t, strongCH, cfg.ClickHouse.Password)
	assert.Equal(t, strongJWT, cfg.Auth.JWTSecret)
}

func TestLoad_MissingJWTSecret_Fails(t *testing.T) {
	setSecrets(t, strongPG, strongCH, "")

	_, err := Load(LoaderOptions{ConfigFile: dockerConfig})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "JWTSecret")
}

func TestLoad_MissingDatabasePassword_Fails(t *testing.T) {
	setSecrets(t, "", strongCH, strongJWT)

	_, err := Load(LoaderOptions{ConfigFile: dockerConfig})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Database.Password")
}

func TestLoad_ClickHousePassword_OptionalInDevelopment(t *testing.T) {
	setSecrets(t, strongPG, "", strongJWT)

	cfg, err := Load(LoaderOptions{ConfigFile: dockerConfig})
	require.NoError(t, err)
	assert.Empty(t, cfg.ClickHouse.Password)
}

func TestLoad_ClickHousePassword_RequiredInStaging(t *testing.T) {
	setSecrets(t, strongPG, "", strongJWT)

	_, err := Load(LoaderOptions{ConfigFile: stagingConfig})
	require.Error(t, err)

	vs := violations(err)
	require.Len(t, vs, 1)
	assert.Equal(t, "clickhouse.password", vs[0].Field)
	assert.Equal(t, ReasonMissing, vs[0].Reason)
}

func TestLoad_Staging_WithStrongSecrets(t *testing.T) {
	setSecrets(t, strongPG, strongCH, strongJWT)

	_, err := Load(LoaderOptions{ConfigFile: stagingConfig})
	require.NoError(t, err)
}

func TestLoad_KnownDefaultSecrets_RejectedInHardenedEnvs(t *testing.T) {
	for _, env := range []string{"staging", "production"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("APP_ENVIRONMENT", env)
			setSecrets(t, "secret", "staging_secret", "change-me-to-a-secure-32-char-secret!")

			_, err := Load(LoaderOptions{ConfigFile: dockerConfig})
			require.Error(t, err)

			fields := map[string]string{}
			for _, v := range violations(err) {
				fields[v.Field] = v.Reason
			}
			assert.Equal(t, map[string]string{
				"database.password":   ReasonKnownDefault,
				"clickhouse.password": ReasonKnownDefault,
				"auth.jwt_secret":     ReasonKnownDefault,
			}, fields)
		})
	}
}

func TestValidateEnvironment_KnownDefaultWithSurroundingWhitespace(t *testing.T) {
	cfg := &Config{
		App:        AppConfig{Environment: "production"},
		Database:   DatabaseConfig{Password: strongPG},
		ClickHouse: ClickHouseConfig{Password: "  secret\t"},
		Auth:       AuthConfig{JWTSecret: "change-me-to-a-secure-32-char-secret!\n"},
		CORS:       CORSConfig{AllowedOrigins: []string{"https://app.example.com"}},
	}

	fields := map[string]string{}
	for _, v := range violations(ValidateEnvironment(cfg)) {
		fields[v.Field] = v.Reason
	}
	assert.Equal(t, map[string]string{
		"clickhouse.password": ReasonKnownDefault,
		"auth.jwt_secret":     ReasonKnownDefault,
	}, fields)
}

func TestValidateEnvironment_WhitespaceOnlyClickHousePassword_Missing(t *testing.T) {
	cfg := &Config{
		App:        AppConfig{Environment: "staging"},
		Database:   DatabaseConfig{Password: strongPG},
		ClickHouse: ClickHouseConfig{Password: "   "},
		Auth:       AuthConfig{JWTSecret: strongJWT},
	}

	vs := violations(ValidateEnvironment(cfg))
	require.Len(t, vs, 1)
	assert.Equal(t, "clickhouse.password", vs[0].Field)
	assert.Equal(t, ReasonMissing, vs[0].Reason)
}

func TestLoad_KnownDefaultSecrets_AllowedInDevelopment(t *testing.T) {
	setSecrets(t, "secret", "secret", "change-me-to-a-secure-32-char-secret!")

	_, err := Load(LoaderOptions{ConfigFile: dockerConfig})
	require.NoError(t, err)
}

func TestLoad_Errors_NeverContainSecretValues(t *testing.T) {
	t.Setenv("APP_ENVIRONMENT", "production")
	setSecrets(t, "postgres", "staging_secret", "staging-jwt-secret-must-be-32-chars!")

	_, err := Load(LoaderOptions{ConfigFile: dockerConfig})
	require.Error(t, err)

	msg := err.Error()
	for _, secret := range []string{"staging_secret", "staging-jwt-secret-must-be-32-chars!"} {
		assert.False(t, strings.Contains(msg, secret), "error message leaks %q: %s", secret, msg)
	}
}

func TestValidateEnvironment_WildcardCORS(t *testing.T) {
	base := func(env string) *Config {
		return &Config{
			App:        AppConfig{Environment: env},
			Database:   DatabaseConfig{Password: strongPG},
			ClickHouse: ClickHouseConfig{Password: strongCH},
			Auth:       AuthConfig{JWTSecret: strongJWT},
			CORS:       CORSConfig{AllowedOrigins: []string{"https://app.example.com", "*"}},
		}
	}

	err := ValidateEnvironment(base("production"))
	require.Error(t, err)
	vs := violations(err)
	require.Len(t, vs, 1)
	assert.Equal(t, "cors.allowed_origins", vs[0].Field)
	assert.Equal(t, ReasonWildcardCORS, vs[0].Reason)

	var sv *SecretViolation
	assert.True(t, errors.As(err, &sv))

	assert.NoError(t, ValidateEnvironment(base("development")))
	assert.NoError(t, ValidateEnvironment(base("test")))
}
