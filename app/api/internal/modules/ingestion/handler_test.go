package ingestion_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"

	"github.com/logstorm/api/internal/modules/apikey"
	"github.com/logstorm/api/internal/modules/ingestion"
	"github.com/logstorm/api/internal/ratelimit"
)

// --- fake publisher ---

type fakePublisher struct {
	publishFn      func(ctx context.Context, event *ingestion.LogEvent) error
	publishBatchFn func(ctx context.Context, events []*ingestion.LogEvent) error
}

func (f *fakePublisher) Publish(ctx context.Context, event *ingestion.LogEvent) error {
	if f.publishFn != nil {
		return f.publishFn(ctx, event)
	}
	return nil
}

func (f *fakePublisher) PublishBatch(ctx context.Context, events []*ingestion.LogEvent) error {
	if f.publishBatchFn != nil {
		return f.publishBatchFn(ctx, events)
	}

	return nil
}

var fixedProjectID = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// newHandlerRouter sets up a router for handler unit tests.
// withAPIKey=true injects a projectID into the context, simulating a valid API key.
func newHandlerRouter(t *testing.T, pub ingestion.Publisher, withAPIKey bool) *gin.Engine {
	t.Helper()
	h := ingestion.NewIngestionHandler(pub, ratelimit.NoopSDKEventLimiter())
	r := gin.New()
	g := r.Group("/api/v1")
	if withAPIKey {
		g.Use(func(c *gin.Context) {
			c.Set(apikey.ProjectIDKey, fixedProjectID)
			c.Next()
		})
	}
	g.POST("/logs", h.Ingest)
	g.POST("/logs/batch", h.BatchIngest)
	return r
}

// newBatchRouterWithLimiter creates a router with a real event limiter for rate limit tests.
func newBatchRouterWithLimiter(t *testing.T, eventLimiter *ratelimit.SDKEventLimiter) *gin.Engine {
	t.Helper()
	h := ingestion.NewIngestionHandler(&fakePublisher{}, eventLimiter)
	r := gin.New()
	g := r.Group("/api/v1")
	g.Use(func(c *gin.Context) {
		c.Set(apikey.ProjectIDKey, fixedProjectID)
		c.Next()
	})
	g.POST("/logs/batch", h.BatchIngest)
	return r
}

func jsonBody(t *testing.T, v any) *bytes.Buffer {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return bytes.NewBuffer(b)
}

// --- tests ---

func TestIngest_Success(t *testing.T) {
	var capturedEvent *ingestion.LogEvent
	pub := &fakePublisher{
		publishFn: func(_ context.Context, e *ingestion.LogEvent) error {
			capturedEvent = e
			return nil
		},
	}

	r := newHandlerRouter(t, pub, true)
	w := httptest.NewRecorder()
	body := jsonBody(t, map[string]any{
		"level":   "info",
		"message": "user signed in",
		"service": "auth",
	})
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusAccepted, w.Code)

	require.NotNil(t, capturedEvent)
	assert.Equal(t, fixedProjectID, capturedEvent.ProjectID)
	assert.Equal(t, "info", capturedEvent.Level)
	assert.Equal(t, "sdk", capturedEvent.Source)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.NotEmpty(t, resp["data"].(map[string]any)["id"])
}

func TestIngest_MissingAPIKey_Returns401(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, false)
	w := httptest.NewRecorder()
	body := jsonBody(t, map[string]any{"level": "info", "message": "msg"})
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestIngest_InvalidJSON_Returns400(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", bytes.NewBufferString(`{invalid}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestIngest_InvalidLevel_Returns422(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)
	w := httptest.NewRecorder()
	body := jsonBody(t, map[string]any{"level": "critical", "message": "msg"})
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestIngest_EmptyMessage_Returns422(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)
	w := httptest.NewRecorder()
	body := jsonBody(t, map[string]any{"level": "info", "message": "   "})
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestIngest_PublishError_Returns500(t *testing.T) {
	pub := &fakePublisher{
		publishFn: func(_ context.Context, _ *ingestion.LogEvent) error {
			return errors.New("broker unavailable")
		},
	}

	r := newHandlerRouter(t, pub, true)
	w := httptest.NewRecorder()
	body := jsonBody(t, map[string]any{"level": "error", "message": "something failed"})
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestIngest_ErrorResponse_HasCodeAndMessage(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)
	w := httptest.NewRecorder()
	body := jsonBody(t, map[string]any{"level": "bad", "message": "msg"})
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "VALIDATION_ERROR", resp["code"])
	assert.NotEmpty(t, resp["message"])
}

func postLog(t *testing.T, r *gin.Engine, body map[string]any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs", jsonBody(t, body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	return w, resp
}

func TestIngest_TimestampTooOld_Returns422(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)

	w, resp := postLog(t, r, map[string]any{
		"level":     "info",
		"message":   "msg",
		"timestamp": time.Now().UTC().AddDate(0, 0, -31),
	})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "VALIDATION_ERROR", resp["code"])
	assert.Contains(t, resp["message"], "timestamp is older than the retention period (30 days)")
}

func TestIngest_TimestampTooFarFuture_Returns422(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)

	w, resp := postLog(t, r, map[string]any{
		"level":     "info",
		"message":   "msg",
		"timestamp": time.Now().UTC().Add(20 * time.Minute),
	})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "VALIDATION_ERROR", resp["code"])
	assert.Contains(t, resp["message"], "timestamp is more than 15m in the future")
}

// --- BatchIngest tests ---

func batchBody(t *testing.T, events []map[string]any) *bytes.Buffer {
	t.Helper()
	return jsonBody(t, map[string]any{"events": events})
}

func validEvent() map[string]any {
	return map[string]any{"level": "info", "message": "batch event"}
}

func TestBatchIngest_Success(t *testing.T) {
	var capturedEvents []*ingestion.LogEvent
	pub := &fakePublisher{
		publishBatchFn: func(_ context.Context, events []*ingestion.LogEvent) error {
			capturedEvents = events
			return nil
		},
	}

	r := newHandlerRouter(t, pub, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, []map[string]any{validEvent(), validEvent()}))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusAccepted, w.Code)
	require.Len(t, capturedEvents, 2)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	data := resp["data"].(map[string]any)
	assert.Equal(t, float64(2), data["count"])
}

func TestBatchIngest_MissingAPIKey_Returns401(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, false)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, []map[string]any{validEvent()}))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestBatchIngest_InvalidJSON_Returns400(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", bytes.NewBufferString(`{invalid}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestBatchIngest_EventValidationError_Returns422WithIndex(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)
	w := httptest.NewRecorder()
	events := []map[string]any{validEvent(), {"level": "bad", "message": "msg"}}
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, events))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Contains(t, resp["message"], "event[1]")
}

func batchWithStaleEventAtIndex1() []map[string]any {
	stale := validEvent()
	stale["timestamp"] = time.Now().UTC().AddDate(0, 0, -31)
	return []map[string]any{validEvent(), stale, validEvent()}
}

func TestBatchIngest_OneTimestampOutOfRange_Returns422WithIndex(t *testing.T) {
	r := newHandlerRouter(t, &fakePublisher{}, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, batchWithStaleEventAtIndex1()))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "VALIDATION_ERROR", resp["code"])
	assert.True(t, strings.HasPrefix(resp["message"].(string), "event[1]: "),
		"message %q should start with event[1]: ", resp["message"])
}

func TestBatchIngest_OneTimestampOutOfRange_PublishesNothing(t *testing.T) {
	published := false
	pub := &fakePublisher{
		publishBatchFn: func(_ context.Context, _ []*ingestion.LogEvent) error {
			published = true
			return nil
		},
	}
	r := newHandlerRouter(t, pub, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, batchWithStaleEventAtIndex1()))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.False(t, published, "PublishBatch must not be called when any event is rejected")
}

func TestBatchIngest_PublishError_Returns500(t *testing.T) {
	pub := &fakePublisher{
		publishBatchFn: func(_ context.Context, _ []*ingestion.LogEvent) error {
			return errors.New("broker down")
		},
	}
	r := newHandlerRouter(t, pub, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, []map[string]any{validEvent()}))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

func TestBatchIngest_EventRateLimit_Returns429(t *testing.T) {
	// burst=1 so second batch is rate limited
	store := ratelimit.NewInMemoryStore(rate.Limit(0.001), 1, time.Minute)
	eventLimiter := &ratelimit.SDKEventLimiter{RateLimiter: ratelimit.NewRateLimiter(store, true)}
	r := newBatchRouterWithLimiter(t, eventLimiter)

	do := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, []map[string]any{validEvent()}))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w
	}

	first := do()
	assert.Equal(t, http.StatusAccepted, first.Code)

	second := do()
	assert.Equal(t, http.StatusTooManyRequests, second.Code)
	assert.NotEmpty(t, second.Header().Get("Retry-After"))
}

func TestBatchIngest_BatchTooLargeForBurst_Returns400(t *testing.T) {
	// burst=5; sending 10 events exceeds burst permanently
	store := ratelimit.NewInMemoryStore(rate.Limit(1000), 5, time.Minute)
	eventLimiter := &ratelimit.SDKEventLimiter{RateLimiter: ratelimit.NewRateLimiter(store, true)}
	r := newBatchRouterWithLimiter(t, eventLimiter)

	events := make([]map[string]any, 10)
	for i := range events {
		events[i] = validEvent()
	}

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, events))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)

	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "BATCH_TOO_LARGE", resp["code"])
}
