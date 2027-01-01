package ingestion

import (
	"context"
	"time"

	"github.com/rs/zerolog"

	"github.com/logstorm/api/internal/database"
)

// GroupConsumerForTest is the consumer surface the processor needs, so tests
// can drive Start with a fake instead of a broker.
type GroupConsumerForTest = groupConsumer

// RetryConfigForTest mirrors retryConfig for black-box tests.
type RetryConfigForTest struct {
	ClickHouseRetries    int
	BackoffInitial       time.Duration
	BackoffMax           time.Duration
	AttemptTimeout       time.Duration
	ShutdownFlushTimeout time.Duration
}

func (c RetryConfigForTest) toRetryConfig() retryConfig {
	return retryConfig{
		clickHouseRetries:    c.ClickHouseRetries,
		backoffInitial:       c.BackoffInitial,
		backoffMax:           c.BackoffMax,
		attemptTimeout:       c.AttemptTimeout,
		shutdownFlushTimeout: c.ShutdownFlushTimeout,
	}
}

// NewLogProcessorForTest builds a processor around a fake consumer.
func NewLogProcessorForTest(c GroupConsumerForTest, ch database.ClickHouseClient, dlq DLQPublisher, log zerolog.Logger, cfg RetryConfigForTest) *LogProcessor {
	return newLogProcessor(c, ch, dlq, log, cfg.toRetryConfig())
}

// SetRetryConfigForTest replaces the retry parameters; call before Start.
func (p *LogProcessor) SetRetryConfigForTest(cfg RetryConfigForTest) {
	p.retry = cfg.toRetryConfig()
}

// RevokeForTest runs the processor's OnPartitionsRevoked hook.
func (p *LogProcessor) RevokeForTest(m map[string][]int32) {
	p.onRevoked(m)
}

// AssignForTest runs the processor's OnPartitionsAssigned hook.
func (p *LogProcessor) AssignForTest(m map[string][]int32) {
	p.state.Assign(m)
}

// CallbackBlockedForTest runs the processor's OnPartitionsCallbackBlocked hook.
func (p *LogProcessor) CallbackBlockedForTest() {
	p.onCallbackBlocked()
}

// BackoffForTest exposes backoff with an injectable timer.
type BackoffForTest struct {
	b *backoff
}

func NewBackoffForTest(initial, max time.Duration, after func(time.Duration) <-chan time.Time) *BackoffForTest {
	b := newBackoff(initial, max)
	b.after = after
	return &BackoffForTest{b: b}
}

func (t *BackoffForTest) Wait(ctx context.Context, yield <-chan struct{}) (bool, error) {
	return t.b.wait(ctx, yield)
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
