package clickhousemigrations_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/logstorm/api/internal/modules/project"
	clickhousemigrations "github.com/logstorm/api/migrations/clickhouse"
)

func TestLogsTTLMatchesRetentionConstant(t *testing.T) {
	t.Parallel()

	sql, err := clickhousemigrations.FS.ReadFile("000002_add_logs_ttl.up.sql")
	require.NoError(t, err)

	want := fmt.Sprintf("INTERVAL %d DAY", project.LogRetentionDays)
	assert.Contains(t, string(sql), want,
		"TTL in 000002_add_logs_ttl.up.sql must match project.LogRetentionDays")
}

func TestMigrationsAreSingleStatement(t *testing.T) {
	t.Parallel()

	entries, err := clickhousemigrations.FS.ReadDir(".")
	require.NoError(t, err)

	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		b, err := clickhousemigrations.FS.ReadFile(e.Name())
		require.NoError(t, err)

		body := strings.TrimSpace(stripLineComments(string(b)))
		body = strings.TrimSuffix(body, ";")
		assert.NotContains(t, body, ";", "%s must contain a single SQL statement", e.Name())
	}
}

func stripLineComments(s string) string {
	lines := strings.Split(s, "\n")
	out := lines[:0]
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "--") {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
