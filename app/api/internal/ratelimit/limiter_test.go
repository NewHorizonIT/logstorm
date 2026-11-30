package ratelimit_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/logstorm/api/internal/ratelimit"
)

func TestInMemoryStore_AllowsWhenTokensAvailable(t *testing.T) {
	store := ratelimit.NewInMemoryStore(rate.Limit(100), 10, time.Minute)
	key := uuid.New()

	res := store.CheckAndConsume(key, 1)

	assert.True(t, res.Allowed)
	assert.Equal(t, 10, res.Limit)
	assert.Zero(t, res.RetryAfter)
	assert.False(t, res.PermanentlyDenied)
}

func TestInMemoryStore_DeniesWhenTokensExhausted(t *testing.T) {
	store := ratelimit.NewInMemoryStore(rate.Limit(1), 3, time.Minute)
	key := uuid.New()

	// drain the bucket
	for i := 0; i < 3; i++ {
		res := store.CheckAndConsume(key, 1)
		require.True(t, res.Allowed, "token %d should be allowed", i+1)
	}

	res := store.CheckAndConsume(key, 1)

	assert.False(t, res.Allowed)
	assert.False(t, res.PermanentlyDenied)
	assert.Positive(t, res.RetryAfter)
}

func TestInMemoryStore_PermanentlyDeniedWhenNExceedsBurst(t *testing.T) {
	store := ratelimit.NewInMemoryStore(rate.Limit(1000), 5, time.Minute)
	key := uuid.New()

	res := store.CheckAndConsume(key, 100)

	assert.False(t, res.Allowed)
	assert.True(t, res.PermanentlyDenied)
	assert.Equal(t, 5, res.Limit)
	assert.Zero(t, res.RetryAfter) // no Retry-After — request will never succeed
}

func TestInMemoryStore_IsolatesKeysFromEachOther(t *testing.T) {
	store := ratelimit.NewInMemoryStore(rate.Limit(1), 1, time.Minute)
	keyA := uuid.New()
	keyB := uuid.New()

	// drain keyA
	store.CheckAndConsume(keyA, 1)
	resA := store.CheckAndConsume(keyA, 1)

	// keyB still has its own full bucket
	resB := store.CheckAndConsume(keyB, 1)

	assert.False(t, resA.Allowed, "keyA should be exhausted")
	assert.True(t, resB.Allowed, "keyB should be independent")
}

func TestRateLimiter_PassthroughWhenDisabled(t *testing.T) {
	rl := ratelimit.NewRateLimiter(nil, false)
	key := uuid.New()

	res := rl.Check(key, 999)

	assert.True(t, res.Allowed)
	assert.False(t, rl.Enabled())
}

func TestRateLimiter_DelegatesToStore(t *testing.T) {
	store := ratelimit.NewInMemoryStore(rate.Limit(1), 1, time.Minute)
	rl := ratelimit.NewRateLimiter(store, true)
	key := uuid.New()

	first := rl.Check(key, 1)
	second := rl.Check(key, 1)

	assert.True(t, first.Allowed)
	assert.False(t, second.Allowed)
}

func TestNoopSDKEventLimiter_AlwaysAllows(t *testing.T) {
	limiter := ratelimit.NoopSDKEventLimiter()
	key := uuid.New()

	for i := 0; i < 1000; i++ {
		res := limiter.Check(key, 100)
		assert.True(t, res.Allowed)
	}
}

func TestResult_RetryAfterSeconds_AddsGrace(t *testing.T) {
	r := ratelimit.Result{RetryAfter: 2500 * time.Millisecond}
	assert.Equal(t, 3, r.RetryAfterSeconds()) // floor(2.5) + 1 = 3
}

func TestResult_RetryAfterSeconds_SubSecond(t *testing.T) {
	r := ratelimit.Result{RetryAfter: 500 * time.Millisecond}
	assert.Equal(t, 1, r.RetryAfterSeconds()) // floor(0.5) + 1 = 1
}
