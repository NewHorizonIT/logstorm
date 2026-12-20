package config

import "time"

// Config represents the root application configuration.
type Config struct {
	App        AppConfig        `mapstructure:"app" validate:"required"`
	Server     ServerConfig     `mapstructure:"server" validate:"required"`
	Database   DatabaseConfig   `mapstructure:"database" validate:"required"`
	ClickHouse ClickHouseConfig `mapstructure:"clickhouse" validate:"required"`
	Logging    LoggingConfig    `mapstructure:"logging" validate:"required"`
	Auth       AuthConfig       `mapstructure:"auth" validate:"required"`
	CORS       CORSConfig       `mapstructure:"cors" validate:"required"`
	Redpanda   RedpandaConfig   `mapstructure:"redpanda" validate:"required"`
	RateLimit  RateLimitConfig  `mapstructure:"rate_limit"`
	Project    ProjectConfig    `mapstructure:"project"`
	Health     HealthConfig     `mapstructure:"health"`
}

// HealthConfig tunes the readiness endpoint and startup gating.
type HealthConfig struct {
	// Timeout is the hard per-request deadline for /health/ready.
	Timeout time.Duration `mapstructure:"timeout" validate:"gt=0"`
	// FetchErrorThreshold: consecutive consumer fetch errors before a consumer is unhealthy.
	FetchErrorThreshold int `mapstructure:"fetch_error_threshold" validate:"gte=1"`
	// StallThreshold: a consumer poll loop idle longer than this is unhealthy.
	StallThreshold time.Duration `mapstructure:"stall_threshold" validate:"gt=0"`
	// StartupTimeout: max wait for consumers to get partitions before the HTTP server listens.
	StartupTimeout time.Duration `mapstructure:"startup_timeout" validate:"gte=0"`
}

type AppConfig struct {
	Name        string `mapstructure:"name" validate:"required,min=3,max=50"`
	Environment string `mapstructure:"environment" validate:"required,oneof=development staging production test"`
	Version     string `mapstructure:"version"`
}

type ServerConfig struct {
	Protocol       string   `mapstructure:"protocol"        validate:"required,oneof=http https"`
	Host           string   `mapstructure:"host"            validate:"required"`
	Port           int      `mapstructure:"port"            validate:"required,min=1,max=65535"`
	BasePath       string   `mapstructure:"base_path"       validate:"required,startswith=/"`
	TrustedProxies []string `mapstructure:"trusted_proxies"`
}

type DatabaseConfig struct {
	Driver            string        `mapstructure:"driver" validate:"required,oneof=postgres mysql sqlite"`
	Host              string        `mapstructure:"host" validate:"required"`
	Port              int           `mapstructure:"port" validate:"required,min=1,max=65535"`
	Username          string        `mapstructure:"username" validate:"required"`
	Password          string        `mapstructure:"password" validate:"required"`
	Name              string        `mapstructure:"name" validate:"required"`
	TLSEnabled        bool          `mapstructure:"tls_enabled"`
	MaxOpenConns      int           `mapstructure:"max_open_conns" validate:"gte=1"`
	MaxIdleConns      int           `mapstructure:"max_idle_conns" validate:"gte=0"`
	ConnMaxLifetime   time.Duration `mapstructure:"conn_max_lifetime" validate:"gte=0"`
	MaxConnIdleTime   time.Duration `mapstructure:"max_conn_idle_time" validate:"gte=0"`
	HealthCheckPeriod time.Duration `mapstructure:"health_check_period" validate:"gte=0"`
}

type ClickHouseConfig struct {
	Protocol    string `mapstructure:"protocol" validate:"required,oneof=native http"`
	Host        string `mapstructure:"host" validate:"required"`
	HTTPPort    int    `mapstructure:"http_port" validate:"required,min=1,max=65535"`
	NativePort  int    `mapstructure:"native_port" validate:"required,min=1,max=65535"`
	Username    string `mapstructure:"username" validate:"required"`
	Password    string `mapstructure:"password"`
	Database    string `mapstructure:"database" validate:"required"`
	Secure      bool   `mapstructure:"secure"`
	Compression bool   `mapstructure:"compression"`
	// Add fields support for connection lifecycles and pooling
	MaxOpenConns    int           `mapstructure:"max_open_conns" validate:"gte=1"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns" validate:"gte=0"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime" validate:"gte=0"`
}

type LoggingConfig struct {
	Level          string `mapstructure:"level" validate:"required,oneof=debug info warn error fatal panic"`
	Format         string `mapstructure:"format" validate:"required,oneof=json console"`
	Output         string `mapstructure:"output" validate:"required"`
	Environment    string `mapstructure:"environment" validate:"required,oneof=development staging production test"`
	ConsoleEnabled bool   `mapstructure:"console_enabled"`

	// File logging configuration
	FilePath    string `mapstructure:"file_path" validate:"required_if=Output file"`
	FileEnabled bool   `mapstructure:"file_enabled"`

	// Rotation configuration
	RotationEnabled    bool `mapstructure:"rotation_enabled"`
	RotationMaxSize    int  `mapstructure:"rotation_max_size" validate:"required_if=RotationEnabled true,gte=1"`
	RotationMaxAge     int  `mapstructure:"rotation_max_age" validate:"required_if=RotationEnabled true,gte=1"`
	RotationMaxBackups int  `mapstructure:"rotation_max_backups" validate:"required_if=RotationEnabled true,gte=0"`
	CompressionEnabled bool `mapstructure:"compression_enabled"`
}

type AuthConfig struct {
	JWTSecret       string        `mapstructure:"jwt_secret" validate:"required,min=32"`
	AccessTokenTTL  time.Duration `mapstructure:"access_token_ttl" validate:"required"`
	RefreshTokenTTL time.Duration `mapstructure:"refresh_token_ttl" validate:"required"`
}

type CORSConfig struct {
	AllowedOrigins []string `mapstructure:"allowed_origins" validate:"required,min=1,dive,required"`
	AllowedMethods []string `mapstructure:"allowed_methods" validate:"required,min=1,dive,required"`
	AllowedHeaders []string `mapstructure:"allowed_headers" validate:"required,min=1,dive,required"`
}

type RedpandaConfig struct {
	Brokers         []string      `mapstructure:"brokers" validate:"required,min=1,dive,required"`
	Topic           string        `mapstructure:"topic" validate:"required"`
	GroupID         string        `mapstructure:"group_id" validate:"required"`
	DLQTopic        string        `mapstructure:"dlq_topic" validate:"required"`
	LiveTailGroupID string        `mapstructure:"livetail_group_id" validate:"required"`
	ProduceTimeout  time.Duration `mapstructure:"produce_timeout" validate:"required,gt=0"`
}

type ProjectConfig struct {
	LogCleanupInterval time.Duration `mapstructure:"log_cleanup_interval"`
}

type RateLimitConfig struct {
	Enabled   bool                     `mapstructure:"enabled"`
	Ingestion RateLimitIngestionConfig `mapstructure:"ingestion"`
	Auth      RateLimitAuthConfig      `mapstructure:"auth"`
}

type RateLimitIngestionConfig struct {
	RequestsPerSecond float64 `mapstructure:"requests_per_second" validate:"gte=0"`
	RequestBurst      int     `mapstructure:"request_burst"       validate:"gte=0"`
	EventsPerSecond   float64 `mapstructure:"events_per_second"   validate:"gte=0"`
	EventBurst        int     `mapstructure:"event_burst"         validate:"gte=0"`
}

type RateLimitAuthConfig struct {
	LoginRequestsPerMinute    int `mapstructure:"login_requests_per_minute"    validate:"gte=0"`
	LoginBurst                int `mapstructure:"login_burst"                  validate:"gte=0"`
	RegisterRequestsPerMinute int `mapstructure:"register_requests_per_minute" validate:"gte=0"`
	RegisterBurst             int `mapstructure:"register_burst"               validate:"gte=0"`
}
