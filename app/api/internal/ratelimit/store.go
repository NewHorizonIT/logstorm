package ratelimit

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

type LimiterStore interface {
	CheckAndConsume(key uuid.UUID, n int) Result
}

type entry struct {
	limiter    *rate.Limiter
	lastAccess time.Time
}

type InMemoryStore struct {
	mu      sync.Mutex
	entries map[uuid.UUID]*entry
	limit   rate.Limit
	burst   int
	ttl     time.Duration
	cancel  context.CancelFunc
}

func NewInMemoryStore(limit rate.Limit, burst int, ttl time.Duration) *InMemoryStore {
	return &InMemoryStore{
		entries: make(map[uuid.UUID]*entry),
		limit:   limit,
		burst:   burst,
		ttl:     ttl,
	}
}

func (s *InMemoryStore) Start(ctx context.Context) {
	ctx, s.cancel = context.WithCancel(ctx)
	go s.cleanupLoop(ctx)
}

// Stop cancels the background eviction goroutine.
func (s *InMemoryStore) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *InMemoryStore) CheckAndConsume(key uuid.UUID, n int) Result {
	l := s.getOrCreate(key)

	r := l.ReserveN(time.Now(), n)
	if !r.OK() {
		// n > burst — this request can never be satisfied by this bucket
		return Result{Allowed: false, Limit: s.burst, PermanentlyDenied: true}
	}

	if delay := r.Delay(); delay > 0 {
		r.Cancel() // give back the future-reservation so the bucket recovers normally
		return Result{Allowed: false, Limit: s.burst, RetryAfter: delay}
	}

	return Result{Allowed: true, Remaining: int(l.Tokens()), Limit: s.burst}
}

func (s *InMemoryStore) getOrCreate(key uuid.UUID) *rate.Limiter {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[key]; ok {
		e.lastAccess = now
		return e.limiter
	}
	l := rate.NewLimiter(s.limit, s.burst)
	s.entries[key] = &entry{limiter: l, lastAccess: now}
	return l
}

func (s *InMemoryStore) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(s.ttl / 2)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.evict()
		}
	}
}

func (s *InMemoryStore) evict() {
	cutoff := time.Now().Add(-s.ttl)
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, e := range s.entries {
		if e.lastAccess.Before(cutoff) {
			delete(s.entries, key)
		}
	}
}
