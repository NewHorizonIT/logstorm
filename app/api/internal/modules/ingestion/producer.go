package ingestion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rs/zerolog"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

type RedpandaProducer struct {
	client         *kgo.Client
	topic          string
	dlqTopic       string
	produceTimeout time.Duration
	log            zerolog.Logger
}

func NewRedpandaProducer(brokers []string, topic, dlqTopic string, produceTimeout time.Duration, log zerolog.Logger) (*RedpandaProducer, error) {
	p, err := newRedpandaProducer(brokers, topic, dlqTopic, produceTimeout, log)
	if err != nil {
		return nil, err
	}

	if err := ensureTopic(p.client, topic); err != nil {
		p.client.Close()
		return nil, fmt.Errorf("ensure topic %q: %w", topic, err)
	}

	if err := ensureTopic(p.client, dlqTopic); err != nil {
		p.client.Close()
		return nil, fmt.Errorf("ensure dlq topic %q: %w", dlqTopic, err)
	}

	return p, nil
}

func newRedpandaProducer(brokers []string, topic, dlqTopic string, produceTimeout time.Duration, log zerolog.Logger) (*RedpandaProducer, error) {
	requestOverhead := produceTimeout / 3
	requestTimeout := produceTimeout - requestOverhead

	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.RecordDeliveryTimeout(produceTimeout),
		kgo.ProduceRequestTimeout(requestTimeout),
		kgo.RequestTimeoutOverhead(requestOverhead),
		kgo.DisableIdempotentWrite(),
	)
	if err != nil {
		return nil, fmt.Errorf("create redpanda client: %w", err)
	}

	return &RedpandaProducer{
		client:         client,
		topic:          topic,
		dlqTopic:       dlqTopic,
		produceTimeout: produceTimeout,
		log:            log,
	}, nil
}

func (p *RedpandaProducer) Publish(ctx context.Context, event *LogEvent) error {
	record, err := p.logRecord(event)
	if err != nil {
		return err
	}
	return p.produceSync(ctx, record)
}

func (p *RedpandaProducer) PublishBatch(ctx context.Context, events []*LogEvent) error {
	records := make([]*kgo.Record, 0, len(events))
	for _, event := range events {
		record, err := p.logRecord(event)
		if err != nil {
			return err
		}
		records = append(records, record)
	}
	return p.produceSync(ctx, records...)
}

func (p *RedpandaProducer) PublishDLQ(ctx context.Context, key string, data []byte) error {
	return p.produceSync(ctx, &kgo.Record{
		Topic: p.dlqTopic,
		Key:   []byte(key),
		Value: data,
	})
}

func (p *RedpandaProducer) logRecord(event *LogEvent) (*kgo.Record, error) {
	payload, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("marshal log event: %w", err)
	}
	return &kgo.Record{
		Topic: p.topic,
		Key:   []byte(event.ProjectID.String()),
		Value: payload,
	}, nil
}

func (p *RedpandaProducer) produceSync(ctx context.Context, records ...*kgo.Record) error {
	ctx, cancel := context.WithTimeout(ctx, p.produceTimeout)
	defer cancel()

	var errs []error
	for _, r := range p.client.ProduceSync(ctx, records...) {
		if r.Err != nil {
			errs = append(errs, r.Err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("produce %d of %d records: %w", len(errs), len(records), errors.Join(errs...))
	}
	return nil
}

func (p *RedpandaProducer) CheckTopics(ctx context.Context) error {
	md, err := kadm.NewClient(p.client).Metadata(ctx, p.topic, p.dlqTopic)
	if err != nil {
		return fmt.Errorf("redpanda metadata: %w", err)
	}
	return EvaluateTopics(md.Topics, p.topic, p.dlqTopic)
}

func (p *RedpandaProducer) Close() {
	if err := p.client.Flush(context.Background()); err != nil {
		p.log.Error().Err(err).Msg("redpanda producer flush on close failed")
	}
	p.client.Close()
}

func ensureTopic(client *kgo.Client, topic string) error {
	adm := kadm.NewClient(client)

	resp, err := adm.CreateTopics(context.Background(), 3, 1, nil, topic)
	if err != nil {
		return err
	}

	for _, t := range resp {
		if t.Err != nil && !errors.Is(t.Err, kerr.TopicAlreadyExists) {
			return fmt.Errorf("create topic: %w", t.Err)
		}
	}

	return nil
}
