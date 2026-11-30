package ratelimit

import "time"

type Result struct {
	Allowed bool
	Remaining int
	Limit     int
	RetryAfter time.Duration
	PermanentlyDenied bool
}

func (r Result) RetryAfterSeconds() int {
	return int(r.RetryAfter.Seconds()) + 1
}
