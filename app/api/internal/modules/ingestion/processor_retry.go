package ingestion

import (
	"context"
	"time"
)

// retryConfig groups the processor's retry parameters so tests can shrink them.
type retryConfig struct {
	clickHouseRetries    int           // retries after the first ClickHouse attempt (4 attempts in total)
	backoffInitial       time.Duration // first wait between two attempts
	backoffMax           time.Duration // upper bound of a single wait
	attemptTimeout       time.Duration // timeout of one ClickHouse insert or one DLQ pass
	shutdownFlushTimeout time.Duration // budget of the final attempt on shutdown
}

var defaultRetryConfig = retryConfig{
	clickHouseRetries:    3,
	backoffInitial:       200 * time.Millisecond,
	backoffMax:           30 * time.Second,
	attemptTimeout:       10 * time.Second,
	shutdownFlushTimeout: 10 * time.Second,
}

// backoff waits between two attempts on the same batch: it starts at
// backoffInitial and doubles after every completed wait, capped at backoffMax.
type backoff struct {
	next, max time.Duration
	after     func(time.Duration) <-chan time.Time
	// pending is the timer of a wait interrupted by a yield; the next wait
	// resumes it instead of starting a new interval.
	pending <-chan time.Time
}

func newBackoff(initial, max time.Duration) *backoff {
	return &backoff{next: initial, max: max, after: time.After}
}

// wait blocks for the current backoff, then grows it. It returns early with
// err set when ctx is done, or with yielded set when yield fires.
func (b *backoff) wait(ctx context.Context, yield <-chan struct{}) (yielded bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if b.pending == nil {
		b.pending = b.after(b.next)
	}

	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case <-yield:
		return true, nil
	case <-b.pending:
		b.pending = nil
		b.next = min(b.next*2, b.max)
		return false, nil
	}
}
