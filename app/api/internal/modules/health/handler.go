package health

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
)

const serviceName = "LogStorm API"

// Status values used in responses.
const (
	StatusOK          = "ok"
	StatusDegraded    = "degraded"
	StatusUnavailable = "unavailable"

	CheckOK      = "ok"
	CheckError   = "error"
	CheckTimeout = "timeout"
)

// Checker is one dependency verified by the readiness endpoint.
type Checker interface {
	Name() string
	// Critical reports whether a failure makes the whole API unavailable (503).
	// A non-critical failure only degrades the status (200 "degraded").
	Critical() bool
	// Check must honour ctx; the handler stops waiting at the deadline anyway.
	Check(ctx context.Context) error
}

// CheckResult is the public, sanitized result of a single checker.
type CheckResult struct {
	Status    string `json:"status"`
	Critical  bool   `json:"critical"`
	LatencyMS int64  `json:"latency_ms"`
}

// ReadyResponse is the body of GET /health/ready.
type ReadyResponse struct {
	Status  string                 `json:"status"`
	Service string                 `json:"service"`
	Version string                 `json:"version"`
	Checks  map[string]CheckResult `json:"checks"`
}

// LiveResponse is the body of GET /health and GET /health/live.
type LiveResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
	Version string `json:"version"`
}

// Handler serves liveness and readiness endpoints.
type Handler struct {
	version  string
	timeout  time.Duration
	checkers []Checker
	log      zerolog.Logger
}

// NewHandler builds a Handler. timeout bounds every readiness check.
func NewHandler(version string, timeout time.Duration, log zerolog.Logger, checkers ...Checker) *Handler {
	return &Handler{version: version, timeout: timeout, checkers: checkers, log: log}
}

// Live never touches dependencies: 200 as long as the process serves HTTP.
func (h *Handler) Live(c *gin.Context) {
	c.JSON(http.StatusOK, LiveResponse{Status: StatusOK, Service: serviceName, Version: h.version})
}

type outcome struct {
	idx     int
	err     error
	latency time.Duration
}

// Ready runs all checkers concurrently with a hard timeout.
func (h *Handler) Ready(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), h.timeout)
	defer cancel()

	// Buffered so checkers that finish after the deadline never block.
	results := make(chan outcome, len(h.checkers))
	start := time.Now()
	for i, chk := range h.checkers {
		go func(i int, chk Checker) {
			t := time.Now()
			err := chk.Check(ctx)
			results <- outcome{idx: i, err: err, latency: time.Since(t)}
		}(i, chk)
	}

	done := make([]*outcome, len(h.checkers))
	for received := 0; received < len(h.checkers); {
		select {
		case o := <-results:
			done[o.idx] = &o
			received++
		case <-ctx.Done():
			received = len(h.checkers) // stop waiting; unfinished = timeout
		}
	}

	resp := ReadyResponse{
		Status:  StatusOK,
		Service: serviceName,
		Version: h.version,
		Checks:  make(map[string]CheckResult, len(h.checkers)),
	}
	failed := zerolog.Dict()
	anyFailed := false

	for i, chk := range h.checkers {
		res := CheckResult{Critical: chk.Critical()}
		o := done[i]
		switch {
		case o == nil:
			res.Status = CheckTimeout
			res.LatencyMS = time.Since(start).Milliseconds()
			failed.Str(chk.Name(), "timeout")
		case o.err != nil:
			res.LatencyMS = o.latency.Milliseconds()
			res.Status = CheckError
			if errors.Is(o.err, context.DeadlineExceeded) {
				res.Status = CheckTimeout
			}
			failed.Str(chk.Name(), o.err.Error())
		default:
			res.LatencyMS = o.latency.Milliseconds()
			res.Status = CheckOK
		}
		resp.Checks[chk.Name()] = res

		if res.Status != CheckOK {
			anyFailed = true
			if res.Critical {
				resp.Status = StatusUnavailable
			} else if resp.Status == StatusOK {
				resp.Status = StatusDegraded
			}
		}
	}

	code := http.StatusOK
	if resp.Status == StatusUnavailable {
		code = http.StatusServiceUnavailable
	}
	if anyFailed {
		// Error details go to the server log only, never into the response.
		h.log.Warn().Str("status", resp.Status).Dict("failed_checks", failed).Msg("readiness check failed")
	}
	c.JSON(code, resp)
}
