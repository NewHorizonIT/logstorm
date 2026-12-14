package health_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/logstorm/api/internal/modules/health"
)

const testTimeout = 200 * time.Millisecond

type mockChecker struct {
	name     string
	critical bool
	fn       func(ctx context.Context) error
	calls    atomic.Int32
}

func (m *mockChecker) Name() string   { return m.name }
func (m *mockChecker) Critical() bool { return m.critical }
func (m *mockChecker) Check(ctx context.Context) error {
	m.calls.Add(1)
	if m.fn == nil {
		return nil
	}
	return m.fn(ctx)
}

func ok(name string, critical bool) *mockChecker {
	return &mockChecker{name: name, critical: critical}
}

func failing(name string, critical bool, err error) *mockChecker {
	return &mockChecker{name: name, critical: critical, fn: func(context.Context) error { return err }}
}

// hanging ignores ctx entirely and blocks for d.
func hanging(name string, critical bool, d time.Duration) *mockChecker {
	return &mockChecker{name: name, critical: critical, fn: func(context.Context) error {
		time.Sleep(d)
		return nil
	}}
}

func newRouter(checkers ...health.Checker) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := health.NewHandler("v-test", testTimeout, zerolog.Nop(), checkers...)
	health.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

func get(t *testing.T, r *gin.Engine, path string) (*httptest.ResponseRecorder, time.Duration) {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	start := time.Now()
	r.ServeHTTP(w, req)
	return w, time.Since(start)
}

func decodeReady(t *testing.T, w *httptest.ResponseRecorder) health.ReadyResponse {
	t.Helper()
	var resp health.ReadyResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	return resp
}

func TestLive_DoesNotCallCheckers(t *testing.T) {
	c := failing("postgres", true, errors.New("down"))
	r := newRouter(c)

	for _, path := range []string{"/api/v1/health", "/api/v1/health/live"} {
		w, _ := get(t, r, path)
		assert.Equal(t, http.StatusOK, w.Code, path)

		var resp health.LiveResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, health.LiveResponse{Status: "ok", Service: "LogStorm API", Version: "v-test"}, resp)
	}
	assert.Zero(t, c.calls.Load(), "liveness must not touch dependencies")
}

func TestReady_AllOK(t *testing.T) {
	r := newRouter(ok("postgres", true), ok("clickhouse", true), ok("livetail", false))

	w, _ := get(t, r, "/api/v1/health/ready")
	resp := decodeReady(t, w)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "ok", resp.Status)
	assert.Equal(t, "v-test", resp.Version)
	require.Len(t, resp.Checks, 3)
	for name, c := range resp.Checks {
		assert.Equal(t, "ok", c.Status, name)
	}
	assert.True(t, resp.Checks["postgres"].Critical)
	assert.False(t, resp.Checks["livetail"].Critical)
}

func TestReady_CriticalFailure_Returns503(t *testing.T) {
	r := newRouter(ok("postgres", true), failing("clickhouse", true, errors.New("dial tcp 10.0.0.5:9000: refused")), ok("livetail", false))

	w, _ := get(t, r, "/api/v1/health/ready")
	resp := decodeReady(t, w)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "unavailable", resp.Status)
	assert.Equal(t, "error", resp.Checks["clickhouse"].Status)
	assert.Equal(t, "ok", resp.Checks["postgres"].Status)
}

func TestReady_OnlyNonCriticalFailure_ReturnsDegraded200(t *testing.T) {
	r := newRouter(ok("postgres", true), ok("processor", true), failing("livetail", false, errors.New("no partitions")))

	w, _ := get(t, r, "/api/v1/health/ready")
	resp := decodeReady(t, w)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "degraded", resp.Status)
	assert.Equal(t, "error", resp.Checks["livetail"].Status)
}

func TestReady_CriticalAndNonCriticalFailure_Returns503(t *testing.T) {
	r := newRouter(failing("processor", true, errors.New("x")), failing("livetail", false, errors.New("y")))

	w, _ := get(t, r, "/api/v1/health/ready")

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "unavailable", decodeReady(t, w).Status)
}

func TestReady_HangingChecker_TimesOutWithinBound(t *testing.T) {
	r := newRouter(ok("postgres", true), hanging("clickhouse", true, 5*time.Second))

	w, elapsed := get(t, r, "/api/v1/health/ready")
	resp := decodeReady(t, w)

	assert.Less(t, elapsed, testTimeout+500*time.Millisecond, "handler must not wait for a checker that ignores ctx")
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "timeout", resp.Checks["clickhouse"].Status)
	assert.Equal(t, "ok", resp.Checks["postgres"].Status)
}

func TestReady_CheckerReturningDeadlineExceeded_IsTimeout(t *testing.T) {
	c := &mockChecker{name: "redpanda", critical: true, fn: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	r := newRouter(c)

	w, _ := get(t, r, "/api/v1/health/ready")

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "timeout", decodeReady(t, w).Checks["redpanda"].Status)
}

func TestReady_ChecksRunConcurrently(t *testing.T) {
	d := 120 * time.Millisecond
	slow := func(name string) *mockChecker {
		return &mockChecker{name: name, critical: true, fn: func(context.Context) error { time.Sleep(d); return nil }}
	}
	r := newRouter(slow("a"), slow("b"), slow("c"))

	w, elapsed := get(t, r, "/api/v1/health/ready")

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Less(t, elapsed, 2*d, "checks should run in parallel, not sequentially")
}

func TestReady_ResponseDoesNotLeakErrorDetails(t *testing.T) {
	secret := "postgres://admin:hunter2@db.internal:5432/logstorm"
	r := newRouter(failing("postgres", true, errors.New(secret)))

	w, _ := get(t, r, "/api/v1/health/ready")

	body := w.Body.String()
	assert.False(t, strings.Contains(body, "hunter2"), body)
	assert.False(t, strings.Contains(body, "db.internal"), body)
}

func TestPaths(t *testing.T) {
	assert.Equal(t,
		[]string{"/api/v1/health", "/api/v1/health/live", "/api/v1/health/ready"},
		health.Paths("/api/v1"))
}
