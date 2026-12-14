package ingestion

import (
	"errors"
	"fmt"

	"github.com/twmb/franz-go/pkg/kadm"
)

// ErrTopicUnhealthy is wrapped by EvaluateTopics failures.
var ErrTopicUnhealthy = errors.New("topic unhealthy")

// EvaluateTopics checks a metadata response: every topic in want must exist,
// have no topic-level error, have at least one partition, and every partition
// must have a leader and no partition-level error.
func EvaluateTopics(details kadm.TopicDetails, want ...string) error {
	for _, name := range want {
		td, ok := details[name]
		if !ok {
			return fmt.Errorf("%w: %s: missing from metadata", ErrTopicUnhealthy, name)
		}
		if td.Err != nil {
			return fmt.Errorf("%w: %s: %w", ErrTopicUnhealthy, name, td.Err)
		}
		if len(td.Partitions) == 0 {
			return fmt.Errorf("%w: %s: no partitions", ErrTopicUnhealthy, name)
		}
		for _, p := range td.Partitions {
			if p.Err != nil {
				return fmt.Errorf("%w: %s[%d]: %w", ErrTopicUnhealthy, name, p.Partition, p.Err)
			}
			if p.Leader < 0 {
				return fmt.Errorf("%w: %s[%d]: no leader", ErrTopicUnhealthy, name, p.Partition)
			}
		}
	}
	return nil
}
