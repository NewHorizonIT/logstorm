package migration

import (
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/clickhouse"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/logstorm/api/internal/config"
	migrations "github.com/logstorm/api/migrations"
	clickhousemigrations "github.com/logstorm/api/migrations/clickhouse"
)

func Run(dbCfg config.DatabaseConfig, chCfg config.ClickHouseConfig) error {
	if err := runPostgres(dbCfg); err != nil {
		return fmt.Errorf("postgres migration: %w", err)
	}
	if err := runClickHouse(chCfg); err != nil {
		return fmt.Errorf("clickhouse migration: %w", err)
	}
	return nil
}

func runPostgres(cfg config.DatabaseConfig) error {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}

	sslMode := "disable"
	if cfg.TLSEnabled {
		sslMode = "require"
	}
	dsn := fmt.Sprintf("pgx5://%s:%s@%s:%d/%s?sslmode=%s",
		cfg.Username, cfg.Password, cfg.Host, cfg.Port, cfg.Name, sslMode)

	m, err := migrate.NewWithSourceInstance("iofs", src, dsn)
	if err != nil {
		return err
	}
	defer m.Close()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}

func runClickHouse(cfg config.ClickHouseConfig) error {
	src, err := iofs.New(clickhousemigrations.FS, ".")
	if err != nil {
		return err
	}

	dsn := fmt.Sprintf("clickhouse://%s:%d/%s?username=%s&password=%s",
		cfg.Host, cfg.NativePort, cfg.Database, cfg.Username, cfg.Password)

	m, err := migrate.NewWithSourceInstance("iofs", src, dsn)
	if err != nil {
		return err
	}
	defer m.Close()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return err
	}
	return nil
}
