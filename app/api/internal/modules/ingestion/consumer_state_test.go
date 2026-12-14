package ingestion_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/logstorm/api/internal/modules/ingestion"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

var thresholds = ingestion.ConsumerThresholds{FetchErrorThreshold: 3, StallThreshold: 30 * time.Second}

func newState() (*ingestion.ConsumerState, *fakeClock) {
	clk := &fakeClock{t: time.Unix(1_700_000_000, 0)}
	return ingestion.NewConsumerStateWithClock(clk.Now), clk
}

func healthyState() (*ingestion.ConsumerState, *fakeClock) {
	s, clk := newState()
	s.Assign(map[string][]int32{"logs": {0, 1, 2}})
	s.RecordPoll(false)
	return s, clk
}

func TestCheck_NoPartitionsInitially(t *testing.T) {
	s, _ := newState()
	assert.ErrorIs(t, s.Check(thresholds), ingestion.ErrNoPartitions)
}

func TestCheck_HealthyAfterAssignAndPoll(t *testing.T) {
	s, _ := healthyState()
	assert.NoError(t, s.Check(thresholds))
	assert.Equal(t, 3, s.AssignedCount())
}

func TestCheck_RevokeAllPartitions_Unhealthy(t *testing.T) {
	s, _ := healthyState()

	s.Revoke(map[string][]int32{"logs": {0, 1}})
	assert.NoError(t, s.Check(thresholds), "one partition left is still healthy")

	s.Revoke(map[string][]int32{"logs": {2}})
	assert.ErrorIs(t, s.Check(thresholds), ingestion.ErrNoPartitions)
}

func TestCheck_CooperativeRebalance_KeepsCountCorrect(t *testing.T) {
	s, _ := healthyState()
	// Incremental: lose 2, gain 4 → {0,1,4}
	s.Revoke(map[string][]int32{"logs": {2}})
	s.Assign(map[string][]int32{"logs": {4, 0}}) // 0 duplicated: must not double count
	assert.Equal(t, 3, s.AssignedCount())
}

func TestCheck_ConsecutiveFetchErrors(t *testing.T) {
	s, _ := healthyState()

	s.RecordPoll(true)
	s.RecordPoll(true)
	assert.NoError(t, s.Check(thresholds), "below threshold")

	s.RecordPoll(true)
	assert.ErrorIs(t, s.Check(thresholds), ingestion.ErrFetchErrors)

	s.RecordPoll(false)
	assert.NoError(t, s.Check(thresholds), "a successful poll resets the counter")
}

func TestCheck_StalledLoop(t *testing.T) {
	s, clk := healthyState()

	clk.Advance(29 * time.Second)
	assert.NoError(t, s.Check(thresholds))

	clk.Advance(1 * time.Second)
	assert.ErrorIs(t, s.Check(thresholds), ingestion.ErrStalled)

	s.RecordPoll(false)
	assert.NoError(t, s.Check(thresholds), "a new iteration clears the stall")
}

func TestCheck_StallMeasuredFromCreationBeforeFirstPoll(t *testing.T) {
	s, clk := newState()
	s.Assign(map[string][]int32{"logs": {0}})

	assert.NoError(t, s.Check(thresholds), "freshly started consumer is not stalled")
	clk.Advance(31 * time.Second)
	assert.ErrorIs(t, s.Check(thresholds), ingestion.ErrStalled)
}

func TestRecordFetches_IgnoresContextTimeouts(t *testing.T) {
	s, _ := healthyState()

	for i := 0; i < 5; i++ {
		errs := s.RecordFetches(kgo.NewErrFetch(context.DeadlineExceeded))
		assert.Empty(t, errs)
	}
	assert.NoError(t, s.Check(thresholds), "idle polls hitting their timeout are not failures")
}

func TestRecordFetches_CountsRealErrors(t *testing.T) {
	s, _ := healthyState()
	boom := errors.New("broker unreachable")

	for i := 0; i < 3; i++ {
		errs := s.RecordFetches(kgo.NewErrFetch(boom))
		require.Len(t, errs, 1)
	}
	assert.ErrorIs(t, s.Check(thresholds), ingestion.ErrFetchErrors)
}

func TestWaitAssigned_ReturnsOnFirstAssignment(t *testing.T) {
	s, _ := newState()
	done := make(chan error, 1)
	go func() { done <- s.WaitAssigned(context.Background()) }()

	select {
	case <-done:
		t.Fatal("returned before any assignment")
	case <-time.After(20 * time.Millisecond):
	}

	s.Assign(map[string][]int32{"logs": {0}})
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("did not return after assignment")
	}

	// Later revokes do not re-block startup waiters.
	s.Revoke(map[string][]int32{"logs": {0}})
	assert.NoError(t, s.WaitAssigned(context.Background()))
}

func TestWaitAssigned_ContextTimeout(t *testing.T) {
	s, _ := newState()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	assert.ErrorIs(t, s.WaitAssigned(ctx), context.DeadlineExceeded)
}

func TestAssign_EmptyMapDoesNotUnblockWaiters(t *testing.T) {
	s, _ := newState()
	s.Assign(map[string][]int32{})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	assert.Error(t, s.WaitAssigned(ctx))
}

func TestHooks_ReturnsThreeGroupOptions(t *testing.T) {
	s, _ := newState()
	assert.Len(t, s.Hooks(), 3)
}
