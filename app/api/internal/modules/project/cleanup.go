package project

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	"github.com/logstorm/api/internal/config"
	"github.com/logstorm/api/internal/database"
	"github.com/logstorm/api/internal/logger"
)

const defaultCleanupInterval = time.Hour

type LogCleanupWorker struct {
	pool     *pgxpool.Pool
	ch       database.ClickHouseClient
	log      *logger.Logger
	interval time.Duration
}

func NewLogCleanupWorker(
	pool *pgxpool.Pool,
	ch database.ClickHouseClient,
	log *logger.Logger,
	cfg config.ProjectConfig,
) *LogCleanupWorker {
	interval := cfg.LogCleanupInterval
	if interval <= 0 {
		interval = defaultCleanupInterval
	}
	return &LogCleanupWorker{pool: pool, ch: ch, log: log, interval: interval}
}

func StartLogCleanupWorker(lc fx.Lifecycle, w *LogCleanupWorker) {
	var cancel context.CancelFunc

	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			var ctx context.Context
			ctx, cancel = context.WithCancel(context.Background())
			go w.run(ctx)
			return nil
		},
		OnStop: func(_ context.Context) error {
			cancel()
			return nil
		},
	})
}

func (w *LogCleanupWorker) run(ctx context.Context) {
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := w.cleanup(ctx); err != nil {
				w.log.Zerolog.Error().Err(err).Msg("project: orphaned log cleanup failed")
			}
		case <-ctx.Done():
			return
		}
	}
}

func (w *LogCleanupWorker) cleanup(ctx context.Context) error {
	rows, err := w.pool.Query(ctx, "SELECT id FROM projects")
	if err != nil {
		return fmt.Errorf("query project ids: %w", err)
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("scan project id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate project ids: %w", err)
	}

	// Safety guard: never delete logs if no projects are found —
	// protects against accidental full wipe on a Postgres connectivity blip.
	if len(ids) == 0 {
		w.log.Zerolog.Debug().Msg("project: cleanup skipped — no active projects found")
		return nil
	}

	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprintf("'%s'", id.String())
	}
	query := fmt.Sprintf(
		"ALTER TABLE logs DELETE WHERE project_id NOT IN (%s)",
		strings.Join(parts, ","),
	)

	if err := w.ch.Exec(ctx, query); err != nil {
		return fmt.Errorf("clickhouse delete orphaned logs: %w", err)
	}

	w.log.Zerolog.Info().
		Int("active_projects", len(ids)).
		Msg("project: orphaned log cleanup mutation submitted")
	return nil
}
