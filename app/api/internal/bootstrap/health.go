package bootstrap

import (
	"context"
	"sync"
	"time"

	"github.com/logstorm/api/internal/config"
	"github.com/logstorm/api/internal/database"
	"github.com/logstorm/api/internal/logger"
	"github.com/logstorm/api/internal/modules/health"
	"github.com/logstorm/api/internal/modules/ingestion"
	"github.com/logstorm/api/internal/modules/livetail"
)

// provideHealthHandler wires every readiness checker.
//
// Critical (failure → 503): postgres, clickhouse, redpanda, processor.
// Non-critical (failure → 200 "degraded"): livetail.
func provideHealthHandler(
	cfg *config.Config,
	log *logger.Logger,
	pg *database.Postgres,
	ch database.ClickHouseClient,
	producer *ingestion.RedpandaProducer,
	processor *ingestion.LogProcessor,
	tail *livetail.LiveTailConsumer,
) *health.Handler {
	t := ingestion.ConsumerThresholds{
		FetchErrorThreshold: cfg.Health.FetchErrorThreshold,
		StallThreshold:      cfg.Health.StallThreshold,
	}
	consumerCheck := func(s *ingestion.ConsumerState) func(context.Context) error {
		return func(context.Context) error { return s.Check(t) }
	}

	return health.NewHandler(
		config.Version,
		cfg.Health.Timeout,
		*log.Zerolog,
		health.FuncChecker{CheckName: "postgres", IsCritical: true, Fn: pg.PingContext},
		health.FuncChecker{CheckName: "clickhouse", IsCritical: true, Fn: ch.PingContext},
		health.FuncChecker{CheckName: "redpanda", IsCritical: true, Fn: producer.CheckTopics},
		health.FuncChecker{CheckName: "processor", IsCritical: true, Fn: consumerCheck(processor.State())},
		health.FuncChecker{CheckName: "livetail", IsCritical: false, Fn: consumerCheck(tail.State())},
	)
}

// consumerStates groups the consumers the HTTP server waits for at startup.
type consumerStates struct {
	processor *ingestion.ConsumerState
	livetail  *ingestion.ConsumerState
}

func provideConsumerStates(p *ingestion.LogProcessor, t *livetail.LiveTailConsumer) consumerStates {
	return consumerStates{processor: p.State(), livetail: t.State()}
}

// waitConsumersReady blocks until every consumer has received its first
// partition assignment, or until timeout/ctx expires. It returns the names of
// consumers that were still unassigned.
func waitConsumersReady(ctx context.Context, timeout time.Duration, s consumerStates) []string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	named := map[string]*ingestion.ConsumerState{"processor": s.processor, "livetail": s.livetail}
	var (
		mu      sync.Mutex
		pending []string
		wg      sync.WaitGroup
	)
	for name, st := range named {
		wg.Add(1)
		go func(name string, st *ingestion.ConsumerState) {
			defer wg.Done()
			if err := st.WaitAssigned(ctx); err != nil {
				mu.Lock()
				pending = append(pending, name)
				mu.Unlock()
			}
		}(name, st)
	}
	wg.Wait()
	return pending
}
