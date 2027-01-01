package ingestion_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/logstorm/api/internal/modules/ingestion"
)

// recordingAfter returns a timer func that fires immediately and records the
// duration it was asked to wait.
func recordingAfter(waits *[]time.Duration) func(time.Duration) <-chan time.Time {
	return func(d time.Duration) <-chan time.Time {
		*waits = append(*waits, d)
		ch := make(chan time.Time, 1)
		ch <- time.Now()
		return ch
	}
}

func TestBackoff_Next_DoublesFromInitialAndCapsAtMax(t *testing.T) {
	tests := []struct {
		name    string
		initial time.Duration
		max     time.Duration
		waits   int
		want    []time.Duration
	}{
		{
			name:    "production defaults",
			initial: 200 * time.Millisecond,
			max:     30 * time.Second,
			waits:   10,
			want: []time.Duration{
				200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond,
				1600 * time.Millisecond, 3200 * time.Millisecond, 6400 * time.Millisecond,
				12800 * time.Millisecond, 25600 * time.Millisecond, 30 * time.Second, 30 * time.Second,
			},
		},
		{
			name:    "initial already at max",
			initial: time.Second,
			max:     time.Second,
			waits:   3,
			want:    []time.Duration{time.Second, time.Second, time.Second},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []time.Duration
			b := ingestion.NewBackoffForTest(tt.initial, tt.max, recordingAfter(&got))
			for range tt.waits {
				_, err := b.Wait(context.Background(), nil)
				require.NoError(t, err)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestBackoff_Wait_ReturnsImmediatelyOnCancel(t *testing.T) {
	b := ingestion.NewBackoffForTest(time.Hour, time.Hour, time.After)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	done := make(chan error, 1)
	go func() {
		_, err := b.Wait(ctx, nil)
		done <- err
	}()

	select {
	case err := <-done:
		assert.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("Wait did not return after ctx was cancelled")
	}
}

func TestBackoff_Wait_YieldKeepsRemainingWait(t *testing.T) {
	var asked []time.Duration
	timer := make(chan time.Time, 1)
	after := func(d time.Duration) <-chan time.Time {
		asked = append(asked, d)
		return timer
	}
	b := ingestion.NewBackoffForTest(time.Second, time.Minute, after)

	yield := make(chan struct{}, 1)
	yield <- struct{}{}
	yielded, err := b.Wait(context.Background(), yield)
	require.NoError(t, err)
	require.True(t, yielded)

	timer <- time.Now()
	yielded, err = b.Wait(context.Background(), yield)
	require.NoError(t, err)
	require.False(t, yielded)

	assert.Equal(t, []time.Duration{time.Second}, asked, "a yield must not restart or grow the current wait")
}
