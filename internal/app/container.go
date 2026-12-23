package app

import (
	"context"
	"errors"
	"slices"

	"jimu/internal/config"
	"jimu/internal/contract"
	"jimu/internal/platform/event"
	"jimu/internal/platform/logger"
)

// Container 只持有内核/基础设施件：能力件一律由各能力的 Wire 经装配上下文构造，
// 并经端口注册表互相消费（设计 §6.3）。此处不得再 import 任何能力包。
type Container struct {
	Config *config.Config
	// Sections 按 YAML 点分键解码能力配置段（能力配置由能力自身声明，设计 §8）
	Sections config.SectionDecoder
	// CapabilityConfigs 已按启用集解码并校验的能力配置段（P2.1 起，未启用的段不出现）
	CapabilityConfigs *CapabilityConfigs
	// Enabled 已启用能力名集合（含依赖闭包）
	Enabled map[string]bool
	// Capabilities 已解析启用集的能力描述符（含依赖闭包，按清单顺序）
	Capabilities []contract.Descriptor
	// DB 是 DB-enabled 构建的 *gorm.DB；未启用 DB 的构建恒为 nil。
	DB          any
	db          dbState
	Logger      *logger.Logger
	JobRegistry contract.JobRegistry
	Scheduler   contract.Scheduler
	EventBus    *event.EventBus
	HTTPClient  contract.HTTPClient
	Reporter    contract.Reporter
	DBCollector contract.MetricsCollector
	runtime     runtimeDeps
	// otel 持有 OTel 追踪/指标/日志出口。类型与构造由两个同名 build-tag 文件提供：
	// 启用 OTel 的构建引用 OTel SDK 与导出器，0 能力构建为空实现。
	otel otelState
	// redis/kafka/rabbitmq/s3 由各自的内核客户端文件在 init 阶段注册构造器；
	// 未启用对应基础服务时保持零值，不引入额外依赖。
	redis    optionalState
	kafka    optionalState
	rabbitmq optionalState
	s3       optionalState
}

func (c *Container) Start(context.Context) error { return nil }

// CollectMetrics 采集运行时指标；lean 构建没有指标组件，因而是 no-op。
func (c *Container) CollectMetrics() {
	if c.runtime.collectFn != nil {
		c.runtime.collectFn()
	}
}

// HasMetricsCollector 报告是否已连库因而需要采集 DB 指标。
func (c *Container) HasMetricsCollector() bool { return c.DBCollector != nil }

func (c *Container) Stop(ctx context.Context) error {
	var result error
	result = errors.Join(result, c.s3.close())
	result = errors.Join(result, c.rabbitmq.close())
	result = errors.Join(result, c.kafka.close())
	result = errors.Join(result, c.redis.close())
	result = errors.Join(result, c.db.close())
	result = errors.Join(result, c.otel.shutdown(ctx))
	if c.runtime.stopFn != nil {
		result = errors.Join(result, c.runtime.stopFn(ctx))
	}
	if c.Logger != nil {
		result = errors.Join(result, c.Logger.Sync())
	}
	return result
}

func NewContainer(cfg *config.Config, sections config.SectionDecoder, capCfgs *CapabilityConfigs, caps []contract.Descriptor, enabled map[string]bool, drivers map[string][]string, baseServices []contract.BaseService) (*Container, error) {
	// OpenObserve 日志通道：otel 启用时附加到 zap（初始化失败仅告警，不阻断启动）
	otel := otelStateFactory(cfg)
	log := logger.New(cfg.Log, otel.extraCores()...)

	requiredServices := requiredBaseServices(caps, drivers, baseServices)
	database, err := dbStateFactory(cfg, log, requiredServices)
	if err != nil {
		return nil, err
	}
	redis, err := redisStateFactory(cfg, log, requiredServices[contract.BaseServiceRedis])
	if err != nil {
		_ = database.close()
		return nil, err
	}
	kafka, err := kafkaStateFactory(cfg, log, requiredServices[contract.BaseServiceKafka])
	if err != nil {
		_ = redis.close()
		_ = database.close()
		return nil, err
	}
	rabbitmq, err := rabbitStateFactory(cfg, log, requiredServices[contract.BaseServiceRabbitMQ])
	if err != nil {
		_ = kafka.close()
		_ = redis.close()
		_ = database.close()
		return nil, err
	}
	s3, err := s3StateFactory(cfg, log, requiredServices[contract.BaseServiceS3])
	if err != nil {
		_ = rabbitmq.close()
		_ = kafka.close()
		_ = redis.close()
		_ = database.close()
		return nil, err
	}

	// Event Bus
	eventBus := event.New()

	runtimeDeps, err := runtimeDepsFactory(cfg, log, capCfgs, database, redis)
	if err != nil {
		_ = s3.close()
		_ = rabbitmq.close()
		_ = kafka.close()
		_ = redis.close()
		_ = database.close()
		return nil, err
	}

	return &Container{
		Config:            cfg,
		Sections:          sections,
		CapabilityConfigs: capCfgs,
		Enabled:           enabled,
		Capabilities:      caps,
		DB:                database.handle(),
		db:                database,
		redis:             redis,
		kafka:             kafka,
		rabbitmq:          rabbitmq,
		s3:                s3,
		Logger:            log,
		Reporter:          runtimeDeps.reporter,
		JobRegistry:       runtimeDeps.jobRegistry,
		Scheduler:         runtimeDeps.scheduler,
		EventBus:          eventBus,
		DBCollector:       runtimeDeps.collector,
		HTTPClient:        runtimeDeps.httpClient,
		runtime:           runtimeDeps,
		otel:              otel,
	}, nil
}

func requiredBaseServices(caps []contract.Descriptor, drivers map[string][]string, baseServices []contract.BaseService) map[contract.BaseService]bool {
	required := map[contract.BaseService]bool{}
	for _, service := range baseServices {
		required[service] = true
	}
	for _, capability := range caps {
		for _, service := range capability.BaseServices {
			required[service] = true
		}
		selected := drivers[capability.Name]
		for _, spec := range capability.DriverSpecs {
			if !slices.Contains(selected, spec.Name) {
				continue
			}
			for _, service := range spec.BaseServices {
				required[service] = true
			}
		}
	}
	return required
}

// RedisClient 返回 Redis 客户端；未启用 Redis 时为 nil。
func (c *Container) RedisClient() any { return c.redis.client }

// RedisLock 返回分布式锁；未启用 Redis 时为 nil。
func (c *Container) RedisLock() any { return c.redis.lock }

// KafkaClient 返回内核 Kafka 客户端；未启用 Kafka 时为 nil。
func (c *Container) KafkaClient() any { return c.kafka.client }

// RabbitMQClient 返回内核 RabbitMQ 客户端；未启用 RabbitMQ 时为 nil。
func (c *Container) RabbitMQClient() any { return c.rabbitmq.client }

// S3Client 返回内核 S3 客户端；未启用 S3 时为 nil。
func (c *Container) S3Client() any { return c.s3.client }

// HasRedis 报告容器是否持有 Redis 客户端（未启用 Redis 的构建恒为 false）。
func (c *Container) HasRedis() bool { return c.redis.hasClient() }

// HasKafka 报告容器是否持有 Kafka 客户端（未编译 Kafka 的构建恒为 false）。
func (c *Container) HasKafka() bool { return c.kafka.hasClient() }

// HasRabbitMQ 报告容器是否持有 RabbitMQ 客户端（未编译 RabbitMQ 的构建恒为 false）。
func (c *Container) HasRabbitMQ() bool { return c.rabbitmq.hasClient() }

// HasS3 报告容器是否持有 S3 客户端（未编译 S3 的构建恒为 false）。
func (c *Container) HasS3() bool { return c.s3.hasClient() }
