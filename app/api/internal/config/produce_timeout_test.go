package config

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var produceTimeoutLine = regexp.MustCompile(`(?m)^  produce_timeout:.*\n`)

func writeConfigWithProduceTimeout(t *testing.T, line string) string {
	t.Helper()
	src, err := os.ReadFile("../../configs/config_test.yaml")
	require.NoError(t, err)
	require.Regexp(t, produceTimeoutLine, string(src), "config_test.yaml must set redpanda.produce_timeout")

	out := produceTimeoutLine.ReplaceAllString(string(src), line)
	path := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(out), 0o600))
	return path
}

func TestLoad_InvalidProduceTimeout_ReturnsValidationErr(t *testing.T) {
	cases := []struct {
		name string
		line string
	}{
		{name: "missing", line: ""},
		{name: "zero", line: "  produce_timeout: 0s\n"},
		{name: "negative", line: "  produce_timeout: -1s\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(LoaderOptions{ConfigFile: writeConfigWithProduceTimeout(t, tc.line)})

			require.Error(t, err)
			assert.Contains(t, err.Error(), "ProduceTimeout")
		})
	}
}

func TestDefaultConfig_ProduceTimeout_Is3s(t *testing.T) {
	for _, file := range []string{dockerConfig, stagingConfig} {
		t.Run(filepath.Base(file), func(t *testing.T) {
			setSecrets(t, strongPG, strongCH, strongJWT)

			cfg, err := Load(LoaderOptions{ConfigFile: file})

			require.NoError(t, err)
			assert.Equal(t, 3*time.Second, cfg.Redpanda.ProduceTimeout)
		})
	}
}
