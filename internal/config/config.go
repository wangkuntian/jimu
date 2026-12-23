package config

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
	"github.com/spf13/viper"
)

// 枚举常量
const (
	HTTPModeDebug   = "debug"
	HTTPModeRelease = "release"
	HTTPModeTest    = "test"

	LogLevelDebug = "debug"
	LogLevelInfo  = "info"
	LogLevelWarn  = "warn"
	LogLevelError = "error"

	LogFormatJSON    = "json"
	LogFormatConsole = "console"

	DBDriverMySQL    = "mysql"
	DBDriverPostgres = "postgres"
	DBDriverMariaDB  = "mariadb"

	RedisModeSingle   = "single"   // 单机模式（默认）
	RedisModeSentinel = "sentinel" // 哨兵模式（高可用）
	RedisModeCluster  = "cluster"  // 集群模式
)

var (
	workingDirectoryMu sync.Mutex
	validHTTPModes     = []string{HTTPModeDebug, HTTPModeRelease, HTTPModeTest}
	validLogLevels     = []string{LogLevelDebug, LogLevelInfo, LogLevelWarn, LogLevelError}
	validLogFormats    = []string{LogFormatJSON, LogFormatConsole}
	validDBDrivers     = []string{DBDriverMySQL, DBDriverPostgres, DBDriverMariaDB, ""}
	validRedisModes    = []string{RedisModeSingle, RedisModeSentinel, RedisModeCluster}
)

// WithWorkingDirectory serializes process-wide cwd changes and restores the
// caller's directory before returning. An empty dir only takes the lock.
func WithWorkingDirectory(dir string, fn func() error) error {
	if fn == nil {
		return fmt.Errorf("working directory callback is nil")
	}
	workingDirectoryMu.Lock()
	defer workingDirectoryMu.Unlock()
	if dir == "" {
		return fn()
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("read working directory: %w", err)
	}
	if err := os.Chdir(dir); err != nil {
		return fmt.Errorf("change working directory to %s: %w", dir, err)
	}
	callbackErr := fn()
	if err := os.Chdir(workingDirectory); err != nil {
		if callbackErr == nil {
			return fmt.Errorf("restore working directory: %w", err)
		}
		return fmt.Errorf("%v; restore working directory: %w", callbackErr, err)
	}
	return callbackErr
}

// CaptchaResult 验证码返回
type CaptchaResult struct {
	CaptchaID    string `json:"captcha_id"`
	CaptchaImage string `json:"captcha_image"`
}

// IDConfig 雪花 ID 配置
type IDConfig struct {
	WorkerID int64 `mapstructure:"worker_id"` // worker 编号（0-1023），多实例部署时每个副本需唯一
}

type Config struct {
	HTTP         HTTPConfig         `mapstructure:"http"`
	Management   ManagementConfig   `mapstructure:"management"`
	DB           DBConfig           `mapstructure:"db"`
	Redis        RedisConfig        `mapstructure:"redis"`
	Kafka        KafkaConfig        `mapstructure:"kafka"`
	RabbitMQ     RabbitMQConfig     `mapstructure:"rabbitmq"`
	S3           S3Config           `mapstructure:"s3"`
	RateLimit    RateLimitConfig    `mapstructure:"ratelimit"`
	Log          LogConfig          `mapstructure:"log"`
	Server       ServerConfig       `mapstructure:"server"`
	ID           IDConfig           `mapstructure:"id"`
	Security     SecurityConfig     `mapstructure:"security"`
	OTEL         OTELConfig         `mapstructure:"otel"`
	ErrorReport  ErrorReportConfig  `mapstructure:"error_reporting"`
	HTTPClient   HTTPClientConfig   `mapstructure:"http_client"`
	GRPC         GRPCConfig         `mapstructure:"grpc"`
	Capabilities CapabilitiesConfig `mapstructure:"capabilities"`
	// 元数据（非 YAML 配置，运行时注入）
	Version     string `mapstructure:"-"`
	Environment string `mapstructure:"-"`
}

// OTELConfig OpenTelemetry 可观测性配置（追踪/指标/日志统一走 OTLP gRPC）
type OTELConfig struct {
	Enabled        bool    `mapstructure:"enabled"`
	Endpoint       string  `mapstructure:"endpoint"`
	ServiceName    string  `mapstructure:"service_name"`
	ServiceVersion string  `mapstructure:"service_version"`
	SampleRate     float64 `mapstructure:"sample_rate"`
	// MetricsEnabled 是否将 Prometheus 指标转换为 OTLP 推送到 OpenObserve
	MetricsEnabled bool `mapstructure:"metrics_enabled"`
	// LogsEnabled 是否将结构化日志推送到 OpenObserve
	LogsEnabled bool `mapstructure:"logs_enabled"`
	// MetricsInterval 指标推送间隔（秒），<=0 默认 15
	MetricsInterval int `mapstructure:"metrics_interval_sec"`
	// AuthEmail / AuthPassword OpenObserve 账号凭据（Basic Auth，gRPC metadata authorization）。
	// AuthEmail 为空则不携带凭据（OpenObserve 默认拒绝匿名 OTLP 写入）。
	AuthEmail    string `mapstructure:"auth_email"`
	AuthPassword string `mapstructure:"auth_password"`
	// OrgID OpenObserve 组织（gRPC metadata organization；OpenObserve OTLP 默认组织 default）
	OrgID string `mapstructure:"org_id"`
	// LogsStreamName OpenObserve 日志 stream 名（gRPC metadata stream-name；
	// 空则不携带 header，落 OpenObserve 默认流 default）
	LogsStreamName string `mapstructure:"logs_stream_name"`
	// TracesStreamName OpenObserve 追踪 stream 名（同上，空则落默认流 default）
	TracesStreamName string `mapstructure:"traces_stream_name"`
}

// DefaultOTELConfig 返回默认可观测性配置
func DefaultOTELConfig() OTELConfig {
	return OTELConfig{
		Enabled:          false,
		Endpoint:         "localhost:4317",
		ServiceName:      "jimu",
		ServiceVersion:   "dev",
		SampleRate:       1.0,
		MetricsEnabled:   true,
		LogsEnabled:      true,
		MetricsInterval:  15,
		OrgID:            "default",
		LogsStreamName:   "jimu_logs",
		TracesStreamName: "jimu_traces",
	}
}

// ErrorReportConfig 错误上报配置。
// 定义在 config 包而非 platform/reporter：配置结构归配置层，
// 内核件只接受它需要的值，避免 config 反向依赖内核实现。
type ErrorReportConfig struct {
	// Enabled 是否启用错误上报（false 时 Reporter 为空实现，零开销）
	Enabled bool `mapstructure:"enabled"`
}

// HTTPClientConfig 出站 HTTP client 配置
type HTTPClientConfig struct {
	TimeoutSec      int `mapstructure:"timeout_sec"`       // 单次请求超时（秒），0 用默认 10
	MaxRetries      int `mapstructure:"max_retries"`       // 失败重试次数，0 用默认 2
	RetryIntervalMS int `mapstructure:"retry_interval_ms"` // 重试基础间隔（毫秒），0 用默认 200
	RateLimitRate   int `mapstructure:"rate_limit_rate"`   // 每秒请求数（按目标 host 独立限流），0 不限流
	RateLimitBurst  int `mapstructure:"rate_limit_burst"`  // 令牌桶容量，0 用 rate（桶=平均速率）
}

// GRPCConfig gRPC server 配置（与 HTTP 双栈并存，可选启用）
type GRPCConfig struct {
	Enabled    bool      `mapstructure:"enabled"`     // 是否启用 gRPC server
	Host       string    `mapstructure:"host"`        // 监听地址
	Port       int       `mapstructure:"port"`        // 监听端口
	TimeoutSec int       `mapstructure:"timeout_sec"` // 单请求处理超时（秒），0 不限
	TLS        TLSConfig `mapstructure:"tls"`         // TLS/mTLS 配置（与 HTTP 侧同构）
}

// CapabilitiesConfig 能力启用开关（v0.3.0 可插拔能力）
type CapabilitiesConfig struct {
	// Enabled 启用的能力名清单；留空表示全部启用（保持向后兼容）
	Enabled []string `mapstructure:"enabled"`
}

// ServerConfig 服务运行时配置
type ServerConfig struct {
	TimeoutSec     int `mapstructure:"timeout_sec"`      // 请求超时秒数，0 表示不限制
	RateLimitRate  int `mapstructure:"rate_limit_rate"`  // 全局限流速率（每秒请求数），0 表示不限流
	RateLimitBurst int `mapstructure:"rate_limit_burst"` // 限流桶容量，允许的突发请求数
	// 并发上限（负载保护）：超过上限返回 1010/503；0 表示不限制
	MaxConcurrency    int `mapstructure:"max_concurrency"`
	ConcurrencyWaitMs int `mapstructure:"concurrency_wait_ms"` // 超限后的排队等待上限（毫秒），0=立即拒绝
}

// SecurityConfig 安全头配置
type SecurityConfig struct {
	ContentTypeOptions    string `mapstructure:"content_type_options"`    // X-Content-Type-Options
	FrameOptions          string `mapstructure:"frame_options"`           // X-Frame-Options
	XSSProtection         string `mapstructure:"xss_protection"`          // X-XSS-Protection
	StrictTransport       string `mapstructure:"strict_transport"`        // Strict-Transport-Security
	ContentSecurityPolicy string `mapstructure:"content_security_policy"` // Content-Security-Policy
	ReferrerPolicy        string `mapstructure:"referrer_policy"`         // Referrer-Policy
	PermissionsPolicy     string `mapstructure:"permissions_policy"`      // Permissions-Policy

	// CSRF 防护密钥。非空时启用 CSRF 中间件（Bearer 认证请求自动跳过，不影响 JWT API）
	CSRFSecret string `mapstructure:"csrf_secret"`

	// 字段级加密密钥（AES-256-GCM，非空时必须恰好 32 字节）。空则明文模式
	// （email/phone 不加密存储，仍计算盲索引）。建议 ENCRYPTION_KEY 或 ENCRYPTION_KEY_FILE 注入；
	// 启用后存量明文行可正常解密读回。
	EncryptionKey string `mapstructure:"encryption_key"`

	// IP 白名单（CIDR 或单个 IP）。为空表示不限制；非空时仅放行列表内来源，
	// 其余请求返回 403。客户端 IP 由 gin 依据 trusted_proxies 解析 X-Forwarded-For。
	IPAllowlist []string `mapstructure:"ip_allowlist"`
	// 管理端 IP 白名单（/api/v1/admin）。为空表示沿用 IPAllowlist；同样非空时仅放行列表内来源。
	AdminIPAllowlist []string `mapstructure:"admin_ip_allowlist"`

	// 幂等中间件：客户端携带 Idempotency-Key 时，同键重复请求返回首次结果（默认启用）。
	IdempotencyEnabled bool `mapstructure:"idempotency_enabled"`
	// 幂等记录保留时长（秒），0 用默认 24 小时
	IdempotencyTTLSec int `mapstructure:"idempotency_ttl_sec"`
}

// DefaultSecurityConfig 返回默认安全配置
func DefaultSecurityConfig() SecurityConfig {
	return SecurityConfig{
		ContentTypeOptions:    "nosniff",
		FrameOptions:          "DENY",
		XSSProtection:         "1; mode=block",
		StrictTransport:       "max-age=31536000; includeSubDomains",
		ContentSecurityPolicy: "default-src 'self'",
		ReferrerPolicy:        "strict-origin-when-cross-origin",
		PermissionsPolicy:     "camera=(), microphone=(), geolocation=()",
	}
}

type ManagementConfig struct {
	Host            string `mapstructure:"host"`
	Port            int    `mapstructure:"port"`
	EnablePprof     bool   `mapstructure:"enable_pprof"`
	ProbeTimeoutSec int    `mapstructure:"probe_timeout_sec"`
}

type HTTPConfig struct {
	Host                 string    `mapstructure:"host"`
	Port                 int       `mapstructure:"port"`
	Mode                 string    `mapstructure:"mode"`
	ReadHeaderTimeoutSec int       `mapstructure:"read_header_timeout_sec"`
	ReadTimeoutSec       int       `mapstructure:"read_timeout_sec"`
	WriteTimeoutSec      int       `mapstructure:"write_timeout_sec"`
	IdleTimeoutSec       int       `mapstructure:"idle_timeout_sec"`
	ShutdownTimeoutSec   int       `mapstructure:"shutdown_timeout_sec"`
	MaxBodyBytes         int64     `mapstructure:"max_body_bytes"`
	TrustedProxies       []string  `mapstructure:"trusted_proxies"`
	AllowedOrigins       []string  `mapstructure:"allowed_origins"`
	TLS                  TLSConfig `mapstructure:"tls"`
}

// TLSConfig TLS 配置（HTTP 与 gRPC 共用）
type TLSConfig struct {
	Enabled  bool   `mapstructure:"enabled"`   // 是否启用 TLS
	CertFile string `mapstructure:"cert_file"` // 服务端证书文件路径
	KeyFile  string `mapstructure:"key_file"`  // 服务端私钥文件路径
	// 客户端 CA 证书文件：非空时启用双向认证（mTLS），要求并校验客户端证书
	ClientCAFile string `mapstructure:"client_ca_file"`
}

type DBConfig struct {
	Driver             string `mapstructure:"driver"` // 数据库驱动: mysql, postgres, mariadb (默认 mysql)
	Host               string `mapstructure:"host"`
	Port               int    `mapstructure:"port"`
	User               string `mapstructure:"user"`
	Password           string `mapstructure:"password"`
	Database           string `mapstructure:"database"`
	MaxOpen            int    `mapstructure:"max_open"`
	MaxIdle            int    `mapstructure:"max_idle"`
	ConnMaxLifetimeSec int    `mapstructure:"conn_max_lifetime_sec"`
	ConnMaxIdleTimeSec int    `mapstructure:"conn_max_idle_time_sec"`
	MaxRetries         int    `mapstructure:"max_retries"`
	RetryIntervalSec   int    `mapstructure:"retry_interval_sec"`
	// 读写分离
	ReadHosts []string `mapstructure:"read_hosts"` // 从库地址列表
	ReadPorts []int    `mapstructure:"read_ports"` // 从库端口列表
	// 熔断（DB 不可用时快速失败，避免每请求都等连接/查询超时）
	Breaker BreakerConfig `mapstructure:"breaker"`
}

// BreakerConfig 依赖熔断配置（Redis/DB 共用）
type BreakerConfig struct {
	Enabled         bool `mapstructure:"enabled"`           // 是否启用熔断
	MaxFailures     int  `mapstructure:"max_failures"`      // 连续失败阈值（默认 5）
	ResetTimeoutSec int  `mapstructure:"reset_timeout_sec"` // 冷却时间秒（默认 10）
}

// RateLimitConfig 限流维度配置（全局 IP 令牌桶见 server.rate_limit_*）。
// 目前只支持租户维度；API Key 维度限流没有实现，新增前请先定配置键与认证中间件的连线方式。
type RateLimitConfig struct {
	Tenant RateLimitDimension `mapstructure:"tenant"` // 租户维度（Redis 滑动窗口，全局挂载）
}

// RateLimitDimension 单个限流维度配置
type RateLimitDimension struct {
	Enabled   bool `mapstructure:"enabled"`    // 是否启用
	Limit     int  `mapstructure:"limit"`      // 窗口内允许的最大请求数
	WindowSec int  `mapstructure:"window_sec"` // 窗口大小（秒）
}

type RedisConfig struct {
	Mode string `mapstructure:"mode"` // single / sentinel / cluster，默认 single

	// 单机模式
	Addr string `mapstructure:"addr"`

	// 哨兵模式
	MasterName       string   `mapstructure:"master_name"`       // 哨兵 master 名称
	SentinelAddrs    []string `mapstructure:"sentinel_addrs"`    // 哨兵节点地址列表
	SentinelPassword string   `mapstructure:"sentinel_password"` // 哨兵节点密码（可选）

	// 集群模式
	ClusterAddrs []string `mapstructure:"cluster_addrs"` // 集群节点地址列表

	Password         string `mapstructure:"password"`
	DB               int    `mapstructure:"db"`
	PoolSize         int    `mapstructure:"pool_size"`
	MinIdleConns     int    `mapstructure:"min_idle_conns"`
	ReadTimeoutSec   int    `mapstructure:"read_timeout_sec"`
	WriteTimeoutSec  int    `mapstructure:"write_timeout_sec"`
	MaxRetries       int    `mapstructure:"max_retries"`
	RetryIntervalSec int    `mapstructure:"retry_interval_sec"`
	// 熔断（Redis 不可用时快速失败，避免每请求都等读/写超时）
	Breaker BreakerConfig `mapstructure:"breaker"`
}

// KafkaConfig Kafka 内核连接配置
type KafkaConfig struct {
	Brokers []string `mapstructure:"brokers"`
}

// RabbitMQConfig RabbitMQ 内核连接配置
type RabbitMQConfig struct {
	URL string `mapstructure:"url"`
}

// S3Config S3 兼容对象存储内核连接配置
type S3Config struct {
	Endpoint  string `mapstructure:"endpoint"`
	Region    string `mapstructure:"region"`
	Bucket    string `mapstructure:"bucket"`
	AccessKey string `mapstructure:"access_key"`
	SecretKey string `mapstructure:"secret_key"`
	PathStyle bool   `mapstructure:"path_style"`
}

type LogConfig struct {
	Level      string `mapstructure:"level"`
	Format     string `mapstructure:"format"`
	Output     string `mapstructure:"output"`
	MaxSize    int    `mapstructure:"max_size"`    // MB
	MaxBackups int    `mapstructure:"max_backups"` // 保留文件数
	MaxAge     int    `mapstructure:"max_age"`     // 保留天数
	Compress   bool   `mapstructure:"compress"`    // 是否压缩
}

// Load 加载配置
// 优先级：环境变量 > app.{env}.yaml > app.yaml
func Load() (*Config, error) {
	cfg, _, err := LoadWithSections()
	return cfg, err
}

// SectionDecoder 按 YAML 点分键（如 "tenant.provisioning"）解码单个配置段。
// 组合根用它解码各能力自有的配置段，从而 internal/config 无需知道能力存在。
type SectionDecoder interface {
	UnmarshalKey(key string, rawVal any) error
}

// sectionDecoder 把 viper 适配为 SectionDecoder：viper 的 UnmarshalKey 带变参
// （...DecoderConfigOption），不直接满足该接口。
type sectionDecoder struct{ v *viper.Viper }

func (d sectionDecoder) UnmarshalKey(key string, rawVal any) error {
	return d.v.UnmarshalKey(key, rawVal)
}

// LoadWithSections 加载内核配置并返回段解码器：内核段由本包解析与校验，
// 能力段由组合根按启用集自行解码（未启用的能力不出现也不校验，见设计 §8）。
// 解码器与内核配置同源（同一 viper 实例），确保环境覆盖文件对两者一致生效。
func LoadWithSections() (*Config, SectionDecoder, error) {
	v, err := buildViper()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := unmarshalConfig(v)
	if err != nil {
		return nil, nil, err
	}
	return cfg, sectionDecoder{v: v}, nil
}

// ProdConfigValidator 可选接口：能力配置段在生产环境下需要追加的加严校验。
// 框架在 APP_ENV=prod 时按类型断言调用（如 auth 的 jwt_secret 强度）。
type ProdConfigValidator interface {
	ValidateProd() error
}

// SectionConfig 能力配置段实现的加载钩子：解码后先填默认值、再自校验。
// 两个方法都定义在**指针**接收者上，确保钩子作用于解码后的实际值
// （方法值会在传参时绑定接收者副本，故不能把钩子当函数值传递）。
type SectionConfig interface {
	ApplyDefaults()
	Validate() error
}

// LoadSection 解码单个能力配置段到 out（须为实现 SectionConfig 的指针）：
// 解码 → 默认值 → 校验。
//
// 设计 §8：能力配置由能力自身声明默认值与校验。组合根只对**启用**的能力调用
// 本函数，因此未启用能力的配置段既不出现也不校验。key 为 YAML 点分路径
// （如 "tenant.provisioning"），能力可拥有嵌套段。
func LoadSection[T SectionConfig](dec SectionDecoder, key string, out T) error {
	if err := dec.UnmarshalKey(key, out); err != nil {
		return fmt.Errorf("decode capability config %q: %w", key, err)
	}
	out.ApplyDefaults()
	if err := out.Validate(); err != nil {
		return fmt.Errorf("invalid capability config %q: %w", key, err)
	}
	return nil
}

// SearchDepthUp 是「从工作目录向上找项目根」的最大层数，**含 cwd 本身**（cwd、父、祖父…）。
//
// 它有两个消费方，口径必须一致（P2.8 统一）：
//   - 本包的 buildViper：向上找 `configs/` 目录；
//   - `tools/generator` 的 frameworkRoot：向上找声明 `module jimu` 的源根。
//
// 两处不一致会出现「源根找到了、`jimu new --report` 却在 ProbeAssembly 加载能力配置段时失败」的
// 半路失败 —— 生成器于是改用同一常量做 fail-closed 的早失败。
const SearchDepthUp = 5

// buildViper 构造并读取配置的 viper 实例（含环境覆盖文件合并）
func buildViper() (*viper.Viper, error) {
	env := os.Getenv("APP_ENV")

	v := viper.New()

	// 正常启动不加载项目根 .env；Compose 使用 --env-file /dev/null 禁止自动读取，
	// 只显式注入运行时变量与 secret 文件路径。

	// 加载 yaml 配置
	v.SetConfigName("app")
	v.SetConfigType("yaml")

	// 查找项目根目录下的 configs/（最多向上 SearchDepthUp 层，含 cwd —— 与生成器的源根发现同口径）
	wd, _ := os.Getwd()
	for i := 0; i < SearchDepthUp; i++ {
		cfgDir := filepath.Join(wd, "configs")
		if _, err := os.Stat(cfgDir); err == nil {
			v.AddConfigPath(cfgDir)
			break
		}
		wd = filepath.Dir(wd)
	}
	v.AddConfigPath("./configs")
	v.AddConfigPath(".")

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read app.yaml: %w", err)
	}

	// 环境配置覆盖（如 app.prod.yaml）
	if env != "" && env != "dev" {
		v.SetConfigName("app." + env)
		if err := v.MergeInConfig(); err != nil {
			if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
				return nil, fmt.Errorf("failed to merge app.%s.yaml: %w", env, err)
			}
		}
	}

	return v, nil
}

// unmarshalConfig 从 viper 实例反序列化并校验配置
func unmarshalConfig(v *viper.Viper) (*Config, error) {
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, err
	}

	// 敏感配置环境变量覆盖（不使用 JIMU_ 前缀）。只有配置里声明了对应段才覆盖：
	// 0 能力/无数据库项目不生成 db段，但 CI 或部署环境仍可能注入 DB_*；
	// 若照单全收，会把"没配置数据库"变成"半配置"，用全零池参数校验而失败。
	applyEnvOverrides(&cfg, v)

	if err := cfg.Validate(os.Getenv("APP_ENV")); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Watch 监听配置文件变更，变更后重新加载并校验配置，再调用 onChange 应用。
// 注意：仅在 onChange 中应用「运行时安全」的设置（如 log.level）；
// DB/Redis 连接池、监听端口等结构类变更需重启进程才会生效。
func Watch(onChange func(*Config) error) error {
	v, err := buildViper()
	if err != nil {
		return err
	}
	v.WatchConfig()
	v.OnConfigChange(func(e fsnotify.Event) {
		cfg, err := unmarshalConfig(v)
		if err != nil {
			log.Printf("config reload failed: %v", err)
			return
		}
		if err := onChange(cfg); err != nil {
			log.Printf("apply reloaded config failed: %v", err)
		}
	})
	return nil
}

// Dialect 返回用于 goose 迁移的方言名称
func (c DBConfig) Dialect() string {
	switch strings.ToLower(c.Driver) {
	case "postgres", "postgresql":
		return "postgres"
	case "mariadb", "mysql":
		return "mysql"
	default:
		return "mysql"
	}
}

// IsPostgres 是否 PostgreSQL
func (c DBConfig) IsPostgres() bool {
	return c.Dialect() == "postgres"
}

// applyEnvOverrides 应用**内核段**环境变量覆盖（简洁命名，无 JIMU_ 前缀）。
// 能力段的环境覆盖由各能力在自己的 ApplyDefaults 中处理（见 config.LoadSection）。
// 支持 _FILE 后缀从文件读取敏感值（Docker Secrets 兼容）
func applyEnvOverrides(cfg *Config, v *viper.Viper) {
	// 认证（JWT）相关覆盖由 auth 能力在自己的 ApplyDefaults 中处理（见 config.LoadSection）。
	// 数据库
	if v.InConfig("db") {
		if v := os.Getenv("DB_DRIVER"); v != "" {
			cfg.DB.Driver = v
		}
		if v := os.Getenv("DB_HOST"); v != "" {
			cfg.DB.Host = v
		}
		if v := os.Getenv("DB_PORT"); v != "" {
			if port, err := strconv.Atoi(v); err == nil {
				cfg.DB.Port = port
			}
		}
		if v := os.Getenv("DB_USER"); v != "" {
			cfg.DB.User = v
		}
		// 密码：优先 DB_PASSWORD_FILE，其次 DB_PASSWORD
		if v := GetEnvOrFile("DB_PASSWORD_FILE", "DB_PASSWORD"); v != "" {
			cfg.DB.Password = v
		}
		if v := os.Getenv("DB_NAME"); v != "" {
			cfg.DB.Database = v
		}
	}
	// Redis
	if v := os.Getenv("REDIS_ADDR"); v != "" {
		cfg.Redis.Addr = v
	}
	if v := GetEnvOrFile("REDIS_PASSWORD_FILE", "REDIS_PASSWORD"); v != "" {
		cfg.Redis.Password = v
	}
	if v := os.Getenv("REDIS_DB"); v != "" {
		if db, err := strconv.Atoi(v); err == nil {
			cfg.Redis.DB = db
		}
	}
	// Kafka（逗号分隔的 broker 列表）
	if v := os.Getenv("KAFKA_BROKERS"); v != "" {
		var brokers []string
		for _, broker := range strings.Split(v, ",") {
			if broker = strings.TrimSpace(broker); broker != "" {
				brokers = append(brokers, broker)
			}
		}
		if len(brokers) > 0 {
			cfg.Kafka.Brokers = brokers
		}
	}
	// RabbitMQ
	if v := os.Getenv("RABBITMQ_URL"); v != "" {
		cfg.RabbitMQ.URL = v
	}
	// S3 / MinIO
	if v := os.Getenv("S3_ENDPOINT"); v != "" {
		cfg.S3.Endpoint = v
	}
	if v := os.Getenv("S3_REGION"); v != "" {
		cfg.S3.Region = v
	}
	if v := os.Getenv("S3_BUCKET"); v != "" {
		cfg.S3.Bucket = v
	}
	if v := GetEnvOrFile("S3_ACCESS_KEY_FILE", "S3_ACCESS_KEY"); v != "" {
		cfg.S3.AccessKey = v
	}
	if v := GetEnvOrFile("S3_SECRET_KEY_FILE", "S3_SECRET_KEY"); v != "" {
		cfg.S3.SecretKey = v
	}
	if v := os.Getenv("S3_PATH_STYLE"); v != "" {
		if pathStyle, err := strconv.ParseBool(v); err == nil {
			cfg.S3.PathStyle = pathStyle
		}
	}
	// Management 端点监听地址（容器内需暴露给 Prometheus 抓取）
	if v := os.Getenv("MANAGEMENT_HOST"); v != "" {
		cfg.Management.Host = v
	}
	if v := os.Getenv("MANAGEMENT_PORT"); v != "" {
		if port, err := strconv.Atoi(v); err == nil {
			cfg.Management.Port = port
		}
	}
	// HTTP 监听端口（多实例/测试用）
	if v := os.Getenv("HTTP_PORT"); v != "" {
		if port, err := strconv.Atoi(v); err == nil {
			cfg.HTTP.Port = port
		}
	}
	// 字段级加密密钥
	if v := GetEnvOrFile("ENCRYPTION_KEY_FILE", "ENCRYPTION_KEY"); v != "" {
		cfg.Security.EncryptionKey = v
	}
	// OpenTelemetry（OpenObserve 接入；compose 场景通过环境变量覆盖端点/开关/凭据）
	if v := os.Getenv("OTEL_ENABLED"); v != "" {
		cfg.OTEL.Enabled = v == "true" || v == "1"
	}
	if v := os.Getenv("OTEL_ENDPOINT"); v != "" {
		cfg.OTEL.Endpoint = v
	}
	if v := GetEnvOrFile("OTEL_AUTH_PASSWORD_FILE", "OTEL_AUTH_PASSWORD"); v != "" {
		cfg.OTEL.AuthPassword = v
	} else if v := os.Getenv("ZO_ROOT_USER_PASSWORD"); v != "" {
		cfg.OTEL.AuthPassword = v
	}
	if v := os.Getenv("OTEL_AUTH_EMAIL"); v != "" {
		cfg.OTEL.AuthEmail = v
	} else if v := os.Getenv("ZO_ROOT_USER_EMAIL"); v != "" {
		cfg.OTEL.AuthEmail = v
	}
	if v := os.Getenv("OTEL_ORG_ID"); v != "" {
		cfg.OTEL.OrgID = v
	}
	if v := os.Getenv("OTEL_LOGS_STREAM_NAME"); v != "" {
		cfg.OTEL.LogsStreamName = v
	}
	if v := os.Getenv("OTEL_TRACES_STREAM_NAME"); v != "" {
		cfg.OTEL.TracesStreamName = v
	}
}

// GetEnvOrFile 优先从 _FILE 指向的文件读取，其次直接读取环境变量。
// 导出供能力段在自己的 ApplyDefaults 中应用同类覆盖（Docker Secrets 兼容）。
func GetEnvOrFile(fileKey, directKey string) string {
	// 优先从文件读取（Docker Secrets）
	if path := os.Getenv(fileKey); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			// 去除首尾空白（secret 文件通常有末尾换行符）
			return strings.TrimSpace(string(data))
		}
	}
	// 回退到直接环境变量
	return os.Getenv(directKey)
}

func contains(list []string, val string) bool {
	for _, v := range list {
		if v == val {
			return true
		}
	}
	return false
}
