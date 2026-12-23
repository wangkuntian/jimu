package config

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoad(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.HTTP.Port == 0 {
		t.Error("expected HTTP.Port to be set")
	}
}

func TestDBPasswordOverride(t *testing.T) {
	t.Setenv("DB_PASSWORD", "secret-from-env")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.DB.configured() {
		// 0 能力项目不生成 db 段，DB_* 注入按设计被忽略；这里没有可覆盖的目标。
		t.Skip("project has no db section; DB_* overrides are intentionally ignored")
	}
	if cfg.DB.Password != "secret-from-env" {
		t.Errorf("expected DB_PASSWORD to override, got %q", cfg.DB.Password)
	}
}

func TestValidateHTTPMode(t *testing.T) {
	// http.mode 验证通过 YAML 文件，不通过环境变量
	cfg := validProdConfig()
	cfg.HTTP.Mode = "invalid"
	err := cfg.Validate("prod")
	if err == nil {
		t.Fatal("expected error for invalid http.mode, got nil")
	}
	if !strings.Contains(err.Error(), "invalid http.mode") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateLogLevel(t *testing.T) {
	cfg := validProdConfig()
	cfg.Log.Level = "trace"
	err := cfg.Validate("prod")
	if err == nil {
		t.Fatal("expected error for invalid log.level, got nil")
	}
	if !strings.Contains(err.Error(), "invalid log.level") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateLogFormat(t *testing.T) {
	cfg := validProdConfig()
	cfg.Log.Format = "xml"
	err := cfg.Validate("prod")
	if err == nil {
		t.Fatal("expected error for invalid log.format, got nil")
	}
	if !strings.Contains(err.Error(), "invalid log.format") {
		t.Errorf("unexpected error: %v", err)
	}
}

func validProdConfig() Config {
	return Config{
		HTTP: HTTPConfig{
			Host:                 "0.0.0.0",
			Port:                 8080,
			Mode:                 HTTPModeRelease,
			ReadHeaderTimeoutSec: 5,
			ReadTimeoutSec:       15,
			WriteTimeoutSec:      30,
			IdleTimeoutSec:       60,
			ShutdownTimeoutSec:   30,
			MaxBodyBytes:         1 << 20,
			TrustedProxies:       []string{"127.0.0.1"},
			AllowedOrigins:       []string{"https://admin.example.com"},
		},
		Management: ManagementConfig{
			Host:            "127.0.0.1",
			Port:            9090,
			ProbeTimeoutSec: 2,
		},
		DB: DBConfig{
			Host:             "mariadb",
			Port:             3306,
			User:             "jimu",
			Password:         "strong-db-password",
			Database:         "jimu",
			MaxOpen:          20,
			MaxIdle:          5,
			MaxRetries:       5,
			RetryIntervalSec: 3,
		},
		Redis: RedisConfig{
			Addr:             "redis:6379",
			MaxRetries:       5,
			RetryIntervalSec: 3,
		},
		Log: LogConfig{
			Level:  LogLevelInfo,
			Format: LogFormatJSON,
			Output: "stdout",
		},
		Server: ServerConfig{
			TimeoutSec:     30,
			RateLimitRate:  100,
			RateLimitBurst: 200,
		},
	}
}

func TestValidateProdRejectsInsecureValues(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
		key    string
	}{
		{"default DB password", func(c *Config) { c.DB.Password = "root" }, "db.password"},
		{"invalid management port", func(c *Config) { c.Management.Port = 0 }, "management.port"},
		{"wildcard CORS", func(c *Config) { c.HTTP.AllowedOrigins = []string{"*"} }, "http.allowed_origins"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validProdConfig()
			tt.mutate(&cfg)
			err := cfg.Validate("prod")
			if err == nil || !strings.Contains(err.Error(), tt.key) {
				t.Fatalf("Validate() error = %v, want key %q", err, tt.key)
			}
			if strings.Contains(err.Error(), cfg.DB.Password) {
				t.Fatalf("validation error leaked a secret: %v", err)
			}
		})
	}
}

func TestValidateAllowsHTTPOnlyConfigWithoutDatabaseOrRedis(t *testing.T) {
	cfg := Config{
		HTTP: HTTPConfig{
			Host:                 "127.0.0.1",
			Port:                 8080,
			Mode:                 HTTPModeDebug,
			ReadHeaderTimeoutSec: 5,
			ReadTimeoutSec:       15,
			WriteTimeoutSec:      30,
			IdleTimeoutSec:       60,
			ShutdownTimeoutSec:   15,
			MaxBodyBytes:         1 << 20,
		},
		Management: ManagementConfig{Host: "127.0.0.1", Port: 9090, ProbeTimeoutSec: 1},
		Log:        LogConfig{Level: LogLevelInfo, Format: LogFormatConsole, Output: "stdout"},
	}
	require.NoError(t, cfg.Validate("dev"))
}

func TestValidateEncryptionKeyRequiresExactAES256Length(t *testing.T) {
	for _, tc := range []struct {
		name    string
		key     string
		wantErr bool
	}{
		{"31 bytes", strings.Repeat("a", 31), true},
		{"32 bytes", strings.Repeat("a", 32), false},
		{"33 bytes", strings.Repeat("a", 33), true},
		{"dev placeholder", "dev-encryption-key-change-in-production", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := validProdConfig()
			cfg.Security.EncryptionKey = tc.key
			err := cfg.Validate("dev")
			if tc.wantErr {
				require.ErrorContains(t, err, "security.encryption_key")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestValidateRedisMode(t *testing.T) {
	cfg := validProdConfig()
	cfg.Redis.Mode = "unknown"
	err := cfg.Validate("prod")
	if err == nil || !strings.Contains(err.Error(), "invalid redis.mode") {
		t.Fatalf("Validate() error = %v, want invalid redis.mode", err)
	}
}

func TestValidateRedisSentinelRequiresConfig(t *testing.T) {
	cfg := validProdConfig()
	cfg.Redis.Mode = RedisModeSentinel
	err := cfg.Validate("prod")
	if err == nil || !strings.Contains(err.Error(), "sentinel") {
		t.Fatalf("Validate() error = %v, want sentinel config required", err)
	}

	cfg.Redis.MasterName = "mymaster"
	cfg.Redis.SentinelAddrs = []string{"127.0.0.1:26379"}
	if err := cfg.Validate("prod"); err != nil {
		t.Fatalf("Validate() with valid sentinel config, unexpected error: %v", err)
	}
}

func TestValidateRedisClusterRequiresAddrs(t *testing.T) {
	cfg := validProdConfig()
	cfg.Redis.Mode = RedisModeCluster
	err := cfg.Validate("prod")
	if err == nil || !strings.Contains(err.Error(), "cluster") {
		t.Fatalf("Validate() error = %v, want cluster_addrs required", err)
	}

	cfg.Redis.ClusterAddrs = []string{"127.0.0.1:7000", "127.0.0.1:7001"}
	if err := cfg.Validate("prod"); err != nil {
		t.Fatalf("Validate() with valid cluster config, unexpected error: %v", err)
	}
}

func TestValidateRedisEmptyModeDefaultsSingle(t *testing.T) {
	cfg := validProdConfig()
	cfg.Redis.Mode = ""
	if err := cfg.Validate("prod"); err != nil {
		t.Fatalf("Validate() with empty redis.mode should default to single, got: %v", err)
	}
	if cfg.Redis.Mode != RedisModeSingle {
		t.Fatalf("empty redis.mode should default to %q, got %q", RedisModeSingle, cfg.Redis.Mode)
	}
}

func TestValidateIPAllowlist(t *testing.T) {
	base, err := Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	base.Security.IPAllowlist = []string{"10.0.0.0/8", "127.0.0.1"}
	if err := base.Validate("dev"); err != nil {
		t.Fatalf("valid allowlist rejected: %v", err)
	}

	base.Security.AdminIPAllowlist = []string{"not-a-cidr"}
	if err := base.Validate("dev"); err == nil {
		t.Fatal("invalid admin allowlist should be rejected")
	}
}

func TestCapabilitiesConfigFieldMapping(t *testing.T) {
	v := viper.New()
	v.SetConfigType("yaml")
	conf := `
capabilities:
  enabled:
    - user
    - auth
`
	if err := v.ReadConfig(strings.NewReader(conf)); err != nil {
		t.Fatalf("read config: %v", err)
	}
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	assert.Equal(t, []string{"user", "auth"}, cfg.Capabilities.Enabled)
}

func TestValidateCapabilitiesRejectsBlankName(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Capabilities.Enabled = []string{"user", " "}
	if err := cfg.Validate("dev"); err == nil {
		t.Fatal("expected error for blank capability name")
	}
}

func TestValidateCapabilitiesRejectsDuplicate(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Capabilities.Enabled = []string{"user", "user"}
	if err := cfg.Validate("dev"); err == nil {
		t.Fatal("expected error for duplicate capability name")
	}
}

func TestValidateCapabilitiesAllowsEmpty(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Capabilities.Enabled = nil
	if err := cfg.Validate("dev"); err != nil {
		t.Fatalf("empty enabled must be valid (means all), got %v", err)
	}
}

func TestValidateCapabilitiesTrimsAndDedupes(t *testing.T) {
	cfg := minimalValidConfig(t)
	cfg.Capabilities.Enabled = []string{"user", " user"}
	if err := cfg.Validate("dev"); err == nil {
		t.Fatal("expected duplicate detection after trimming")
	}
	cfg.Capabilities.Enabled = []string{" user ", "auth"}
	if err := cfg.Validate("dev"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assert.Equal(t, []string{"user", "auth"}, cfg.Capabilities.Enabled)
}

// minimalValidConfig 返回一份通过 dev 校验的配置副本，供能力校验用例复用。
func minimalValidConfig(t *testing.T) Config {
	t.Helper()
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	return *cfg
}

func loadEnvOnlyConfig(t *testing.T) *Config {
	t.Helper()
	var cfg Config
	applyEnvOverrides(&cfg, viper.New())
	return &cfg
}

func TestKafkaEnvOverride(t *testing.T) {
	t.Setenv("KAFKA_BROKERS", "k1:9092, k2:9092")
	cfg := loadEnvOnlyConfig(t)
	require.Equal(t, []string{"k1:9092", "k2:9092"}, cfg.Kafka.Brokers)
}

func TestRabbitMQAndS3EnvOverrides(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://guest:guest@rabbitmq:5672/")
	t.Setenv("S3_ENDPOINT", "http://minio:9000")
	t.Setenv("S3_REGION", "us-east-1")
	t.Setenv("S3_BUCKET", "jimu")
	t.Setenv("S3_ACCESS_KEY", "access")
	t.Setenv("S3_SECRET_KEY", "secret")
	t.Setenv("S3_PATH_STYLE", "true")
	cfg := loadEnvOnlyConfig(t)
	require.Equal(t, "amqp://guest:guest@rabbitmq:5672/", cfg.RabbitMQ.URL)
	require.Equal(t, S3Config{
		Endpoint:  "http://minio:9000",
		Region:    "us-east-1",
		Bucket:    "jimu",
		AccessKey: "access",
		SecretKey: "secret",
		PathStyle: true,
	}, cfg.S3)
}

func TestGenericConfigLoadAllowsAbsentServiceSections(t *testing.T) {
	v := viper.New()
	v.SetConfigType("yaml")
	conf := `
http:
  host: "127.0.0.1"
  port: 8080
  mode: "debug"
  read_header_timeout_sec: 5
  read_timeout_sec: 15
  write_timeout_sec: 30
  idle_timeout_sec: 60
  shutdown_timeout_sec: 15
  max_body_bytes: 1048576
management:
  host: "127.0.0.1"
  port: 9090
  probe_timeout_sec: 1
log:
  level: "info"
  format: "console"
  output: "stdout"
`
	require.NoError(t, v.ReadConfig(strings.NewReader(conf)))
	cfg, err := unmarshalConfig(v)
	require.NoError(t, err)
	require.Empty(t, cfg.Kafka.Brokers)
	require.Empty(t, cfg.RabbitMQ.URL)
	require.Equal(t, S3Config{}, cfg.S3)
}

func TestApplyEnvOverridesUsesOpenObserveEnvCredentials(t *testing.T) {
	t.Setenv("OTEL_AUTH_EMAIL", "")
	t.Setenv("OTEL_AUTH_PASSWORD_FILE", "")
	t.Setenv("OTEL_AUTH_PASSWORD", "")
	t.Setenv("ZO_ROOT_USER_EMAIL", "ops@example.com")
	t.Setenv("ZO_ROOT_USER_PASSWORD", "compose-observed-password")

	var cfg Config
	applyEnvOverrides(&cfg, viper.New())

	assert.Equal(t, "ops@example.com", cfg.OTEL.AuthEmail)
	assert.Equal(t, "compose-observed-password", cfg.OTEL.AuthPassword)
}
