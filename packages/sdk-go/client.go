package sdkgo

import (
	"context"
	"sync"
	"sync/atomic"
)

// Client sends log events to the LogStorm ingestion API.
// Create a Client with New, use it to emit log events, and call Shutdown
// before your program exits to flush any buffered events.
//
//	client, err := sdkgo.New("lsk_xxx", sdkgo.WithService("my-service"))
//	if err != nil { ... }
//	defer client.Shutdown(context.Background())
//
//	client.Info("user logged in", sdkgo.F("user_id", "123"))
type Client struct {
	cfg    Config
	ch     chan *logEvent
	done   chan struct{}
	wg     sync.WaitGroup
	sender *httpSender

	// ctx is used for every HTTP request; cancel aborts in-flight and pending
	// sends when Shutdown's context expires.
	ctx    context.Context
	cancel context.CancelFunc

	closed    atomic.Bool
	closeOnce sync.Once
}

// New creates a Client with the given API key and starts the background worker.
// Defaults: endpoint=https://api.logstorm.io, batchSize=50, flushInterval=500ms, channelSize=1000.
// Returns an error if apiKey is empty or any option value is out of range.
func New(apiKey string, opts ...Option) (*Client, error) {
	cfg := Config{
		Endpoint:      defaultEndpoint,
		APIKey:        apiKey,
		BatchSize:     defaultBatchSize,
		FlushInterval: defaultFlushInterval,
		ChannelSize:   defaultChannelSize,
	}
	for _, opt := range opts {
		opt(&cfg)
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		cfg:    cfg,
		ch:     make(chan *logEvent, cfg.ChannelSize),
		done:   make(chan struct{}),
		sender: newHTTPSender(cfg.Endpoint, cfg.APIKey),
		ctx:    ctx,
		cancel: cancel,
	}

	c.wg.Add(1)
	go c.worker()

	return c, nil
}

// Shutdown drains all buffered events, sends them to the API in batches, and
// stops the background worker. It blocks until the flush completes or ctx is
// done. If ctx is done first, in-flight and remaining sends are aborted, the
// unsent events are lost, and ctx.Err() is returned.
//
// Always call Shutdown before your program exits to avoid losing buffered
// events. It is safe to call Shutdown more than once. Events logged after
// Shutdown has been called are discarded.
func (c *Client) Shutdown(ctx context.Context) error {
	c.closeOnce.Do(func() {
		c.closed.Store(true)
		close(c.done)
	})

	finished := make(chan struct{})
	go func() {
		c.wg.Wait()
		close(finished)
	}()

	select {
	case <-finished:
		c.cancel()
		return nil
	case <-ctx.Done():
		c.cancel()
		<-finished
		return ctx.Err()
	}
}

func (c *Client) enqueue(e *logEvent) {
	if c.closed.Load() {
		return
	}
	select {
	case c.ch <- e:
	default:
		// buffer full — drop to never block the caller
	}
}
