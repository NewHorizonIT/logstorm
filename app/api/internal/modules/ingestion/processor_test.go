package ingestion_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/column"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/logstorm/api/internal/database"
	"github.com/logstorm/api/internal/modules/ingestion"
)

const procTopic = "logs"

var errSink = errors.New("sink unavailable")

// --- fake groupConsumer ---

// fakeConsumer hands out queued fetches, then blocks in PollRecords until the
// poll context ends. It records every call in order.
type fakeConsumer struct {
	mu        sync.Mutex
	queue     []kgo.Fetches
	calls     []string
	commits   [][]*kgo.Record
	commitErr error
	onCommit  func()
}

var _ ingestion.GroupConsumerForTest = (*fakeConsumer)(nil)

func (c *fakeConsumer) PollRecords(ctx context.Context, _ int) kgo.Fetches {
	c.mu.Lock()
	c.calls = append(c.calls, "poll")
	if len(c.queue) > 0 {
		f := c.queue[0]
		c.queue = c.queue[1:]
		c.mu.Unlock()
		return f
	}
	c.mu.Unlock()
	<-ctx.Done()
	return kgo.Fetches{}
}

func (c *fakeConsumer) CommitRecords(_ context.Context, rs ...*kgo.Record) error {
	if c.onCommit != nil {
		c.onCommit()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "commit")
	if c.commitErr != nil {
		return c.commitErr
	}
	c.commits = append(c.commits, rs)
	return nil
}

func (c *fakeConsumer) AllowRebalance() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "allow")
}

func (c *fakeConsumer) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, "close")
}

func (c *fakeConsumer) commitCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.commits)
}

func (c *fakeConsumer) committed() []*kgo.Record {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*kgo.Record
	for _, rs := range c.commits {
		out = append(out, rs...)
	}
	return out
}

func (c *fakeConsumer) callLog() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

func (c *fakeConsumer) count(call string) int {
	n := 0
	for _, s := range c.callLog() {
		if s == call {
			n++
		}
	}
	return n
}

// --- fake ClickHouse ---

// fakeClickHouse behaves like clickhouse-go: after one failed Append, every
// later Append and Send on that batch return the same error.
type fakeClickHouse struct {
	mu           sync.Mutex
	prepareCalls int
	sendCalls    int
	appendsPer   []int
	inserted     []uuid.UUID

	prepareFn func(ctx context.Context) error // nil = succeed
	sendErr   func(sendN int) error           // nil = succeed; sendN starts at 1
	appendErr func(id uuid.UUID) error        // nil = succeed
	onSend    func()
}

var _ database.ClickHouseClient = (*fakeClickHouse)(nil)

func (f *fakeClickHouse) PrepareBatch(ctx context.Context, _ string) (driver.Batch, error) {
	f.mu.Lock()
	f.prepareCalls++
	f.appendsPer = append(f.appendsPer, 0)
	idx := len(f.appendsPer) - 1
	fn := f.prepareFn
	f.mu.Unlock()
	if fn != nil {
		if err := fn(ctx); err != nil {
			return nil, err
		}
	}
	return &fakeBatch{ch: f, idx: idx}, nil
}

func (f *fakeClickHouse) Exec(context.Context, string, ...interface{}) error { return nil }
func (f *fakeClickHouse) Query(context.Context, string, ...interface{}) (driver.Rows, error) {
	return nil, nil
}
func (f *fakeClickHouse) QueryRow(context.Context, string, ...interface{}) driver.Row { return nil }
func (f *fakeClickHouse) Ping() error                                                 { return nil }
func (f *fakeClickHouse) PingContext(context.Context) error                           { return nil }
func (f *fakeClickHouse) HealthCheck() error                                          { return nil }
func (f *fakeClickHouse) Close() error                                                { return nil }

func (f *fakeClickHouse) insertedIDs() []uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID(nil), f.inserted...)
}

func (f *fakeClickHouse) prepares() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prepareCalls
}

func (f *fakeClickHouse) appendsPerBatch() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.appendsPer...)
}

type fakeBatch struct {
	ch   *fakeClickHouse
	idx  int
	rows []uuid.UUID
	err  error
	sent bool
}

var _ driver.Batch = (*fakeBatch)(nil)

func (b *fakeBatch) Append(v ...any) error {
	if b.err != nil {
		return b.err
	}
	id := v[0].(uuid.UUID)
	if b.ch.appendErr != nil {
		if err := b.ch.appendErr(id); err != nil {
			b.err = err
			return err
		}
	}
	b.ch.mu.Lock()
	b.ch.appendsPer[b.idx]++
	b.ch.mu.Unlock()
	b.rows = append(b.rows, id)
	return nil
}

func (b *fakeBatch) Send() error {
	b.ch.mu.Lock()
	b.ch.sendCalls++
	n := b.ch.sendCalls
	b.ch.mu.Unlock()
	if b.ch.onSend != nil {
		b.ch.onSend()
	}
	if b.err != nil {
		return b.err
	}
	if b.ch.sendErr != nil {
		if err := b.ch.sendErr(n); err != nil {
			return err
		}
	}
	b.sent = true
	b.ch.mu.Lock()
	b.ch.inserted = append(b.ch.inserted, b.rows...)
	b.ch.mu.Unlock()
	return nil
}

func (b *fakeBatch) AppendStruct(any) error        { return nil }
func (b *fakeBatch) Column(int) driver.BatchColumn { return nil }
func (b *fakeBatch) Flush() error                  { return nil }
func (b *fakeBatch) Abort() error                  { return nil }
func (b *fakeBatch) IsSent() bool                  { return b.sent }
func (b *fakeBatch) Rows() int                     { return len(b.rows) }
func (b *fakeBatch) Columns() []column.Interface   { return nil }
func (b *fakeBatch) Close() error                  { return nil }

func alwaysFail(int) error { return errSink }

// --- fake DLQ ---

type fakeDLQ struct {
	mu        sync.Mutex
	attempts  map[string]int
	published map[string]int
	errFn     func(key string, attempt int) error // nil = succeed; attempt starts at 1
}

func newFakeDLQ() *fakeDLQ {
	return &fakeDLQ{attempts: map[string]int{}, published: map[string]int{}}
}

func (f *fakeDLQ) PublishDLQ(_ context.Context, key string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts[key]++
	if f.errFn != nil {
		if err := f.errFn(key, f.attempts[key]); err != nil {
			return err
		}
	}
	f.published[key]++
	return nil
}

func (f *fakeDLQ) attemptsFor(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attempts[key]
}

func (f *fakeDLQ) publishedCounts() map[string]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]int, len(f.published))
	for k, v := range f.published {
		out[k] = v
	}
	return out
}

func dlqAlwaysFails(string, int) error { return errSink }

// --- records ---

func sampleEvent() *ingestion.LogEvent {
	return &ingestion.LogEvent{
		ID:          uuid.New(),
		Timestamp:   time.Now().UTC(),
		ProjectID:   uuid.New(),
		Environment: "production",
		Level:       "info",
		Service:     "api",
		Message:     "hello world",
		Source:      "sdk",
		Attributes:  map[string]string{},
	}
}

type testRecord struct {
	rec   *kgo.Record
	event *ingestion.LogEvent // nil for a record that does not unmarshal
}

func (r testRecord) dlqKey() string {
	if r.event != nil {
		return r.event.ID.String()
	}
	return string(r.rec.Key)
}

func eventRecord(t *testing.T, partition int32, offset int64) testRecord {
	t.Helper()
	ev := sampleEvent()
	data, err := json.Marshal(ev)
	require.NoError(t, err)
	return testRecord{
		rec:   &kgo.Record{Topic: procTopic, Partition: partition, Offset: offset, Key: []byte(ev.ID.String()), Value: data},
		event: ev,
	}
}

func badRecord(partition int32, offset int64) testRecord {
	return testRecord{rec: &kgo.Record{
		Topic: procTopic, Partition: partition, Offset: offset,
		Key: []byte(fmt.Sprintf("bad-%d-%d", partition, offset)), Value: []byte("{not json"),
	}}
}

func fetchesOf(recs ...testRecord) kgo.Fetches {
	byPart := map[int32][]*kgo.Record{}
	var order []int32
	for _, r := range recs {
		if _, ok := byPart[r.rec.Partition]; !ok {
			order = append(order, r.rec.Partition)
		}
		byPart[r.rec.Partition] = append(byPart[r.rec.Partition], r.rec)
	}
	ft := kgo.FetchTopic{Topic: procTopic}
	for _, p := range order {
		ft.Partitions = append(ft.Partitions, kgo.FetchPartition{Partition: p, Records: byPart[p]})
	}
	return kgo.Fetches{{Topics: []kgo.FetchTopic{ft}}}
}

func ids(recs ...testRecord) []uuid.UUID {
	var out []uuid.UUID
	for _, r := range recs {
		if r.event != nil {
			out = append(out, r.event.ID)
		}
	}
	return out
}

func kgoRecords(recs ...testRecord) []*kgo.Record {
	out := make([]*kgo.Record, len(recs))
	for i, r := range recs {
		out[i] = r.rec
	}
	return out
}

// --- harness ---

func fastRetry() ingestion.RetryConfigForTest {
	return ingestion.RetryConfigForTest{
		ClickHouseRetries:    3,
		BackoffInitial:       time.Millisecond,
		BackoffMax:           5 * time.Millisecond,
		AttemptTimeout:       time.Second,
		ShutdownFlushTimeout: 200 * time.Millisecond,
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type harness struct {
	p      *ingestion.LogProcessor
	c      *fakeConsumer
	logs   *syncBuffer
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

func newHarness(c *fakeConsumer, ch *fakeClickHouse, dlq *fakeDLQ, cfg ingestion.RetryConfigForTest) *harness {
	logs := &syncBuffer{}
	p := ingestion.NewLogProcessorForTest(c, ch, dlq, zerolog.New(logs), cfg)
	ctx, cancel := context.WithCancel(context.Background())
	return &harness{p: p, c: c, logs: logs, ctx: ctx, cancel: cancel, done: make(chan struct{})}
}

func (h *harness) start() *harness {
	go func() {
		defer close(h.done)
		h.p.Start(h.ctx)
	}()
	return h
}

func startProcessor(t *testing.T, c *fakeConsumer, ch *fakeClickHouse, dlq *fakeDLQ, cfg ingestion.RetryConfigForTest) *harness {
	t.Helper()
	h := newHarness(c, ch, dlq, cfg).start()
	t.Cleanup(func() { h.stop(t) })
	return h
}

// stop cancels Start and waits for it to return.
func (h *harness) stop(t *testing.T) {
	t.Helper()
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(3 * time.Second):
		t.Fatal("Start did not return after ctx was cancelled")
	}
}

func eventually(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	require.Eventually(t, cond, 3*time.Second, 2*time.Millisecond, msg)
}

// --- commit by processing result ---

func TestProcessor_ClickHouseOK_CommitsAllRecords(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 10), eventRecord(t, 0, 11), eventRecord(t, 1, 5)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	startProcessor(t, c, &fakeClickHouse{}, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	assert.ElementsMatch(t, kgoRecords(recs...), c.committed())
}

func TestProcessor_ClickHouseFailsDLQOK_CommitsAllRecords(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 1, 1), eventRecord(t, 2, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	startProcessor(t, c, &fakeClickHouse{sendErr: alwaysFail}, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch in DLQ must be committed")
	assert.ElementsMatch(t, kgoRecords(recs...), c.committed())
}

func TestProcessor_ClickHouseAndDLQFail_DoesNotCommit(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	h := startProcessor(t, c, &fakeClickHouse{sendErr: alwaysFail}, dlq, fastRetry())

	eventually(t, func() bool { return dlq.attemptsFor(recs[0].dlqKey()) >= 3 }, "processor must keep retrying")
	h.stop(t)
	assert.Zero(t, c.commitCount())
}

func TestProcessor_DLQPartialFailure_DoesNotCommit(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2), eventRecord(t, 0, 3)}
	bad := recs[1].dlqKey()
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = func(key string, _ int) error {
		if key == bad {
			return errSink
		}
		return nil
	}
	h := startProcessor(t, c, &fakeClickHouse{sendErr: alwaysFail}, dlq, fastRetry())

	eventually(t, func() bool { return dlq.attemptsFor(bad) >= 3 }, "processor must keep retrying the failed event")
	h.stop(t)
	assert.Zero(t, c.commitCount())
}

func TestProcessor_DLQPartialFailure_RetryPublishesOnlyFailed(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2), eventRecord(t, 0, 3)}
	flaky := recs[1].dlqKey()
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = func(key string, attempt int) error {
		if key == flaky && attempt <= 2 {
			return errSink
		}
		return nil
	}
	startProcessor(t, c, &fakeClickHouse{sendErr: alwaysFail}, dlq, fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed once the DLQ recovers")
	assert.Equal(t, map[string]int{recs[0].dlqKey(): 1, recs[1].dlqKey(): 1, recs[2].dlqKey(): 1}, dlq.publishedCounts())
}

func TestProcessor_CommitCalledAfterSendReturns(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2)}
	ch := &fakeClickHouse{}
	var insertedAtCommit atomic.Int64
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	c.onCommit = func() { insertedAtCommit.Store(int64(len(ch.insertedIDs()))) }
	startProcessor(t, c, ch, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	assert.EqualValues(t, 2, insertedAtCommit.Load(), "rows must be in ClickHouse before the commit")
}

// --- retry and backoff ---

func TestProcessor_FailedBatch_RetriedWithoutRestart(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 1, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{sendErr: func(n int) error {
		if n <= 2 {
			return errSink
		}
		return nil
	}}
	startProcessor(t, c, ch, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed after ClickHouse recovers")
	assert.ElementsMatch(t, ids(recs...), ch.insertedIDs())
}

func TestProcessor_HeldBatch_NoPollUntilProcessed(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = func(_ string, attempt int) error {
		if attempt <= 3 {
			return errSink
		}
		return nil
	}
	startProcessor(t, c, &fakeClickHouse{sendErr: alwaysFail}, dlq, fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	calls := c.callLog()
	commitAt := indexOf(calls, "commit")
	assert.Equal(t, 1, countIn(calls[:commitAt], "poll"), "no poll may happen while a batch is held: %v", calls)
}

func TestProcessor_CancelDuringBackoff_DoesNotCommit(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	ch := &fakeClickHouse{sendErr: alwaysFail}
	cfg := fastRetry()
	cfg.BackoffInitial, cfg.BackoffMax = time.Hour, time.Hour
	h := startProcessor(t, c, ch, dlq, cfg)

	eventually(t, func() bool { return ch.prepares() >= 1 }, "first attempt must run")
	h.stop(t)
	assert.Zero(t, c.commitCount())
}

func TestProcessor_ClickHouseFails_FourAttemptsThenDLQ(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{sendErr: alwaysFail}
	dlq := newFakeDLQ()
	startProcessor(t, c, ch, dlq, fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed via the DLQ")
	assert.Equal(t, 4, ch.prepares(), "one attempt plus 3 retries before the DLQ")
}

func TestProcessor_DLQKeepsFailing_RetriesPastClickHouseLimit(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	startProcessor(t, c, &fakeClickHouse{sendErr: alwaysFail}, dlq, fastRetry())

	eventually(t, func() bool { return dlq.attemptsFor(recs[0].dlqKey()) >= 10 }, "DLQ must be retried without limit")
}

func TestProcessor_RetryLongerThanStallThreshold_StateReportsStalled(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	ch := &fakeClickHouse{sendErr: alwaysFail}
	h := newHarness(c, ch, dlq, fastRetry())
	h.p.AssignForTest(map[string][]int32{procTopic: {0}})
	h.start()
	t.Cleanup(func() { h.stop(t) })

	eventually(t, func() bool {
		return errors.Is(h.p.State().Check(ingestion.ConsumerThresholds{StallThreshold: 50 * time.Millisecond}), ingestion.ErrStalled)
	}, "a processor stuck retrying must report stalled")
}

func TestProcessor_RetryFailure_LogsErrorWithAttempt(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	h := startProcessor(t, c, &fakeClickHouse{sendErr: alwaysFail}, dlq, fastRetry())

	eventually(t, func() bool { return strings.Contains(h.logs.String(), `"attempt":3`) }, "each failed attempt must be logged with its number")
	assert.Contains(t, h.logs.String(), `"level":"error"`)
}

func TestProcessor_CommitError_ContinuesPolling(t *testing.T) {
	first := []testRecord{eventRecord(t, 0, 1)}
	second := []testRecord{eventRecord(t, 0, 2)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(first...), fetchesOf(second...)}, commitErr: errSink}
	ch := &fakeClickHouse{}
	startProcessor(t, c, ch, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return len(ch.insertedIDs()) == 2 }, "the next batch must be processed after a commit error")
	assert.ElementsMatch(t, ids(append(first, second...)...), ch.insertedIDs())
}

func TestProcessor_FetchErrorOnlyPoll_LogsError(t *testing.T) {
	f := kgo.Fetches{{Topics: []kgo.FetchTopic{{
		Topic:      procTopic,
		Partitions: []kgo.FetchPartition{{Partition: 0, Err: errors.New("leader not available")}},
	}}}}
	c := &fakeConsumer{queue: []kgo.Fetches{f}}
	h := startProcessor(t, c, &fakeClickHouse{}, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return strings.Contains(h.logs.String(), "leader not available") }, "fetch error must be logged")
}

// --- unmarshal and Append errors ---

func TestProcessor_UnmarshalErrorDLQOK_CommitsWithBatch(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), badRecord(0, 2), eventRecord(t, 0, 3)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	startProcessor(t, c, &fakeClickHouse{}, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	assert.ElementsMatch(t, kgoRecords(recs...), c.committed())
}

func TestProcessor_UnmarshalErrorDLQFails_DoesNotCommit(t *testing.T) {
	bad := badRecord(0, 2)
	recs := []testRecord{eventRecord(t, 0, 1), bad}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = func(key string, _ int) error {
		if key == bad.dlqKey() {
			return errSink
		}
		return nil
	}
	h := startProcessor(t, c, &fakeClickHouse{}, dlq, fastRetry())

	eventually(t, func() bool { return dlq.attemptsFor(bad.dlqKey()) >= 3 }, "processor must keep retrying the DLQ")
	h.stop(t)
	assert.Zero(t, c.commitCount())
}

func TestProcessor_UnmarshalError_NeverSentToClickHouse(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), badRecord(0, 2), eventRecord(t, 0, 3)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{sendErr: func(n int) error {
		if n == 1 {
			return errSink
		}
		return nil
	}}
	startProcessor(t, c, ch, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	assert.Equal(t, []int{2, 2}, ch.appendsPerBatch(), "only the two valid events may be appended, on every attempt")
}

func TestProcessor_AppendError_EventPublishedToDLQ(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2)}
	poison := recs[0].event.ID
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{appendErr: func(id uuid.UUID) error {
		if id == poison {
			return errors.New("bad field type")
		}
		return nil
	}}
	dlq := newFakeDLQ()
	startProcessor(t, c, ch, dlq, fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	assert.Equal(t, map[string]int{poison.String(): 1}, dlq.publishedCounts())
}

func TestProcessor_AppendErrorDLQFails_DoesNotCommit(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2)}
	poison := recs[0].event.ID
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{appendErr: func(id uuid.UUID) error {
		if id == poison {
			return errors.New("bad field type")
		}
		return nil
	}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	h := startProcessor(t, c, ch, dlq, fastRetry())

	eventually(t, func() bool { return dlq.attemptsFor(poison.String()) >= 3 }, "processor must keep retrying the DLQ")
	h.stop(t)
	assert.Zero(t, c.commitCount())
}

func TestProcessor_AppendError_OtherEventsInsertedInNewBatch(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2), eventRecord(t, 0, 3)}
	poison := recs[1].event.ID
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{appendErr: func(id uuid.UUID) error {
		if id == poison {
			return errors.New("bad field type")
		}
		return nil
	}}
	startProcessor(t, c, ch, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	assert.ElementsMatch(t, ids(recs[0], recs[2]), ch.insertedIDs())
}

func TestProcessor_AppendError_DoesNotConsumeClickHouseRetry(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2), eventRecord(t, 0, 3)}
	poison := recs[0].event.ID
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{
		appendErr: func(id uuid.UUID) error {
			if id == poison {
				return errors.New("bad field type")
			}
			return nil
		},
		// The 4th Send only happens if the Append error did not use up an attempt.
		sendErr: func(n int) error {
			if n <= 3 {
				return errSink
			}
			return nil
		},
	}
	startProcessor(t, c, ch, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.commitCount() == 1 }, "batch must be committed")
	assert.ElementsMatch(t, ids(recs[1], recs[2]), ch.insertedIDs())
}

// --- rebalance ---

func TestProcessor_AllowRebalanceCalledOnlyAfterCommit(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	startProcessor(t, c, &fakeClickHouse{}, newFakeDLQ(), fastRetry())

	eventually(t, func() bool { return c.count("poll") >= 2 }, "processor must poll again after the batch")
	calls := c.callLog()
	require.GreaterOrEqual(t, len(calls), 4)
	assert.Equal(t, []string{"poll", "commit", "allow", "poll"}, calls[:4])
}

func TestProcessorHooks_Revoke_DecreasesAssignedCount(t *testing.T) {
	p := ingestion.NewLogProcessorForTest(&fakeConsumer{}, &fakeClickHouse{}, newFakeDLQ(), zerolog.Nop(), fastRetry())
	p.AssignForTest(map[string][]int32{procTopic: {0, 1, 2}})

	p.RevokeForTest(map[string][]int32{procTopic: {1}})

	assert.Equal(t, 2, p.State().AssignedCount())
}

func TestProcessor_CallbackBlockedDuringRetry_CallsAllowRebalance(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	ch := &fakeClickHouse{sendErr: alwaysFail}
	cfg := fastRetry()
	cfg.BackoffInitial, cfg.BackoffMax = time.Hour, time.Hour
	h := startProcessor(t, c, ch, dlq, cfg)

	eventually(t, func() bool { return ch.prepares() >= 1 }, "first attempt must run")
	h.p.CallbackBlockedForTest()

	eventually(t, func() bool { return c.count("allow") == 1 }, "processor must allow the rebalance while retrying")
}

func TestProcessor_YieldDuringRetry_DoesNotCommitFailedBatch(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	ch := &fakeClickHouse{sendErr: alwaysFail}
	h := startProcessor(t, c, ch, dlq, fastRetry())

	eventually(t, func() bool { return ch.prepares() >= 1 }, "first attempt must run")
	h.p.CallbackBlockedForTest()
	eventually(t, func() bool { return c.count("allow") == 1 }, "processor must yield")
	eventually(t, func() bool { return dlq.attemptsFor(recs[0].dlqKey()) >= 3 }, "processor must keep retrying after the yield")
	h.stop(t)
	assert.Zero(t, c.commitCount())
}

func TestProcessor_RevokeDuringRetry_DropsRevokedRecordsFromCommit(t *testing.T) {
	kept := []testRecord{eventRecord(t, 0, 1), eventRecord(t, 0, 2)}
	revoked := []testRecord{eventRecord(t, 1, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(append(kept, revoked...)...)}}
	var failing atomic.Bool
	failing.Store(true)
	ch := &fakeClickHouse{sendErr: func(int) error {
		if failing.Load() {
			return errSink
		}
		return nil
	}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	h := startProcessor(t, c, ch, dlq, fastRetry())

	eventually(t, func() bool { return ch.prepares() >= 1 }, "first attempt must run")
	h.p.CallbackBlockedForTest()
	h.p.RevokeForTest(map[string][]int32{procTopic: {1}})
	failing.Store(false)
	dlq.mu.Lock()
	dlq.errFn = nil
	dlq.mu.Unlock()

	eventually(t, func() bool { return c.commitCount() == 1 }, "the kept records must be committed")
	assert.ElementsMatch(t, kgoRecords(kept...), c.committed())
}

// --- shutdown ---

func TestProcessor_CancelAfterSuccess_CommitsLastBatch(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{}
	h := newHarness(c, ch, newFakeDLQ(), fastRetry())
	ch.onSend = h.cancel // shutdown arrives while the batch is being inserted
	h.start()
	h.stop(t)

	assert.Equal(t, 1, c.commitCount())
}

func TestProcessor_CancelWithFailingSinks_DoesNotCommitLastBatch(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	ch := &fakeClickHouse{sendErr: alwaysFail}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	h := newHarness(c, ch, dlq, fastRetry())
	ch.onSend = h.cancel
	h.start()
	h.stop(t)

	assert.Zero(t, c.commitCount())
}

func TestProcessor_CancelWithFailingSinks_ReturnsWithinShutdownTimeout(t *testing.T) {
	recs := []testRecord{eventRecord(t, 0, 1)}
	c := &fakeConsumer{queue: []kgo.Fetches{fetchesOf(recs...)}}
	// ClickHouse hangs until its context ends.
	ch := &fakeClickHouse{prepareFn: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	dlq := newFakeDLQ()
	dlq.errFn = dlqAlwaysFails
	cfg := fastRetry()
	cfg.AttemptTimeout = time.Hour
	cfg.ShutdownFlushTimeout = 100 * time.Millisecond
	h := newHarness(c, ch, dlq, cfg).start()

	eventually(t, func() bool { return ch.prepares() >= 1 }, "first attempt must run")
	start := time.Now()
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(2 * time.Second):
		t.Fatal("Start did not return after ctx was cancelled")
	}
	assert.Less(t, time.Since(start), time.Second)
}

// --- helpers ---

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return len(s)
}

func countIn(s []string, v string) int {
	n := 0
	for _, x := range s {
		if x == v {
			n++
		}
	}
	return n
}

func TestNewLogProcessor_RequiresLiveBroker(t *testing.T) {
	t.Skip("integration test — requires live Redpanda broker")
}
