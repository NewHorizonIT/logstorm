package ingestion

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/logstorm/api/internal/database"
)

const (
	batchSize     = 100
	batchInterval = 5 * time.Second
)

const insertLogsQuery = `INSERT INTO logs
	(id, timestamp, project_id, environment, level, service, message, trace_id, span_id, source, attributes)
	VALUES`

type DLQPublisher interface {
	PublishDLQ(ctx context.Context, key string, data []byte) error
}

// groupConsumer is the part of *kgo.Client the processor uses.
type groupConsumer interface {
	PollRecords(ctx context.Context, maxPollRecords int) kgo.Fetches
	CommitRecords(ctx context.Context, rs ...*kgo.Record) error
	AllowRebalance()
	Close()
}

// LogProcessor moves log events from Redpanda to ClickHouse (or the DLQ).
//
// Delivery is at-least-once: an offset is committed only after every record
// up to it is in ClickHouse or the DLQ, so a crash causes re-reads
// (duplicates, handled by dedup on id) and never skips a record.
type LogProcessor struct {
	consumer groupConsumer
	ch       database.ClickHouseClient
	dlq      DLQPublisher
	log      zerolog.Logger
	state    *ConsumerState
	retry    retryConfig

	// mu guards held. It is held for one attempt (one ClickHouse insert and
	// one DLQ pass) and for the commit; the revoke/lost hooks take it too, so
	// a hook never interleaves with an attempt or a commit.
	mu   sync.Mutex
	held *heldBatch

	// rebalanceWanted is signalled (non-blocking, cap 1) when a rebalance is
	// blocked by BlockRebalanceOnPoll while a batch is still held.
	rebalanceWanted chan struct{}
}

// heldBatch is the batch of exactly one PollRecords call, kept in memory until
// every item is in ClickHouse or the DLQ.
type heldBatch struct {
	items []*batchItem
	// chAttempts counts ClickHouse attempts made on this batch, so the final
	// attempt on shutdown keeps the same ClickHouse/DLQ choice.
	chAttempts int
}

type batchItem struct {
	record *kgo.Record // used to commit and to filter by partition
	event  *LogEvent   // nil when the record did not unmarshal
	poison bool        // never sent to ClickHouse: unmarshal or Append failed
	done   bool        // in ClickHouse or the DLQ
}

func NewLogProcessor(brokers []string, topic, groupID string, ch database.ClickHouseClient, dlq DLQPublisher, log zerolog.Logger) (*LogProcessor, error) {
	p := newLogProcessor(nil, ch, dlq, log, defaultRetryConfig)
	opts := append([]kgo.Opt{
		kgo.SeedBrokers(brokers...),
		kgo.ConsumerGroup(groupID),
		kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
	}, p.hooks()...)

	client, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("create processor consumer: %w", err)
	}
	p.consumer = client
	return p, nil
}

func newLogProcessor(c groupConsumer, ch database.ClickHouseClient, dlq DLQPublisher, log zerolog.Logger, cfg retryConfig) *LogProcessor {
	return &LogProcessor{
		consumer:        c,
		ch:              ch,
		dlq:             dlq,
		log:             log,
		state:           NewConsumerState(),
		retry:           cfg,
		rebalanceWanted: make(chan struct{}, 1),
	}
}

// State exposes the consumer health state for readiness checks.
func (p *LogProcessor) State() *ConsumerState {
	return p.state
}

func (p *LogProcessor) Start(ctx context.Context) {
	p.log.Info().Msg("log processor started")

	for {
		pollCtx, cancel := context.WithTimeout(ctx, batchInterval)
		fetches := p.consumer.PollRecords(pollCtx, batchSize)
		cancel()

		for _, err := range p.state.RecordFetches(fetches) {
			p.log.Error().Err(err).Msg("consumer fetch error")
		}

		if fetches.NumRecords() > 0 {
			p.setHeld(newHeldBatch(fetches, p.log))
			if err := p.processHeld(ctx); err != nil {
				p.shutdown()
				return
			}
			p.setHeld(nil)
		}

		if ctx.Err() != nil {
			p.shutdown()
			return
		}

		// Required by BlockRebalanceOnPoll on every iteration, also after an
		// empty poll, or rebalances stay blocked forever.
		p.drainRebalanceWanted()
		p.consumer.AllowRebalance()
	}
}

// newHeldBatch unmarshals every record; records that fail are marked poison.
func newHeldBatch(fetches kgo.Fetches, log zerolog.Logger) *heldBatch {
	h := &heldBatch{}
	fetches.EachRecord(func(r *kgo.Record) {
		item := &batchItem{record: r}
		var event LogEvent
		if err := json.Unmarshal(r.Value, &event); err != nil {
			log.Error().Err(err).Str("topic", r.Topic).Int32("partition", r.Partition).Int64("offset", r.Offset).
				Msg("failed to unmarshal log event")
			item.poison = true
		} else {
			item.event = &event
		}
		h.items = append(h.items, item)
	})
	return h
}

func (h *heldBatch) allDone() bool {
	for _, it := range h.items {
		if !it.done {
			return false
		}
	}
	return true
}

func (p *LogProcessor) setHeld(h *heldBatch) {
	p.mu.Lock()
	p.held = h
	p.mu.Unlock()
}

// processHeld retries the held batch until every item is done, then commits.
// It returns ctx.Err() if ctx ends first; nothing is committed then.
func (p *LogProcessor) processHeld(ctx context.Context) error {
	b := newBackoff(p.retry.backoffInitial, p.retry.backoffMax)
	start := time.Now()

	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if p.attempt(ctx) {
			return nil
		}

		p.log.Error().Int("attempt", attempt).Dur("stuck_for", time.Since(start)).
			Msg("log batch not processed, retrying")

		yielded, err := b.wait(ctx, p.rebalanceWanted)
		for err == nil && yielded {
			// A rebalance is waiting on us. Let it run and keep retrying:
			// the revoke hook drops the items of partitions we lose.
			p.consumer.AllowRebalance()
			yielded, err = b.wait(ctx, p.rebalanceWanted)
		}
		if err != nil {
			return err
		}
	}
}

// attempt runs one step on the held batch and commits it once every item is
// done. It reports whether the batch is finished.
func (p *LogProcessor) attempt(ctx context.Context) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.step(ctx) {
		return false
	}
	p.commitHeld(ctx)
	return true
}

// step is one attempt on the held batch; the caller holds p.mu. While
// ClickHouse attempts remain it inserts the pending non-poison items and
// publishes pending poison items to the DLQ; afterwards it publishes every
// pending item to the DLQ. It reports whether every item is done.
func (p *LogProcessor) step(ctx context.Context) bool {
	h := p.held
	if h == nil {
		return true
	}

	if h.chAttempts <= p.retry.clickHouseRetries {
		if clean := h.pending(false); len(clean) > 0 {
			h.chAttempts++
			chCtx, cancel := context.WithTimeout(ctx, p.retry.attemptTimeout)
			err := p.insertClickHouse(chCtx, clean)
			cancel()
			if err != nil {
				p.log.Error().Err(err).Int("count", len(clean)).Int("clickhouse_attempt", h.chAttempts).
					Msg("clickhouse insert failed")
			}
		}
		p.publishPending(ctx, h.pending(true))
	} else {
		p.publishPending(ctx, h.pending(false))
		p.publishPending(ctx, h.pending(true))
	}

	return h.allDone()
}

// pending returns the items not done yet, either the poison ones or the others.
func (h *heldBatch) pending(poison bool) []*batchItem {
	var out []*batchItem
	for _, it := range h.items {
		if !it.done && it.poison == poison {
			out = append(out, it)
		}
	}
	return out
}

func (p *LogProcessor) publishPending(ctx context.Context, items []*batchItem) {
	if len(items) == 0 {
		return
	}
	dlqCtx, cancel := context.WithTimeout(ctx, p.retry.attemptTimeout)
	defer cancel()
	if err := p.publishDLQ(dlqCtx, items); err != nil {
		p.log.Error().Err(err).Msg("dlq publish failed")
	}
}

// insertClickHouse inserts the events of items. An Append error poisons the
// whole clickhouse-go batch, so the failing item is marked poison and the
// batch is prepared again without it. Items are marked done on success.
func (p *LogProcessor) insertClickHouse(ctx context.Context, items []*batchItem) error {
	for {
		var rows []*batchItem
		for _, it := range items {
			if !it.poison && !it.done {
				rows = append(rows, it)
			}
		}
		if len(rows) == 0 {
			return nil
		}

		rebuild, err := p.sendRows(ctx, rows)
		if err != nil {
			return err
		}
		if rebuild {
			continue
		}
		for _, it := range rows {
			it.done = true
		}
		return nil
	}
}

// sendRows inserts rows as one ClickHouse batch. On an Append error it marks
// that item poison and reports rebuild, without sending.
func (p *LogProcessor) sendRows(ctx context.Context, rows []*batchItem) (rebuild bool, err error) {
	b, err := p.ch.PrepareBatch(ctx, insertLogsQuery)
	if err != nil {
		return false, fmt.Errorf("prepare clickhouse batch: %w", err)
	}
	defer func() { _ = b.Close() }()

	for _, it := range rows {
		e := it.event
		if err := b.Append(e.ID, e.Timestamp, e.ProjectID, e.Environment, e.Level, e.Service,
			e.Message, e.TraceID, e.SpanID, e.Source, e.Attributes); err != nil {
			p.log.Error().Err(err).Str("event_id", e.ID.String()).Msg("append to clickhouse batch failed")
			it.poison = true
			return true, nil
		}
	}

	if err := b.Send(); err != nil {
		return false, fmt.Errorf("send clickhouse batch: %w", err)
	}
	return false, nil
}

// publishDLQ publishes the items not done yet and marks each success done, so
// a retry never publishes an item twice. It fails if any item is left.
func (p *LogProcessor) publishDLQ(ctx context.Context, items []*batchItem) error {
	var failed int
	var lastErr error
	for _, it := range items {
		if it.done {
			continue
		}
		key, data := string(it.record.Key), it.record.Value
		if it.event != nil {
			encoded, err := json.Marshal(it.event)
			if err != nil {
				failed++
				lastErr = fmt.Errorf("marshal event %s: %w", it.event.ID, err)
				continue
			}
			key, data = it.event.ID.String(), encoded
		}
		if err := p.dlq.PublishDLQ(ctx, key, data); err != nil {
			failed++
			lastErr = err
			continue
		}
		it.done = true
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d events not published to dlq: %w", failed, len(items), lastErr)
	}
	return nil
}

// commitHeld commits every record still in the held batch; the caller holds
// p.mu and has checked that every item is done.
//
// This is the only commit of the processor, and it runs after the batch is in
// ClickHouse or the DLQ: delivery is at-least-once. A failed commit is only
// logged: the next successful commit covers these offsets, and a crash before
// it re-reads them (duplicates, never loss).
func (p *LogProcessor) commitHeld(ctx context.Context) {
	h := p.held
	if h == nil || len(h.items) == 0 {
		return
	}
	records := make([]*kgo.Record, len(h.items))
	for i, it := range h.items {
		records[i] = it.record
	}

	// The batch is already stored: finish the commit even if shutdown began.
	commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), p.retry.attemptTimeout)
	defer cancel()
	if err := p.consumer.CommitRecords(commitCtx, records...); err != nil {
		p.log.Error().Err(err).Int("count", len(records)).Msg("commit offsets failed")
	}
}

// dropPartitions removes from the held batch every item of the partitions in
// m; the caller holds p.mu.
func (p *LogProcessor) dropPartitions(m map[string][]int32) {
	h := p.held
	if h == nil {
		return
	}
	lost := make(map[string]map[int32]struct{}, len(m))
	for topic, parts := range m {
		set := make(map[int32]struct{}, len(parts))
		for _, part := range parts {
			set[part] = struct{}{}
		}
		lost[topic] = set
	}
	kept := h.items[:0]
	for _, it := range h.items {
		if _, gone := lost[it.record.Topic][it.record.Partition]; !gone {
			kept = append(kept, it)
		}
	}
	h.items = kept
}

// shutdown makes one bounded last attempt on a held batch, commits it if it
// finished, then closes the consumer.
func (p *LogProcessor) shutdown() {
	p.mu.Lock()
	if p.held != nil {
		ctx, cancel := context.WithTimeout(context.Background(), p.retry.shutdownFlushTimeout)
		if p.step(ctx) {
			p.commitHeld(ctx)
		} else {
			p.log.Warn().Msg("log batch not processed at shutdown; it will be read again on restart")
		}
		cancel()
		p.held = nil
	}
	p.mu.Unlock()

	// Close leaves the group, which runs the revoke hook: it takes p.mu, so
	// p.mu must be released, and with BlockRebalanceOnPoll the hook waits for
	// AllowRebalance, so Close would hang without it.
	p.drainRebalanceWanted()
	p.consumer.AllowRebalance()
	p.consumer.Close()
	p.log.Info().Msg("log processor stopped")
}

// hooks returns the processor's own group callbacks. ConsumerState.Hooks is
// left to the live tail consumer.
func (p *LogProcessor) hooks() []kgo.Opt {
	return []kgo.Opt{
		kgo.OnPartitionsAssigned(func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
			p.state.Assign(m)
		}),
		kgo.OnPartitionsRevoked(func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
			p.onRevoked(m)
		}),
		kgo.OnPartitionsLost(func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
			p.onRevoked(m)
		}),
		kgo.OnPartitionsCallbackBlocked(func(context.Context, *kgo.Client) {
			p.onCallbackBlocked()
		}),
	}
}

func (p *LogProcessor) onRevoked(m map[string][]int32) {
	p.mu.Lock()
	p.dropPartitions(m)
	p.mu.Unlock()
	p.state.Revoke(m)
}

func (p *LogProcessor) onCallbackBlocked() {
	select {
	case p.rebalanceWanted <- struct{}{}:
	default:
	}
}

func (p *LogProcessor) drainRebalanceWanted() {
	select {
	case <-p.rebalanceWanted:
	default:
	}
}
