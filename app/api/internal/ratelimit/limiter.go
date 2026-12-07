package ratelimit

import "github.com/google/uuid"

// RateLimiter applies a per-key token bucket rate limit backed by a LimiterStore.
type RateLimiter struct {
	store   LimiterStore
	enabled bool
}

func NewRateLimiter(store LimiterStore, enabled bool) *RateLimiter {
	return &RateLimiter{store: store, enabled: enabled}
}

func (rl *RateLimiter) Check(key uuid.UUID, n int) Result {
	if !rl.enabled || rl.store == nil {
		return Result{Allowed: true}
	}
	return rl.store.CheckAndConsume(key, n)
}

func (rl *RateLimiter) Enabled() bool { return rl.enabled }

type SDKRequestLimiter struct{ *RateLimiter }

type SDKEventLimiter struct{ *RateLimiter }

func NewSDKRequestLimiter(store LimiterStore, enabled bool) *SDKRequestLimiter {
	return &SDKRequestLimiter{RateLimiter: NewRateLimiter(store, enabled)}
}

func NewSDKEventLimiter(store LimiterStore, enabled bool) *SDKEventLimiter {
	return &SDKEventLimiter{RateLimiter: NewRateLimiter(store, enabled)}
}

func NoopSDKEventLimiter() *SDKEventLimiter {
	return &SDKEventLimiter{RateLimiter: &RateLimiter{}}
}

type AuthLoginLimiter struct{ *RateLimiter }

type AuthRegisterLimiter struct{ *RateLimiter }

func NewAuthLoginLimiter(store LimiterStore, enabled bool) *AuthLoginLimiter {
	return &AuthLoginLimiter{RateLimiter: NewRateLimiter(store, enabled)}
}

func NewAuthRegisterLimiter(store LimiterStore, enabled bool) *AuthRegisterLimiter {
	return &AuthRegisterLimiter{RateLimiter: NewRateLimiter(store, enabled)}
}
