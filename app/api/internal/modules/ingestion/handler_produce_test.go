package ingestion_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/logstorm/api/internal/modules/ingestion"
)

// Produce errors as the Redpanda producer surfaces them.
var (
	errUnavailable = fmt.Errorf("produce: %w", kerr.NotEnoughReplicas)
	errTooLarge    = fmt.Errorf("produce: %w", kerr.MessageTooLarge)
	errInternal    = fmt.Errorf("produce: %w", kerr.TopicAuthorizationFailed)
)

func postIngest(t *testing.T, pub ingestion.Publisher, ctx context.Context, body *bytes.Buffer) *httptest.ResponseRecorder {
	t.Helper()
	r := newHandlerRouter(t, pub, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/logs", body)
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func postBatch(t *testing.T, pub ingestion.Publisher, events []map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	r := newHandlerRouter(t, pub, true)
	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/logs/batch", batchBody(t, events))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func failingPublisher(err error) *fakePublisher {
	return &fakePublisher{
		publishFn:      func(context.Context, *ingestion.LogEvent) error { return err },
		publishBatchFn: func(context.Context, []*ingestion.LogEvent) error { return err },
	}
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var resp map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	code, _ := resp["code"].(string)
	return code
}

func validLogBody(t *testing.T) *bytes.Buffer {
	return jsonBody(t, map[string]any{"level": "info", "message": "msg"})
}

// AC2, AC5, AC7
func TestClassifyProduceError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"kerr retriable", kerr.NotEnoughReplicas, "unavailable"},
		{"leader not available wrapped", fmt.Errorf("x: %w", kerr.LeaderNotAvailable), "unavailable"},
		{"deadline exceeded", context.DeadlineExceeded, "unavailable"},
		{"record timeout", kgo.ErrRecordTimeout, "unavailable"},
		{"client closed", kgo.ErrClientClosed, "unavailable"},
		{"client cancelled", context.Canceled, "cancelled"},
		{"message too large", kerr.MessageTooLarge, "too_large"},
		{"topic authorization failed", kerr.TopicAuthorizationFailed, "internal"},
		{"unknown error", errors.New("boom"), "internal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ingestion.ClassifyProduceErrorForTest(tc.err))
		})
	}
}

// AC2, AC5, AC7
func TestIngest_PublishError_MapsStatusAndCode(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"unavailable", errUnavailable, http.StatusServiceUnavailable, "INGEST_UNAVAILABLE"},
		{"too large", errTooLarge, http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE"},
		{"internal", errInternal, http.StatusInternalServerError, "INTERNAL_SERVER_ERROR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := postIngest(t, failingPublisher(tc.err), context.Background(), validLogBody(t))

			assert.Equal(t, tc.wantStatus, w.Code)
			assert.Equal(t, tc.wantCode, errorCode(t, w))
		})
	}
}

// AC3, AC6, AC7
func TestIngest_ErrorResponse_RetryAfterHeader(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"503 has Retry-After 5", errUnavailable, "5"},
		{"413 has none", errTooLarge, ""},
		{"500 has none", errInternal, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := postIngest(t, failingPublisher(tc.err), context.Background(), validLogBody(t))

			assert.Equal(t, tc.want, w.Header().Get("Retry-After"))
		})
	}
}

// AC8
func TestIngest_InvalidJSON_Returns400WithoutPublish(t *testing.T) {
	called := false
	pub := &fakePublisher{publishFn: func(context.Context, *ingestion.LogEvent) error { called = true; return nil }}

	w := postIngest(t, pub, context.Background(), bytes.NewBufferString(`{invalid}`))

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.False(t, called, "publisher must not be called")
}

// AC9
func TestIngest_ValidationError_Returns422WithoutPublish(t *testing.T) {
	called := false
	pub := &fakePublisher{publishFn: func(context.Context, *ingestion.LogEvent) error { called = true; return nil }}

	w := postIngest(t, pub, context.Background(), jsonBody(t, map[string]any{"level": "critical", "message": "msg"}))

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.False(t, called, "publisher must not be called")
}

// AC10
func TestIngest_ClientCancelled_DoesNotWrite202(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pub := &fakePublisher{publishFn: func(ctx context.Context, _ *ingestion.LogEvent) error {
		cancel() // client disconnects while waiting for the ack
		<-ctx.Done()
		return fmt.Errorf("produce: %w", ctx.Err())
	}}

	w := postIngest(t, pub, ctx, validLogBody(t))

	assert.NotEqual(t, http.StatusAccepted, w.Code)
	assert.Empty(t, w.Body.String(), "no response body is written for a cancelled client")
}

// AC11
func TestBatchIngest_ValidEvents_SingleProduceCall(t *testing.T) {
	calls, sizes := 0, []int{}
	pub := &fakePublisher{publishBatchFn: func(_ context.Context, events []*ingestion.LogEvent) error {
		calls++
		sizes = append(sizes, len(events))
		return nil
	}}

	postBatch(t, pub, []map[string]any{validEvent(), validEvent(), validEvent()})

	assert.Equal(t, 1, calls)
	assert.Equal(t, []int{3}, sizes)
}

// AC12
func TestBatchIngest_AllAcked_Returns202WithCountAndOrderedIDs(t *testing.T) {
	var published []*ingestion.LogEvent
	pub := &fakePublisher{publishBatchFn: func(_ context.Context, events []*ingestion.LogEvent) error {
		published = events
		return nil
	}}

	w := postBatch(t, pub, []map[string]any{validEvent(), validEvent(), validEvent()})

	require.Equal(t, http.StatusAccepted, w.Code)
	var resp struct {
		Data struct {
			Count int      `json:"count"`
			IDs   []string `json:"ids"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, 3, resp.Data.Count)
	want := make([]string, len(published))
	for i, e := range published {
		want[i] = e.ID.String()
	}
	assert.Equal(t, want, resp.Data.IDs)
}

// AC13, AC14, AC15
func TestBatchIngest_PartialFailure_StatusByPrecedence(t *testing.T) {
	cases := []struct {
		name           string
		err            error
		wantStatus     int
		wantCode       string
		wantRetryAfter string
	}{
		{"transient only", errors.Join(errUnavailable, errUnavailable), http.StatusServiceUnavailable, "INGEST_UNAVAILABLE", "5"},
		{"too large beats transient", errors.Join(errUnavailable, errTooLarge), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", ""},
		{"too large beats internal", errors.Join(errInternal, errTooLarge), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", ""},
		{"internal beats transient", errors.Join(errUnavailable, errInternal), http.StatusInternalServerError, "INTERNAL_SERVER_ERROR", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := postBatch(t, failingPublisher(tc.err), []map[string]any{validEvent(), validEvent()})

			assert.Equal(t, tc.wantStatus, w.Code)
			assert.Equal(t, tc.wantCode, errorCode(t, w))
			assert.Equal(t, tc.wantRetryAfter, w.Header().Get("Retry-After"))
		})
	}
}
