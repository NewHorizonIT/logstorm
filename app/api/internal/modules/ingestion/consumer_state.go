package ingestion

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// ConsumerThresholds configures when a consumer is considered unhealthy.
type ConsumerThresholds struct {
	// FetchErrorThreshold: unhealthy once this many consecutive polls returned fetch errors.
	FetchErrorThreshold int
	// StallThreshold: unhealthy if the poll loop has not iterated for this long.
	StallThreshold time.Duration
}

// ConsumerState is updated by the consumer (group hooks + poll loop) and read
// by readiness checks. All methods are goroutine-safe.
type ConsumerState struct {
	mu       sync.Mutex
	assigned map[string]map[int32]struct{}
	// assignedCh is closed the first time at least one partition is assigned.
	assignedCh   chan struct{}
	assignedOnce sync.Once

	consecErrs atomic.Int64
	lastLoop   atomic.Int64 // unix nanos of the last poll iteration (or creation)
	now        func() time.Time
}

// NewConsumerState creates a state using time.Now as clock.
func NewConsumerState() *ConsumerState {
	return NewConsumerStateWithClock(time.Now)
}

// NewConsumerStateWithClock creates a state with an injectable clock (for tests).
func NewConsumerStateWithClock(now func() time.Time) *ConsumerState {
	s := &ConsumerState{
		assigned:   make(map[string]map[int32]struct{}),
		assignedCh: make(chan struct{}),
		now:        now,
	}
	// Stall is measured from creation until the first poll iteration, so a
	// consumer that is still starting up is not reported as stalled.
	s.lastLoop.Store(now().UnixNano())
	return s
}

// Hooks returns the kgo group options that keep the partition assignment in sync.
// Works with both eager and cooperative balancers: assigned/revoked are applied
// as set additions/removals.
func (s *ConsumerState) Hooks() []kgo.Opt {
	return []kgo.Opt{
		kgo.OnPartitionsAssigned(func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
			s.Assign(m)
		}),
		kgo.OnPartitionsRevoked(func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
			s.Revoke(m)
		}),
		kgo.OnPartitionsLost(func(_ context.Context, _ *kgo.Client, m map[string][]int32) {
			s.Revoke(m)
		}),
	}
}

// Assign adds partitions to the current assignment.
func (s *ConsumerState) Assign(m map[string][]int32) {
	s.mu.Lock()
	for topic, parts := range m {
		set, ok := s.assigned[topic]
		if !ok {
			set = make(map[int32]struct{})
			s.assigned[topic] = set
		}
		for _, p := range parts {
			set[p] = struct{}{}
		}
	}
	n := s.countLocked()
	s.mu.Unlock()

	if n > 0 {
		s.assignedOnce.Do(func() { close(s.assignedCh) })
	}
}

// Revoke removes partitions from the current assignment.
func (s *ConsumerState) Revoke(m map[string][]int32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for topic, parts := range m {
		set := s.assigned[topic]
		for _, p := range parts {
			delete(set, p)
		}
		if len(set) == 0 {
			delete(s.assigned, topic)
		}
	}
}

// AssignedCount returns the number of partitions currently assigned.
func (s *ConsumerState) AssignedCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.countLocked()
}

func (s *ConsumerState) countLocked() int {
	n := 0
	for _, set := range s.assigned {
		n += len(set)
	}
	return n
}

// RecordPoll must be called once per poll-loop iteration. fetchErr reports
// whether the poll returned real fetch errors (context timeouts excluded).
func (s *ConsumerState) RecordPoll(fetchErr bool) {
	s.lastLoop.Store(s.now().UnixNano())
	if fetchErr {
		s.consecErrs.Add(1)
	} else {
		s.consecErrs.Store(0)
	}
}

// RecordFetches inspects a poll result and calls RecordPoll. Context
// deadline/cancel errors (an idle poll with timeout) do not count as failures.
// It returns the real fetch errors so callers can log them.
func (s *ConsumerState) RecordFetches(fetches kgo.Fetches) []error {
	var errs []error
	fetches.EachError(func(_ string, _ int32, err error) {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return
		}
		errs = append(errs, err)
	})
	s.RecordPoll(len(errs) > 0)
	return errs
}

// WaitAssigned blocks until at least one partition has ever been assigned or
// ctx is done.
func (s *ConsumerState) WaitAssigned(ctx context.Context) error {
	select {
	case <-s.assignedCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Errors returned by Check.
var (
	ErrNoPartitions = errors.New("no partitions assigned")
	ErrFetchErrors  = errors.New("consecutive fetch errors")
	ErrStalled      = errors.New("poll loop stalled")
)

// Check evaluates the state against the thresholds.
func (s *ConsumerState) Check(t ConsumerThresholds) error {
	if n := s.AssignedCount(); n == 0 {
		return ErrNoPartitions
	}
	if n := s.consecErrs.Load(); t.FetchErrorThreshold > 0 && n >= int64(t.FetchErrorThreshold) {
		return fmt.Errorf("%w: %d", ErrFetchErrors, n)
	}
	if age := s.now().Sub(time.Unix(0, s.lastLoop.Load())); t.StallThreshold > 0 && age >= t.StallThreshold {
		return fmt.Errorf("%w: last iteration %s ago", ErrStalled, age.Truncate(time.Millisecond))
	}
	return nil
}
