package sdkgo_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdkgo "github.com/NewHorizonIT/logstorm/packages/sdk-go"
)

// receivedBatch mirrors the JSON sent by the SDK.
type receivedBatch struct {
	Events []struct {
		Level       string            `json:"level"`
		Message     string            `json:"message"`
		Service     string            `json:"service"`
		Environment string            `json:"environment"`
		Attributes  map[string]string `json:"attributes"`
	} `json:"events"`
}

func newTestServer(t *testing.T, calls *atomic.Int32, batches *[]receivedBatch) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var b receivedBatch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Errorf("decode body: %v", err)
		}
		*batches = append(*batches, b)
		w.WriteHeader(http.StatusAccepted)
	}))
}

func mustNew(t *testing.T, apiKey string, opts ...sdkgo.Option) *sdkgo.Client {
	t.Helper()
	c, err := sdkgo.New(apiKey, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestNew_defaults(t *testing.T) {
	client := mustNew(t, "test-key")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestNew_errorOnEmptyAPIKey(t *testing.T) {
	_, err := sdkgo.New("")
	if err == nil {
		t.Fatal("expected error for empty api key")
	}
}

func TestNew_errorOnInvalidBatchSize(t *testing.T) {
	cases := []int{0, -1, 1001}
	for _, n := range cases {
		_, err := sdkgo.New("key", sdkgo.WithBatchSize(n))
		if err == nil {
			t.Errorf("expected error for batch size %d", n)
		}
	}
}

func TestNew_errorOnInvalidFlushInterval(t *testing.T) {
	cases := []time.Duration{50 * time.Millisecond, 2 * time.Hour}
	for _, d := range cases {
		_, err := sdkgo.New("key", sdkgo.WithFlushInterval(d))
		if err == nil {
			t.Errorf("expected error for flush interval %s", d)
		}
	}
}

func TestNew_errorOnInvalidChannelSize(t *testing.T) {
	cases := []int{0, -1, 100_001}
	for _, n := range cases {
		_, err := sdkgo.New("key", sdkgo.WithChannelSize(n))
		if err == nil {
			t.Errorf("expected error for channel size %d", n)
		}
	}
}

func TestClient_flushesOnBatchSize(t *testing.T) {
	var calls atomic.Int32
	var batches []receivedBatch

	srv := newTestServer(t, &calls, &batches)
	defer srv.Close()

	client := mustNew(t, "key",
		sdkgo.WithEndpoint(srv.URL),
		sdkgo.WithBatchSize(3),
		sdkgo.WithFlushInterval(10*time.Second),
	)

	client.Info("msg 1")
	client.Warn("msg 2")
	client.Error("msg 3")

	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client.Shutdown(ctx)

	if calls.Load() == 0 {
		t.Fatal("expected at least one HTTP call")
	}
	total := 0
	for _, b := range batches {
		total += len(b.Events)
	}
	if total != 3 {
		t.Fatalf("expected 3 events total, got %d", total)
	}
}

func TestClient_flushesOnTicker(t *testing.T) {
	var calls atomic.Int32
	var batches []receivedBatch

	srv := newTestServer(t, &calls, &batches)
	defer srv.Close()

	client := mustNew(t, "key",
		sdkgo.WithEndpoint(srv.URL),
		sdkgo.WithBatchSize(100),
		sdkgo.WithFlushInterval(100*time.Millisecond),
	)

	client.Info("ticker event")

	time.Sleep(300 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client.Shutdown(ctx)

	if calls.Load() == 0 {
		t.Fatal("expected ticker to trigger a flush")
	}
}

func TestClient_shutdownDrainsChannel(t *testing.T) {
	var calls atomic.Int32
	var batches []receivedBatch

	srv := newTestServer(t, &calls, &batches)
	defer srv.Close()

	client := mustNew(t, "key",
		sdkgo.WithEndpoint(srv.URL),
		sdkgo.WithBatchSize(100),
		sdkgo.WithFlushInterval(10*time.Second),
	)

	for i := 0; i < 5; i++ {
		client.Debug("shutdown drain test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	total := 0
	for _, b := range batches {
		total += len(b.Events)
	}
	if total != 5 {
		t.Fatalf("expected 5 events drained on shutdown, got %d", total)
	}
}

func TestClient_defaultServiceAndEnvironment(t *testing.T) {
	var calls atomic.Int32
	var batches []receivedBatch

	srv := newTestServer(t, &calls, &batches)
	defer srv.Close()

	client := mustNew(t, "key",
		sdkgo.WithEndpoint(srv.URL),
		sdkgo.WithService("payments"),
		sdkgo.WithEnvironment("staging"),
		sdkgo.WithBatchSize(1),
	)

	client.Info("test")
	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	client.Shutdown(ctx)

	if len(batches) == 0 || len(batches[0].Events) == 0 {
		t.Fatal("no events received")
	}
	e := batches[0].Events[0]
	if e.Service != "payments" {
		t.Errorf("service: got %q, want %q", e.Service, "payments")
	}
	if e.Environment != "staging" {
		t.Errorf("environment: got %q, want %q", e.Environment, "staging")
	}
}

// safeBatches records batches from concurrent HTTP handlers.
type safeBatches struct {
	mu      sync.Mutex
	batches []receivedBatch
}

func (s *safeBatches) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var b receivedBatch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Errorf("decode body: %v", err)
		}
		s.mu.Lock()
		s.batches = append(s.batches, b)
		s.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}
}

func (s *safeBatches) snapshot() []receivedBatch {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]receivedBatch(nil), s.batches...)
}

func TestClient_shutdownDrainRespectsBatchSize(t *testing.T) {
	var rec safeBatches
	srv := httptest.NewServer(rec.handler(t))
	defer srv.Close()

	const batchSize, total = 10, 95
	client := mustNew(t, "key",
		sdkgo.WithEndpoint(srv.URL),
		sdkgo.WithBatchSize(batchSize),
		sdkgo.WithChannelSize(1000),
		sdkgo.WithFlushInterval(time.Hour),
	)
	for i := 0; i < total; i++ {
		client.Info("drain")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	got := 0
	for _, b := range rec.snapshot() {
		if len(b.Events) > batchSize {
			t.Errorf("request carried %d events, want at most %d", len(b.Events), batchSize)
		}
		got += len(b.Events)
	}
	if got != total {
		t.Fatalf("expected %d events delivered, got %d", total, got)
	}
}

func TestClient_shutdownTwiceDoesNotPanic(t *testing.T) {
	client := mustNew(t, "key")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("first Shutdown: %v", err)
	}
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("second Shutdown: %v", err)
	}
}

func TestClient_logAfterShutdownIsDiscarded(t *testing.T) {
	var rec safeBatches
	srv := httptest.NewServer(rec.handler(t))
	defer srv.Close()

	client := mustNew(t, "key", sdkgo.WithEndpoint(srv.URL), sdkgo.WithBatchSize(1))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	client.Info("too late")
	time.Sleep(100 * time.Millisecond)

	if n := len(rec.snapshot()); n != 0 {
		t.Fatalf("expected no requests after Shutdown, got %d", n)
	}
}

func TestClient_shutdownTimeoutAbortsInFlightRequest(t *testing.T) {
	release := make(chan struct{})
	aborted := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The server only notices a closed connection once the body is read.
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
			aborted <- struct{}{}
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)

	client := mustNew(t, "key",
		sdkgo.WithEndpoint(srv.URL),
		sdkgo.WithBatchSize(1),
	)
	client.Info("stuck")
	client.Info("never sent")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	err := client.Shutdown(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown error: got %v, want context.DeadlineExceeded", err)
	}
	// The SDK's HTTP timeout is 10s, so the server only sees the request end
	// this soon if Shutdown cancelled it.
	select {
	case <-aborted:
	case <-time.After(time.Second):
		t.Fatal("in-flight request was not cancelled after Shutdown timed out")
	}
}

func TestClient_enqueueDropsWhenFull(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second)
	}))
	defer srv.Close()

	client := mustNew(t, "key",
		sdkgo.WithEndpoint(srv.URL),
		sdkgo.WithChannelSize(1),
		sdkgo.WithBatchSize(1),
		sdkgo.WithFlushInterval(10*time.Second),
	)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 100; i++ {
			client.Info("flood")
		}
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("enqueue blocked the caller")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	client.Shutdown(ctx)
}
