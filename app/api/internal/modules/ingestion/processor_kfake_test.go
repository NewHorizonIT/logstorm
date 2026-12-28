package ingestion_test

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/logstorm/api/internal/modules/ingestion"
)

const (
	kfakeTopic = "proc.logs"
	kfakeGroup = "proc.group"
)

// switchableSinks fail ClickHouse and the DLQ until healed.
type switchableSinks struct {
	failing atomic.Bool
	ch      *fakeClickHouse
	dlq     *fakeDLQ
}

func newSwitchableSinks() *switchableSinks {
	s := &switchableSinks{dlq: newFakeDLQ()}
	s.failing.Store(true)
	s.ch = &fakeClickHouse{sendErr: func(int) error {
		if s.failing.Load() {
			return errSink
		}
		return nil
	}}
	s.dlq.errFn = func(string, int) error {
		if s.failing.Load() {
			return errSink
		}
		return nil
	}
	return s
}

func (s *switchableSinks) heal() { s.failing.Store(false) }

// processedIDs returns the ids that reached ClickHouse or the DLQ.
func (s *switchableSinks) processedIDs() []uuid.UUID {
	out := s.ch.insertedIDs()
	for key := range s.dlq.publishedCounts() {
		if id, err := uuid.Parse(key); err == nil {
			out = append(out, id)
		}
	}
	return out
}

type kfakeEnv struct {
	t     *testing.T
	addrs []string
	adm   *kadm.Client
	prod  *kgo.Client
}

func newKfakeEnv(t *testing.T, partitions int32) *kfakeEnv {
	t.Helper()
	cluster, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(partitions, kfakeTopic))
	require.NoError(t, err)
	t.Cleanup(cluster.Close)

	addrs := cluster.ListenAddrs()
	prod, err := kgo.NewClient(kgo.SeedBrokers(addrs...), kgo.DefaultProduceTopic(kfakeTopic),
		kgo.RecordPartitioner(kgo.ManualPartitioner()))
	require.NoError(t, err)
	t.Cleanup(prod.Close)

	adminClient, err := kgo.NewClient(kgo.SeedBrokers(addrs...))
	require.NoError(t, err)
	t.Cleanup(adminClient.Close)

	return &kfakeEnv{t: t, addrs: addrs, adm: kadm.NewClient(adminClient), prod: prod}
}

// produce writes n log events to partition and returns their ids.
func (e *kfakeEnv) produce(partition int32, n int) []uuid.UUID {
	e.t.Helper()
	var out []uuid.UUID
	for range n {
		ev := sampleEvent()
		data, err := json.Marshal(ev)
		require.NoError(e.t, err)
		r := &kgo.Record{Partition: partition, Key: []byte(ev.ID.String()), Value: data}
		require.NoError(e.t, e.prod.ProduceSync(context.Background(), r).FirstErr())
		out = append(out, ev.ID)
	}
	return out
}

// committed returns the group's committed offset for partition, or -1.
func (e *kfakeEnv) committed(partition int32) int64 {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := e.adm.FetchOffsets(ctx, kfakeGroup)
	require.NoError(e.t, err)
	o, ok := resp.Lookup(kfakeTopic, partition)
	if !ok || o.Err != nil {
		return -1
	}
	return o.At
}

func (e *kfakeEnv) startProcessor(s *switchableSinks) *ingestion.LogProcessor {
	e.t.Helper()
	p, err := ingestion.NewLogProcessor(e.addrs, kfakeTopic, kfakeGroup, s.ch, s.dlq, zerolog.Nop())
	require.NoError(e.t, err)
	p.SetRetryConfigForTest(ingestion.RetryConfigForTest{
		ClickHouseRetries:    3,
		BackoffInitial:       10 * time.Millisecond,
		BackoffMax:           50 * time.Millisecond,
		AttemptTimeout:       time.Second,
		ShutdownFlushTimeout: 200 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.Start(ctx)
	}()
	e.t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			e.t.Error("processor did not stop")
		}
	})
	return p
}

// otherMember joins the group as a plain consumer that never commits, and
// reports the partitions it is assigned.
type otherMember struct {
	mu       sync.Mutex
	assigned []int32
}

func (o *otherMember) partitions() []int32 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]int32(nil), o.assigned...)
}

func (e *kfakeEnv) joinOtherMember() *otherMember {
	e.t.Helper()
	o := &otherMember{}
	cl, err := kgo.NewClient(
		kgo.SeedBrokers(e.addrs...),
		kgo.ConsumerGroup(kfakeGroup),
		kgo.ConsumeTopics(kfakeTopic),
		kgo.DisableAutoCommit(),
		kgo.OnPartitionsAssigned(func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
			o.mu.Lock()
			o.assigned = append(o.assigned, m[kfakeTopic]...)
			o.mu.Unlock()
		}),
	)
	require.NoError(e.t, err)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			cl.PollRecords(ctx, 100)
		}
	}()
	e.t.Cleanup(func() {
		cancel()
		<-done
		cl.Close()
	})
	return o
}

func TestProcessorKfake_UnprocessedBatch_NoCommitAfterAutocommitInterval(t *testing.T) {
	env := newKfakeEnv(t, 1)
	env.produce(0, 3)
	sinks := newSwitchableSinks()
	env.startProcessor(sinks)

	eventually(t, func() bool { return sinks.ch.prepares() >= 1 }, "processor must start working on the batch")
	time.Sleep(6 * time.Second) // longer than franz-go's default 5s autocommit interval

	assert.EqualValues(t, -1, env.committed(0), "no offset may be committed for an unprocessed batch")
}

// rebalanceDuringRetry starts the processor on two partitions while both
// sinks fail, lets a second member join, and waits for the rebalance. It
// returns the partition the processor kept and the one it lost.
func rebalanceDuringRetry(t *testing.T, env *kfakeEnv, sinks *switchableSinks, p *ingestion.LogProcessor) (kept, lost int32) {
	t.Helper()
	require.Eventually(t, func() bool { return p.State().AssignedCount() == 2 }, 10*time.Second, 10*time.Millisecond,
		"processor must own both partitions")
	eventually(t, func() bool { return sinks.ch.prepares() >= 1 }, "processor must be retrying")

	other := env.joinOtherMember()
	// Well under the 60s RebalanceTimeout: only reachable if the processor yields.
	require.Eventually(t, func() bool { return len(other.partitions()) == 1 && p.State().AssignedCount() == 1 },
		20*time.Second, 20*time.Millisecond, "rebalance must complete while the processor retries")

	lost = other.partitions()[0]
	return 1 - lost, lost
}

func TestProcessorKfake_MemberJoinsDuringRetry_RebalanceCompletes(t *testing.T) {
	env := newKfakeEnv(t, 2)
	env.produce(0, 2)
	env.produce(1, 2)
	sinks := newSwitchableSinks()
	p := env.startProcessor(sinks)

	rebalanceDuringRetry(t, env, sinks, p)

	assert.Equal(t, 1, p.State().AssignedCount())
}

func TestProcessorKfake_RetainedPartition_ProcessedBeforeOffsetAdvances(t *testing.T) {
	env := newKfakeEnv(t, 2)
	idsByPart := map[int32][]uuid.UUID{0: env.produce(0, 3), 1: env.produce(1, 3)}
	sinks := newSwitchableSinks()
	p := env.startProcessor(sinks)

	kept, lost := rebalanceDuringRetry(t, env, sinks, p)
	sinks.heal()

	require.Eventually(t, func() bool { return env.committed(kept) == 3 }, 10*time.Second, 20*time.Millisecond,
		"the kept partition must be committed once the sinks recover")
	assert.Subset(t, sinks.processedIDs(), idsByPart[kept], "records of the kept partition must be in ClickHouse or the DLQ before its offset advances")
	assert.EqualValues(t, -1, env.committed(lost), "the processor must not commit a partition it lost")
}

func TestProcessorKfake_RevokedPartition_NoRecordsAfterRevoke(t *testing.T) {
	env := newKfakeEnv(t, 2)
	env.produce(0, 2)
	env.produce(1, 2)
	sinks := newSwitchableSinks()
	p := env.startProcessor(sinks)

	kept, lost := rebalanceDuringRetry(t, env, sinks, p)
	sinks.heal()
	require.Eventually(t, func() bool { return env.committed(kept) == 2 }, 10*time.Second, 20*time.Millisecond,
		"the kept partition must be committed")

	later := env.produce(lost, 3)
	marker := env.produce(kept, 1)
	require.Eventually(t, func() bool { return containsAll(sinks.processedIDs(), marker) },
		10*time.Second, 20*time.Millisecond, "the processor must keep consuming its own partition")

	assert.False(t, containsAny(sinks.processedIDs(), later), "records of a revoked partition must not reach the processor")
}

func containsAny(have, want []uuid.UUID) bool {
	set := make(map[uuid.UUID]struct{}, len(have))
	for _, id := range have {
		set[id] = struct{}{}
	}
	for _, id := range want {
		if _, ok := set[id]; ok {
			return true
		}
	}
	return false
}

func containsAll(have, want []uuid.UUID) bool {
	set := make(map[uuid.UUID]struct{}, len(have))
	for _, id := range have {
		set[id] = struct{}{}
	}
	for _, id := range want {
		if _, ok := set[id]; !ok {
			return false
		}
	}
	return true
}
