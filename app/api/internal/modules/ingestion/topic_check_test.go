package ingestion_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"

	"github.com/logstorm/api/internal/modules/ingestion"
)

func topic(name string, leaders ...int32) kadm.TopicDetail {
	parts := kadm.PartitionDetails{}
	for i, l := range leaders {
		parts[int32(i)] = kadm.PartitionDetail{Topic: name, Partition: int32(i), Leader: l}
	}
	return kadm.TopicDetail{Topic: name, Partitions: parts}
}

func TestEvaluateTopics_AllHealthy(t *testing.T) {
	md := kadm.TopicDetails{
		"logs":     topic("logs", 1, 1, 1),
		"logs.dlq": topic("logs.dlq", 1, 1, 1),
	}
	assert.NoError(t, ingestion.EvaluateTopics(md, "logs", "logs.dlq"))
}

func TestEvaluateTopics_Failures(t *testing.T) {
	withPartErr := topic("logs", 1, 1, 1)
	p := withPartErr.Partitions[1]
	p.Err = kerr.LeaderNotAvailable
	withPartErr.Partitions[1] = p

	cases := map[string]kadm.TopicDetails{
		"missing dlq topic": {"logs": topic("logs", 1)},
		"topic error": {
			"logs":     {Topic: "logs", Err: kerr.UnknownTopicOrPartition},
			"logs.dlq": topic("logs.dlq", 1),
		},
		"no partitions": {
			"logs":     {Topic: "logs", Partitions: kadm.PartitionDetails{}},
			"logs.dlq": topic("logs.dlq", 1),
		},
		"partition without leader": {
			"logs":     topic("logs", 1, -1, 1),
			"logs.dlq": topic("logs.dlq", 1),
		},
		"partition error": {
			"logs":     withPartErr,
			"logs.dlq": topic("logs.dlq", 1),
		},
	}

	for name, md := range cases {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, ingestion.EvaluateTopics(md, "logs", "logs.dlq"), ingestion.ErrTopicUnhealthy)
		})
	}
}
