package ingestion

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/logstorm/api/internal/database"
)

// LogProcessorForTest exposes flush for black-box unit tests.
type LogProcessorForTest struct {
	p *LogProcessor
}

func NewLogProcessorForTest(ch database.ClickHouseClient, dlq DLQPublisher, log zerolog.Logger) *LogProcessorForTest {
	return &LogProcessorForTest{
		p: &LogProcessor{ch: ch, dlq: dlq, log: log},
	}
}

func (t *LogProcessorForTest) FlushBatch(ctx context.Context, batch []*LogEvent) {
	t.p.flush(ctx, batch)
}

// ClassifyProduceErrorForTest exposes produce error classification by name.
func ClassifyProduceErrorForTest(err error) string {
	return classifyProduceError(err).String()
}

// NewRedpandaProducerForTest builds a producer without creating topics, so it
// can point at a fake, hung or stopped broker.
func NewRedpandaProducerForTest(brokers []string, topic, dlqTopic string, produceTimeout time.Duration) (*RedpandaProducer, error) {
	return newRedpandaProducer(brokers, topic, dlqTopic, produceTimeout, zerolog.Nop())
}
