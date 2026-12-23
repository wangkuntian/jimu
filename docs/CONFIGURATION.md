# 配置

框架使用 Viper 加载 YAML，并允许环境变量覆盖。生成项目拥有自己的配置和依赖，不继承框架未选择的段。

## 加载顺序

优先级从高到低：

```text
环境变量 > configs/app.<APP_ENV>.yaml > configs/app.yaml
```

`APP_ENV` 为空或 `dev` 时使用 `configs/app.yaml`。敏感值支持 `_FILE` 后缀从文件读取，适用于 Docker Secrets：

```bash
DB_PASSWORD_FILE=/run/secrets/db_password
JWT_SECRET_FILE=/run/secrets/jwt_secret
ENCRYPTION_KEY_FILE=/run/secrets/encryption_key
```

正常启动不读取项目根 `.env`；Compose 使用 `--env-file /dev/null`。

## 核心配置

事实源和完整默认值见 [`configs/app.yaml`](../configs/app.yaml)、[`configs/app.prod.yaml`](../configs/app.prod.yaml) 以及 [`internal/config`](../internal/config)。配置段归属和加载规则见[配置与数据生命周期](design/configuration-and-data-lifecycle.md)。

| 段 | 代表键 | 说明 |
|---|---|---|
| HTTP | `http.host`、`http.port`、`http.mode`、`http.max_body_bytes` | 监听地址、Gin 模式、请求体上限；TLS 在 `http.tls` |
| Management | `management.host`、`management.port` | `/livez`、`/readyz`、`/metrics`、`/capabilities` |
| Log | `log.level`、`log.format`、`log.output` | `console` / `json`，生产建议 `json` + `info` |
| Database | `db.driver`、`db.host`、`db.port`、`db.user`、`db.password` | MySQL / MariaDB / PostgreSQL；只读副本在 `db.read_hosts` |
| Redis | `redis.mode`、`redis.addr`、`redis.password`、`redis.db` | `single` / `sentinel` / `cluster` |
| Auth | `auth.jwt_secret`、`auth.access_expire_min`、`auth.refresh_expire_day` | JWT 密钥和会话有效期；生产必须通过 Secret 注入 |
| Tenant | `tenant.provisioning.enabled`、`tenant.provisioning.roles` | 可选开通式注册和租户角色模板 |
| Security | `security.encryption_key`、`security.csrf_secret`、`security.ip_allowlist` | 字段加密、CSRF、IP 白名单和安全 Headers |
| Kafka | `kafka.brokers` | 内核 Kafka 客户端 `KAFKA_BROKERS`，`queue:kafka` 等驱动消费注入客户端 |
| RabbitMQ | `rabbitmq.url` | 内核 RabbitMQ 连接串 `RABBITMQ_URL`，`queue:rabbitmq` 等驱动消费注入客户端 |
| S3 | `s3.endpoint`、`s3.region`、`s3.bucket`、`s3.access_key`、`s3.secret_key`、`s3.path_style` | 内核 S3/MinIO/OSS 兼容客户端，可由 `S3_*` 环境变量覆盖；`storage:s3` 等驱动消费注入客户端 |
| Queue | `queue.type`、`queue.retry.*`、topic/queue 语义字段 | `redis` / `kafka` / `rabbitmq` 队列；连接字段在顶层 `redis`/`kafka`/`rabbitmq` 段 |
| Storage | `storage.type`、本地驱动器 `base_dir`/`base_url` | `local` / `s3` / `oss` / `minio`；S3 连接字段在顶层 `s3` 段 |
| Observability | `otel.enabled`、`otel.endpoint`、`otel.metrics_enabled` | OpenTelemetry OTLP tracing / metrics / logs |
| Capabilities | `capabilities.enabled` | 留空表示启用当前 profile 的全部受门控能力 |

## 预设差异

- `minimal`：默认 0 能力、无基础服务；只读取 HTTP、Management、Log 等内核段，不读取数据库、Redis、Kafka、RabbitMQ 或 S3 配置，启动不依赖外部服务。显式 `--services=db:mysql,redis` 等会选择真实内核客户端、顶层配置段、空迁移 catalog 与对应部署资产。
- `auth`：`user` + `access` + `auth`，有效基础服务为 `db`（默认 mysql 方言）+ `redis`；默认生成 Compose，`make up`/`make seed` 会生成本地 secrets、执行迁移与 seed。`--preset=auth --with=mfa` 可叠加能力；预设未隐含的额外 `--services`（auth 已隐含 redis，`--services=redis` 仍匹配）或 `--db=postgres` 会偏离预设支持键并标记 `experimental`。
- `full`：全部 24 个能力，有效基础服务含 `db`、`redis`、`kafka`、`rabbitmq`、`s3`；AWS SDK 只出现在 `internal/platform/s3client` 与 `storage` 适配层。

生成项目的配置键和默认值以其仓库内 `configs/app.yaml` 为准；不要从框架全量配置复制未选择的段。旧 schema 项目的 `queue.kafka.brokers`、`queue.rabbitmq.url` 与 `storage.{endpoint,region,bucket,access_key,secret_key,path_style}` 会由 `jimu check`/`upgrade` 以 `legacy_config_key` warning 提示改用顶层 `kafka.*`/`rabbitmq.*`/`s3.*`，不会自动改写。


`APP_ENV` 会优先选择 `configs/app.<env>.yaml`；生成项目默认只有 `configs/app.yaml`，因此生产覆盖应通过环境变量或自行新增 `configs/app.prod.yaml`。`http.allowed_origins` 出现 `*` 时生成项目启动失败。

## 安全配置

生成项目生产上线前至少检查：

- `auth.jwt_secret` 通过 `JWT_SECRET` 或 Secret 文件注入，不使用默认值。
- 设置明确的 `http.allowed_origins`，不要保留 wildcard。
- 由反向代理终止 TLS，并把 `http.trusted_proxies` 设为实际代理 IP/CIDR。
- 在反向代理或网关设置限流；生成模板不读取 `server.rate_limit_*`。
- 管理端口只对内网/探针开放；`management.enable_pprof` 保持关闭。
- 使用 `configs/app.yaml` 中存在的键；`security.ip_allowlist`、字段加密等是框架完整服务的配置，不在 `minimal` 生成模板中，需先选择对应能力/配置段。

更完整的生产入口见[生产上线](PRODUCTION.md)、三个预设的检查清单和[安全策略](SECURITY.md)。
