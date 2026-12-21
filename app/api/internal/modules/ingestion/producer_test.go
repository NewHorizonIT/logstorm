package ingestion_test

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/logstorm/api/internal/modules/ingestion"
)

const (
	testTopic    = "logstorm.logs"
	testDLQTopic = "logstorm.logs.dlq"
	// boundSlack is the margin AC4 / AC19 allow on top of produce_timeout.
	boundSlack = 500 * time.Millisecond
)

func newFakeCluster(t *testing.T) *kfake.Cluster {
	t.Helper()
	c, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, testTopic, testDLQTopic))
	require.NoError(t, err)
	t.Cleanup(c.Close)
	return c
}

func newTestProducer(t *testing.T, brokers []string, timeout time.Duration) *ingestion.RedpandaProducer {
	t.Helper()
	p, err := ingestion.NewRedpandaProducerForTest(brokers, testTopic, testDLQTopic, timeout)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	return p
}

// hungBroker accepts TCP connections and never answers, like a broker that
// is up at the network level but stuck.
func hungBroker(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()
	return ln.Addr().String()
}

// stoppedBroker returns an address nothing listens on: connections are refused.
func stoppedBroker(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return addr
}

// failProduceWith makes every produce request fail with code on all partitions.
func failProduceWith(c *kfake.Cluster, code int16) {
	c.ControlKey(int16(kmsg.Produce), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		c.KeepControl()
		req := kreq.(*kmsg.ProduceRequest)
		resp := req.ResponseKind().(*kmsg.ProduceResponse)
		for _, rt := range req.Topics {
			st := kmsg.NewProduceResponseTopic()
			st.Topic, st.TopicID = rt.Topic, rt.TopicID
			for _, rp := range rt.Partitions {
				sp := kmsg.NewProduceResponseTopicPartition()
				sp.Partition = rp.Partition
				sp.ErrorCode = code
				st.Partitions = append(st.Partitions, sp)
			}
			resp.Topics = append(resp.Topics, st)
		}
		return resp, nil, true
	})
}

// AC17
func TestPublishDLQ_Acked_ReturnsNil(t *testing.T) {
	c := newFakeCluster(t)
	p := newTestProducer(t, c.ListenAddrs(), 3*time.Second)

	err := p.PublishDLQ(context.Background(), "key", []byte(`{"bad":true}`))

	assert.NoError(t, err)
}

// AC18
func TestPublishDLQ_ProduceError_ReturnsErr(t *testing.T) {
	c := newFakeCluster(t)
	failProduceWith(c, kerr.TopicAuthorizationFailed.Code)
	p := newTestProducer(t, c.ListenAddrs(), 3*time.Second)

	err := p.PublishDLQ(context.Background(), "key", []byte(`{"bad":true}`))

	assert.Error(t, err)
}

// AC19
func TestPublishDLQ_HungBroker_ReturnsErrWithinTimeout(t *testing.T) {
	timeout := 1 * time.Second
	p := newTestProducer(t, []string{hungBroker(t)}, timeout)

	start := time.Now()
	err := p.PublishDLQ(context.Background(), "key", []byte(`{"bad":true}`))
	elapsed := time.Since(start)

	assert.Error(t, err)
	assert.LessOrEqual(t, elapsed, timeout+boundSlack)
}

// AC4
func TestIngest_HungBroker_Returns503WithinTimeout(t *testing.T) {
	timeout := 1 * time.Second
	p := newTestProducer(t, []string{hungBroker(t)}, timeout)

	start := time.Now()
	w := postIngest(t, p, context.Background(), validLogBody(t))
	elapsed := time.Since(start)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "INGEST_UNAVAILABLE", errorCode(t, w))
	assert.LessOrEqual(t, elapsed, timeout+boundSlack)
}

// AC4: unlike hungBroker, the broker answers metadata and accepts the produce
// request, then never replies. The record is in flight, so cancelling the
// context alone cannot fail it.
func TestIngest_BrokerStallsAfterProduceRequest_Returns503WithinTimeout(t *testing.T) {
	timeout := 1 * time.Second
	c := newFakeCluster(t)
	p := newTestProducer(t, c.ListenAddrs(), timeout)
	stallProduce(t, c)

	start := time.Now()
	w := postIngest(t, p, context.Background(), validLogBody(t))
	elapsed := time.Since(start)

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "INGEST_UNAVAILABLE", errorCode(t, w))
	assert.LessOrEqual(t, elapsed, timeout+boundSlack)
}

// stallProduce makes every produce request hang until the test ends.
// Registered after the producer, so it is released before the producer closes.
func stallProduce(t *testing.T, c *kfake.Cluster) {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c.ControlKey(int16(kmsg.Produce), func(kmsg.Request) (kmsg.Response, error, bool) {
		c.KeepControl()
		c.SleepControl(func() { <-release })
		return nil, nil, false
	})
}

// AC22
func TestIngest_RedpandaStopped_Returns503(t *testing.T) {
	p := newTestProducer(t, []string{stoppedBroker(t)}, time.Second)

	w := postIngest(t, p, context.Background(), validLogBody(t))

	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
	assert.Equal(t, "INGEST_UNAVAILABLE", errorCode(t, w))
}

// AC1 / AC12 against a real (fake) broker: the batch is acked as a whole.
func TestPublishBatch_Acked_ReturnsNil(t *testing.T) {
	c := newFakeCluster(t)
	p := newTestProducer(t, c.ListenAddrs(), 3*time.Second)
	events := []*ingestion.LogEvent{newEvent(t), newEvent(t), newEvent(t)}

	err := p.PublishBatch(context.Background(), events)

	assert.NoError(t, err)
}

// AC15 at producer level: every failed record is reported, not just the first.
func TestPublishBatch_ProduceError_ReturnsClassifiedErr(t *testing.T) {
	c := newFakeCluster(t)
	failProduceWith(c, kerr.TopicAuthorizationFailed.Code)
	p := newTestProducer(t, c.ListenAddrs(), 3*time.Second)

	err := p.PublishBatch(context.Background(), []*ingestion.LogEvent{newEvent(t), newEvent(t)})

	require.Error(t, err)
	assert.Equal(t, "internal", ingestion.ClassifyProduceErrorForTest(err))
}

func newEvent(t *testing.T) *ingestion.LogEvent {
	t.Helper()
	in := ingestion.IngestLogInput{Level: "info", Message: "msg"}
	e, err := in.ToLogEvent(fixedProjectID, "sdk")
	require.NoError(t, err)
	return e
}
