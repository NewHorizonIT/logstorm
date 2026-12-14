package config

// Version is the build version, injected at build time via -ldflags:
//
//	go build -ldflags "-X github.com/logstorm/api/internal/config.Version=v1.2.3" ./cmd/server
//
// Defaults to "dev" when not set.
var Version = "dev"
