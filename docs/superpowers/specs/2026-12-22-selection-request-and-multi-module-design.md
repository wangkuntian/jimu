# 组合请求模型与同仓多模块设计

> 状态：草案（待确认）
> 日期：2026-12-22
> 范围：`jimu new` 的选择模型（能力/驱动、基础服务、生成选项）、Mount 语义修复、probe 告警修复、manifest v5 与升级/支持级别重放，以及框架仓同仓多 Go module 拆分
> 关联问题：`docs/issues/2026-12-22-db-redis-scaffold-requires-apikey.md`

## 1. 背景与问题

当前 `jimu new` 由几组历史叠加的选择器驱动：`--profile` 与 `--with` 互斥、`--db` 只选方言不决定是否包含数据库、基础运行时服务只能由能力的 `RuntimeServices` 反推。真实项目（`docs/issues/2026-12-22-db-redis-scaffold-requires-apikey.md`）已经暴露了这套模型的直接后果：

- 只要 MySQL/Redis/迁移底座、不要业务能力的存量迁移项目，只能借 `apikey` 生成再手删；`--profile=minimal` 生成的是空壳适配文件。
- `--with=cache:redis,storage:local` 被 preflight 的 `middleware_provider_missing` 拦截，因为 `cache`/`storage` 等无 HTTP 路由的能力声明了 `Mount: MountProtected`。
- `jimu new` 的 probe 在统计路由时用零值容器执行 `cache.Wire`，打印“未编译 Redis、降级 memory”的假告警。
- `--db=postgres` 没有持久化进 manifest（`selection` 无 db 字段），升级重放时方言无法可靠恢复；同时内部运行时服务常量仍叫 `RuntimeServiceMySQL`，postgres 项目语义上是“DB 服务”却记为 mysql。
- 框架仓是单 Go module：`go test ./...` 同时包含 runtime、24 个能力和 55 个 generator 测试文件（generator 用例单条 12–22s，race 分片各约 121s）；改一处生成器也要等整仓测试。

同时，之前讨论确认了若干约束与取舍：

- 不把基础服务做成伪能力（`--with=db:mysql` 这类语法若进入 Descriptor/catalog，会污染能力模型、`capabilities.enabled`、门禁和文档）。
- 不单独增加 `--cache` 开关；cache 的能力/驱动语义保持在能力层。
- 生成项目继续是单一 Go module，由用户拥有；多 module 只发生在框架仓内部。

## 2. 意图与成功标准

### 2.1 意图

用**一个请求模型**表达生成输入：

1. 要哪些**能力**（及驱动）——功能代码、端口、路由、迁移；
2. 要哪些**基础服务**——内核级外部依赖（DB 方言、Redis、Kafka、RabbitMQ、S3），可与能力无关；
3. 生成/裁剪/部署选项。

`--preset` 只是展开默认能力 + 驱动 + 隐含服务 + 生成默认值的命名宏；`--with` 可以叠加/覆盖；支持级别由最终请求是否匹配已登记条目决定。框架仓同时拆成运行时刻/模板源模块与工具/CLI 模块，让根模块测试不再运行 generator/CLI 测试。

### 2.2 成功标准

- 存量迁移场景可直接生成：`jimu new app --services=db:mysql,redis --deploy=compose` 生成真实 MySQL/Redis 客户端、goose 迁移运行器、`db`/`redis` 配置段、Compose 与备份资产，0 业务能力、0 业务表/路由。
- `jimu new app --with=cache:redis,storage:local --services=db:mysql` 通过 preflight 并生成真实 Redis 客户端；无需 `apikey`/`auth` 作为 middleware provider。
- `jimu new app --services=kafka,rabbitmq`（0 能力）生成内核 Kafka/RabbitMQ 客户端、配置段与 Compose 资产；`queue:kafka`/`queue:rabbitmq` 驱动复用注入的内核客户端，不再自带 brokers/url 连接配置。
- `jimu new app --services=s3`（0 能力）生成内核 S3 客户端、`s3` 配置与 Compose MinIO 资产；`--with=storage:s3` 自动要求 `s3` 基础服务并复用内核客户端提供 Storage 端口。
- 任意生成项目（包括 0 能力底座）带一个用户自有 `internal/business/` seed 和 `Extension: business.Register` hook：用户不改生成器管理文件即可挂自定义 JWT 中间件与业务路由；`jimu upgrade` 保留用户修改与新增文件；用户扩展不进入 catalog/`capabilities.enabled`/权限点/迁移。
- `--with=cache:redis` 与 `--services=redis` 语义可区分：前者提供 `Cache` 端口并隐含 Redis 服务，后者只编译/连接 Redis 客户端；`--with=cache:memory --services=redis` 合法。
- `jimu new app --preset=auth --with=mfa` 合法；最终能力/驱动/服务集合精确匹配已登记条目时获得其 support，否则为 `experimental`。
- manifest schema v5 持久化完整生效请求；`jimu upgrade`、`jimu check`、`jimu capability add` 从生效请求重放，不依赖“template 或 --with 二选一”，且 postgres 方言可保留。
- 无 HTTP 路由的能力声明 `MountNone`；preflight 只在存在真正受保护路由时要求 provider；probe 不输出能力降级告警。
- 同仓拆分后，根模块 `go test ./...` 不再运行 generator/CLI/tools 测试；`make check` 覆盖全部模块；生成产物与拆分前逐字节等价（除本次选择模型改动外）。
- 原有 `minimal`/`auth`/`full` 默认生成预算与支持级别不退化。

### 2.3 非目标

- 不做运行时插件/动态加载，不把能力拆成独立 Go module（本次只拆工具/CLI 与运行时模块，理由见 §6.4）。
- 不把短信/邮件等外部 SaaS API 纳入内核基础服务（它们仍由对应能力 provider 配置管理）；S3/OSS/MinIO 走统一 S3 协议，纳入内核 `s3` 基础服务。
- 不把基础服务做成能力，不新增 `--cache` flag。
- 不重写 `*_empty.go`/build tag 变体机制；只按本设计补齐五个基础服务（db/redis/kafka/rabbitmq/s3）与 Mount/probe 语义。
- 不增加新的 certified 官方预设；后续可把“DB/Redis 底座”等组合登记到支持注册表，不需要新模式。
- 不在本次扩展 heavy deps 归属门禁、生成器空适配合成或门禁快检分层（作为后续独立切片）。
- 不改变生成项目的用户所有权、manifest 事务或数据库存量迁移边界。

### 2.4 反目标

- 为了支持底座而让能力列表里出现 `db`/`redis` 伪能力，或让 `capabilities.enabled` 能关掉内核基础设施。
- 让 `--with=cache:redis` 与 `--services=redis` 成为互相覆盖的同一开关。
- 让 `jimu upgrade` 因用户增加了能力/服务而失去可重放路径。
- 不通过简单排除测试文件来“加快”根模块测试；根模块必须仍能独立构建完整服务与全部能力测试（能力测试仍在根模块，见 §6.4）。
- 不提供用户自定义能力（Descriptor/catalog/权限点/迁移）的自动生成与管理命令；`internal/business` 只提供自管路由/中间件/基础设施访问的自有扩展入口。

## 3. 不变量与约束

- `validity` 与 `support` 仍正交：合法组合不等于官方支持。
- 只有 `capabilities.enabled` 影响运行时能力筛选；基础服务不可被它过滤。
- 基础服务不是 Descriptor/catalog 条目，不进入 `requested`/`resolved` 能力列表。
- 实际运行时服务 = 显式服务 ∪ 已选能力/驱动声明的服务；任何能力需求不可被显式选择降级掉。
- `db` 方言只存在一个：显式 `db:mysql` 或 `db:postgres`，未显式时默认 `mysql`；不能同时出现两个 db 方言。
- 生成项目永远是单 Go module；框架仓内部多 module 不进入生成项目（嵌套 `go.mod`/`go.sum` 不复制）。
- 根模块不得 import `jimu/tools/...`；依赖方向只能是 `jimu/tools → jimu`。
- 所有写盘入口（`new`/`upgrade`/`capability add`）继续写前 fail-closed，诊断顺序稳定。
- schema v2/v3/v4 只读兼容，writer 只写 v5；v4 之前非法/退役模板行为保持不变。

## 4. 选择模型设计

### 4.1 三层正交模型

| 维度 | CLI 入口 | 内容 | 产物 |
|---|---|---|---|
| 能力（capabilities） | `--preset` / `--with` / `capability add` | 功能模块、端口、路由、迁移、驱动 | `internal/capabilities/<name>`、catalog、profile assembly |
| 基础服务（services） | `--services` | 内核外部依赖：`db`（方言 `mysql|postgres`）、`redis`、`kafka`、`rabbitmq`、`s3` | 五个内核客户端、配置段、goose 迁移运行器、Compose/K8s/备份资产 |
| 生成选项（generation） | `--deploy` / `--runtime` / `--cli` / `--tests` / `--tools` | 部署面、内核等级、CLI 形态、测试/工具裁剪 | 产物裁剪与部署清单 |

`--profile` 是 `--preset` 的兼容别名；`--db` 是 `--services=db:<dialect>` 的兼容别名（见 §4.6）。

### 4.2 Preset 作为宏与 `--with` 叠加

Preset 展开为完整默认请求：

| Preset | 能力 | 驱动 | 生成默认 |
|---|---|---|---|
| `minimal` | 无 | 无 | `deploy=none`、`cli=direct`、`tools=auto`、`tests=runtime` |
| `auth` | `user,access,auth` | `auth:[redis]` | `deploy=compose`、`cli=both`、`tools=all`、`tests=runtime` |
| `full` | 全部 24 能力 | 完整驱动集（由框架 full 形态派生） | `deploy=all`、`cli=both`、`tools=all`、`tests=runtime` |

规则：

- 默认选择器：未给 `--preset` 且未给 `--with` 时等价 `--preset=minimal`。
- `--preset` 与 `--with` 不再互斥。`--with` 在 preset 展开后的能力集上叠加：
  - 能力不在基线：加入；带 `:driver` 时驱动为该驱动，不带时取该能力默认驱动（保持现有“首个声明驱动”规则）。
  - 能力已在基线：不带 `:driver` 不改基线驱动；带 `:driver` 时用该驱动替换该能力驱动集。
  - `--with` 内同一能力重复出现：报错（避免不确定）。
  - 未指定 `--preset` 但给了 `--with`：沿用现有 `--with` 专家默认（`deploy=all`、`cli=both`、`tools=all`、`tests=runtime`），保持行为兼容。
  - 只有 `--services`、没有 `--preset`/`--with`：按 `minimal` 的生成默认（不部署、direct CLI、tools auto）。
- 运行时默认：若最终能力集非空则默认 `standard`；若为空且未选 observability 部署则默认 `lean`。显式 `--runtime=lean` 与能力或 observability 同时出现仍报错（保持现有错误语义）。
- `--shape`：显式值优先；否则有 `--preset` 时为 preset 名，否则为 `app`。继续校验保留名/标识符；`--shape` 可与 `--preset` 一起使用。
- Manifest 的 `selection.template`/`template_version` 只在最终请求精确匹配官方预设时填写；有额外 `--with` 能力/驱动覆盖或服务变更时不写 template（避免把 experimental 组合伪装成模板），由 `composition` + `selection.services` + `generation` 重放。
- 支持级别按“最终能力集合 + 驱动集合 + 服务集合（含 db 方言）”匹配注册表（现有官方预设和 template matrix）：
  - 精确匹配 `minimal`/`auth`/`full` 默认请求 → 对应 `certified`/`validated`；
  - 其他组合 → `experimental`（除非后续登记进 matrix）；
  - `generation` 选项不参与 support 匹配（与现状一致：auth + `--deploy=compose,observability` 仍为 certified）；
  - 匹配键定义为：`resolved` 能力集合（排序，不含迁移/编译携带、不进装配集的 copy-only 能力）＋ 每个能力的最终驱动集合（排序）＋ 有效基础服务集合（排序）＋ 有效 db 方言（显式 `db:<dialect>`，否则默认 `mysql`）；`generation` 选项不参与。
  - 匹配按集合比较，不受选择器写法与“显式/隐含”来源影响（例如 `--with=user,access,auth` 若驱动/服务/方言与 auth 默认一致，视为匹配 auth；`--preset=auth --services=redis` 或 `--preset=auth --db=mysql` 与默认有效键相同，仍匹配 auth；`--preset=auth --services=db:postgres` 方言不同，降为 experimental）。
  - `selection.template`/`template_version` 使用同一匹配键：匹配官方模板条目时填写（即使来自 `--with` 等价集合），否则为空；退役模板只影响旧 manifest 的显式退役名判断。

### 4.3 基础服务

服务规格使用 `name` 或 `name:variant`：

| 规格 | 语义 |
|---|---|
| `db` / `db:mysql` | 编译 MySQL 方言 + 连接 DB；`db` 等价 `db:mysql` |
| `db:postgres` | 编译 PostgreSQL 方言 + 连接 DB；同步 `search` 方言驱动（沿用现有 `applyDBDriverToSearch`） |
| `redis` | 编译 `go-redis` 客户端并连接 Redis |
| `kafka` | 编译内核 Kafka 客户端（`kafka-go`）并连接 broker |
| `rabbitmq` | 编译内核 RabbitMQ 客户端（`amqp091-go`）并连接 broker |

**契约：统一为 `BaseService`**

```go
// 内核拥有连接器和生命周期，可独立于任何能力被 --services 选中的基础服务。
type BaseService string

const (
    BaseServiceDatabase BaseService = "db"    // 旧 RuntimeServiceMySQL
    BaseServiceRedis    BaseService = "redis"
    BaseServiceKafka    BaseService = "kafka"
    BaseServiceRabbitMQ BaseService = "rabbitmq"
    BaseServiceS3       BaseService = "s3"
)
```

- `contract.RuntimeService` 删除；`contract.Descriptor.RuntimeServices` → `BaseServices []BaseService`（能力自身运行所需的基础服务），`contract.DriverSpec.RuntimeServices` → `BaseServices []BaseService`。
- 驱动声明：`auth:redis`/`cache:redis`/`queue:redis` → `BaseServiceRedis`；`queue:kafka` → `BaseServiceKafka`；`queue:rabbitmq` → `BaseServiceRabbitMQ`；`storage:s3` → `BaseServiceS3`；DB 相关能力/驱动 → `BaseServiceDatabase`。
- 之前拆出的 `ExternalDependency`/`ExternalDependencies` 在 Kafka/RabbitMQ 升级为内核基础服务后没有任何成员，按简单优先不保留空类型/空字段；未来若出现由能力驱动自持连接器、内核不提供客户端的外部依赖，再单独引入第二类型，不复用 BaseService。
- `internal/capability/resolve.go` 的 `validRuntimeService` 改为 `validBaseService`（`db`/`redis`/`kafka`/`rabbitmq`/`s3`），`deepCopyDescriptor` 按新字段复制；旧类型/常量删除后所有调用点由编译错误逐一迁移。

**服务注册表**：

| 服务 | 契约类型 | 连接器/客户端归属 | 配置段 | 生成部署资产 |
|---|---|---|---|---|
| `db`（mysql/postgres） | `BaseService` | 内核：`internal/platform/db` + `app/container_db.go` | `db` | Compose/K8s/备份 |
| `redis` | `BaseService` | 内核：`internal/platform/redisclient` + `app/container_redis.go` | `redis` | Compose/K8s |
| `kafka` | `BaseService` | 内核：`internal/platform/kafkaclient` + `app/container_kafka.go` | `kafka` | Compose（KRaft）/K8s/Helm 配置 |
| `rabbitmq` | `BaseService` | 内核：`internal/platform/rabbitmqclient` + `app/container_rabbitmq.go` | `rabbitmq` | Compose（management）/K8s/Helm 配置 |
| `s3` | `BaseService` | 内核：`internal/platform/s3client` + `app/container_s3.go`（统一 S3/MinIO/OSS 协议） | `s3` | Compose（MinIO+建桶）/K8s/Helm 配置 |

规则：

- 服务注册表（生成器侧，例如 `frameworkmanifest/services.go`）是单一事实源，登记合法 `BaseService`、db 方言变体、配置段、部署资产与归属；`--services` 校验、preflight 配置段映射（`db→db`、`redis→redis`、`kafka→kafka`、`rabbitmq→rabbitmq`、`s3→s3`）、资产/Compose 判断都查注册表，不再散落硬编码。
- `--services` 是逗号分隔的 **`BaseService` 规格集合**（`name` 或 `name:variant`），规范化排序去重后持久化到 `selection.services`（如 `["db:postgres","redis","kafka","s3"]`）；未知规格、重复 db 方言、空元素报错并列出合法值；`--services=`（空）等价不选。
- `--services` 接受全部 `BaseService`：`db`（`mysql` 默认 / `postgres`）、`redis`、`kafka`、`rabbitmq`、`s3`。
- 有效基础服务 = 显式基础服务 ∪ 能力 `BaseServices` ∪ 所选驱动 `BaseServices`，抽象服务名（`db`、`redis`、`kafka`、`rabbitmq`、`s3`）排序去重写入 `composition.base_services`；`selection.services` 只记录显式基础服务（含 db 方言），能力/驱动隐含的基础服务不写入；db 方言由 `selection.services` 的显式 `db:<dialect>` 决定，否则默认 `mysql`。
- 扩展规则：新服务要成为 `BaseService`，必须由内核提供连接器/生命周期/配置段/生成接线/部署资产，并在契约中登记；不新增“只有名字没有接线”的假底座。
- 服务不进入 capability 解析：不参与 `requested`/`resolved`/`auto_added`，不触发 `capabilities.enabled`、不要求 middleware provider。`--with` 只接受能力名；`db`/`redis`/`kafka`/`rabbitmq`/`s3` 写进 `--with` 报 unknown capability，并提示基础服务用 `--services`（需要队列/存储端口语义时用 `queue:kafka`/`queue:rabbitmq`、`storage:s3`）。
- 生成行为按有效基础服务集合决定，而不是按“是否有能力/`len(copy)==0`”：
  - `db` 存在：生成 `db`/`id`/`ratelimit`（Redis 也在时）配置段、真实 `container_db.go`/`container_mysql_store.go`、平台 db 包与所选方言、`cmd/cli` 的 migrate/seed/adopt 命令、`activecaps.go`、空迁移 catalog（0 能力也能 migrate/status）、Compose/K8s/Helm 的 DB 与备份资产、`init-secrets.sh`。
  - `redis` 存在：生成 `redis` 配置段、真实 `bootstrap_redis.go`/`container_redis.go`/`context_redis.go` 与 `redisclient`；不再用“0 能力”启发式决定 Redis 空实现。
  - `kafka` 存在：生成 `kafka` 配置段、真实 `container_kafka.go`/`bootstrap_kafka.go`/`context_kafka.go` 与 `internal/platform/kafkaclient`；Compose 增加 Kafka（KRaft）服务与 `KAFKA_BROKERS` 环境变量，K8s/Helm 渲染外部 broker 连接配置。
  - `rabbitmq` 存在：生成 `rabbitmq` 配置段、真实 `container_rabbitmq.go`/`bootstrap_rabbitmq.go`/`context_rabbitmq.go` 与 `internal/platform/rabbitmqclient`；Compose 增加 RabbitMQ（management）服务与 `RABBITMQ_URL` 环境变量，K8s/Helm 渲染外部 broker 连接配置。
  - `s3` 存在：生成 `s3` 配置段、真实 `container_s3.go`/`bootstrap_s3.go`/`context_s3.go` 与 `internal/platform/s3client`；Compose 增加 MinIO 服务（+ 建桶 init 服务）与 `S3_*` 环境变量，K8s/Helm 渲染外部 S3 endpoint/bucket 配置。
  - 服务不存在时按现有 build tag/生成器变体机制保留空实现（`jimu_nokafka`/`jimu_norabbitmq`/`jimu_nos3` 空变体）；全部不存在时保持现有 `minimal` 产物（空实现、无 db/redis/kafka/rabbitmq/s3 配置、`cli_main_nodb`）。Kafka/RabbitMQ/S3 服务不生成能力表/路由/迁移（那是 `queue`/`storage` 能力的职责）。
- 运行时接线：
  - `assembly.Assembly` 新增 `BaseServices []contract.BaseService`（抽象基础服务名，生成期写入 profile 模板）；
  - `app.NewContainer` / `requiredBaseServices` 合并 `Assembly.BaseServices` 与能力/驱动 `BaseServices`，创建 db/redis/kafka/rabbitmq/s3 状态并在 `Stop` 关闭；`/readyz` 纳入就绪检查；
  - 生成项目的 `internal/profiles/<shape>/assembly.go` 模板渲染该字段；运行时 `capabilities.enabled` 无法移除基础服务。
  - `deploy` 的 compose/k8s/helm/backup 渲染由有效基础服务驱动（`HasMySQL`/`HasRedis`/`HasKafka`/`HasRabbitMQ`/`HasS3`/`includeBackup` 等函数改读有效基础服务）。

**内核 Kafka/RabbitMQ/S3 客户端**（把 Kafka/RabbitMQ/S3 从能力驱动私有实现提升为内核基础服务）：

- 配置：
  - `internal/config.KafkaConfig`：`brokers []string`（`mapstructure:"brokers"`，必填）；`internal/config.RabbitMQConfig`：`url string`（`mapstructure:"url"`，必填，含 vhost/凭据）；`internal/config.S3Config`：`endpoint`/`region`/`bucket`/`access_key`/`secret_key`/`path_style`（bucket 必填）；挂到 `config.Config` 的 `kafka`/`rabbitmq`/`s3` 字段。
  - `configs/app.yaml` / `configs/app.prod.yaml` 模板增加 `kafka:`/`rabbitmq:`/`s3:` 段；环境变量覆盖 `KAFKA_BROKERS`、`RABBITMQ_URL`、`S3_ENDPOINT`/`S3_REGION`/`S3_BUCKET`/`S3_ACCESS_KEY`/`S3_SECRET_KEY`/`S3_PATH_STYLE`；生成器按有效基础服务裁剪/保留；校验在基础服务启用时要求必填。
- `internal/platform/kafkaclient`（封装 `segmentio/kafka-go`）：
  - `ConnectWithRetry(cfg config.KafkaConfig, log *logger.Logger) (*Client, error)`；
  - `Client.NewWriter(topic string)`（沿用现有 queue 语义：`kafka.TCP(brokers)`、`Hash` balancer、`RequireAll`）、`Client.NewReader(topic, groupID string)`（沿用现有 min/max bytes、手动 `FetchMessage`/`CommitMessages` 供 at-least-once）、`Ping(ctx)`（broker/metadata 健康检查）、`Close()`（关闭并回收通过本 Client 创建的 writer/reader）；
  - `queue/kafka` 驱动改为消费注入的内核 Client，不再自行解析 brokers 或直接构造连接。
- `internal/platform/rabbitmqclient`（封装 `rabbitmq/amqp091-go`）：
  - `ConnectWithRetry(cfg config.RabbitMQConfig, log *logger.Logger) (*Client, error)`；
  - `Client.Channel()`（打开并跟踪 channel，供驱动声明队列/交换机/消费）、`Ping(ctx)`（连接/临时 channel 健康检查）、`Close()`（关闭所有跟踪 channel 与 connection）；
  - `queue/rabbitmq` 驱动改为消费注入的内核 Client；队列声明、交换机、消费循环/reconnect 语义保留在驱动内。
- `internal/platform/s3client`（封装 `aws-sdk-go-v2/service/s3`，统一 S3/MinIO/OSS 兼容协议）：
  - `ConnectWithRetry(cfg config.S3Config, log *logger.Logger) (*Client, error)`；配置 endpoint/region/静态凭证/path-style（AWS S3 默认虚拟主机风格；MinIO/OSS 通过 endpoint + `path_style=true` 兼容）；
  - `Client` 暴露对象操作能力（至少覆盖现有 `Storage` 端口所需的 Put/Get/Delete/Head/PresignURL/PresignedUpload，以及业务直接调用所需的 client/访问器），`Ping(ctx)`（HeadBucket/元数据健康检查）、`Close()`（回收连接）；
  - `storage:s3` 驱动改为消费注入的内核 Client，保留 `storage.Storage` 端口实现（Upload/Download/Delete/Exists/Size/URL/PresignedURL/PresignedUploadURL），不再自行加载 AWS config/凭证；`storage` 的 `minio`/`oss` 类型仍由同一 S3 驱动包提供（`storage.type` 选择端口构造语义），连接统一来自内核 `s3` 服务；模板默认 MinIO/OSS 使用 `path_style: true`；
  - 业务代码可直接经 `Context.S3()` 使用 S3 客户端，不要求启用 `storage` 能力。
- 容器与装配：
  - `internal/app` 增加 `container_kafka.go`/`container_kafka_empty.go`、`container_rabbitmq.go`/`container_rabbitmq_empty.go`、`container_s3.go`/`container_s3_empty.go`、`bootstrap_kafka.go`/`bootstrap_kafka_empty.go`、`bootstrap_rabbitmq.go`/`bootstrap_rabbitmq_empty.go`、`bootstrap_s3.go`/`bootstrap_s3_empty.go`，build tag `!jimu_nokafka`/`jimu_nokafka`、`!jimu_norabbitmq`/`jimu_norabbitmq`、`!jimu_nos3`/`jimu_nos3`（与 Redis 现有变体机制一致，由生成器按有效基础服务去 tag/裁剪）；
  - `internal/assembly` 增加 `context_kafka.go`/`context_kafka_empty.go`、`context_rabbitmq.go`/`context_rabbitmq_empty.go`、`context_s3.go`/`context_s3_empty.go`，暴露 `Context.Kafka()` / `Context.RabbitMQ()` / `Context.S3()`；空构建返回 `any`（nil），避免把重依赖带进无服务项目；
  - `Container.Stop` 关闭客户端；`/readyz` 增加连通性检查（仅服务启用时）。
- `queue` 能力适配：
  - `Descriptor.BaseServices` 仍为 `[db]`；`DriverSpecs` 的 `redis`/`kafka`/`rabbitmq` 分别声明 `BaseServiceRedis`/`BaseServiceKafka`/`BaseServiceRabbitMQ`（因此 `--with=queue:kafka` 自动要求 outbox 表所在的 db 与 kafka 基础服务）；
  - `queue.Config` 去掉连接字段：`KafkaConfig` 只保留 `topic`/`group_id`/`max_retry`；`RabbitMQConfig` 只保留 `queue`/`exchange`；新增装配注入字段 `Redis redistore.Client`、`Kafka *kafkaclient.Client`、`RabbitMQ *rabbitmqclient.Client`（`mapstructure:"-"`），由 `queue.Wire` 从 `ctx` 注入；
  - `queue.Wire` 不再从配置构造 brokers/url；驱动缺失对应客户端（理论上生成期已保证）时 fail-closed 报错；
  - preflight `runtimeServiceSection` 映射改为 `db→db`、`redis→redis`、`kafka→kafka`、`rabbitmq→rabbitmq`；`queue` 能力自身配置段仍由 `queue` 声明。
- `storage` 能力适配：
  - `Descriptor` 仍为非 catalog、`MountNone`、无路由/无迁移、提供 `Storage` 端口；`Drivers` 保持 `local`/`s3`；
  - `DriverSpecs`：`local` 不声明基础服务；`s3` 声明 `BaseServiceS3`（`--with=storage:s3` 自动要求 `s3` 基础服务；`--with=storage:local` 不要求）；
  - `storage.Config` 只保留 `type`（local/s3/minio/oss 仍由同一驱动包注册的三种 S3 兼容工厂提供）、本地 `base_dir`/`base_url`；S3 连接字段（`endpoint`/`region`/`bucket`/`access_key`/`secret_key`/`path_style`）迁到顶层 `s3` 段；S3 驱动从 `storage.Wire` 注入的内核 `ctx.S3()` 构造存储实现；
  - `--services=s3` 不生成 `storage` 端口/`uploadsec` 等能力代码；`--with=uploadsec,storage:s3` 仍经 `Storage` 端口消费内核 S3 客户端。
- 配置迁移：
  - 新生成项目的 broker/对象存储连接配置在顶层 `kafka`/`rabbitmq`/`s3` 段；`queue.kafka.brokers`、`queue.rabbitmq.url`、`storage.endpoint/region/bucket/access_key/secret_key/path_style` 废弃；
  - 既有 v4 项目升级时 `jimu check`/`upgrade` 检测旧键并给出迁移诊断，不静默改写用户配置文件；release note 记录迁移说明。
- 支持级别：给官方预设额外加基础服务（如 `--preset=minimal --services=db:mysql` 或 `--services=kafka`/`--services=s3`）不匹配预设默认请求，结果为 `experimental`；`full` 预设因带 `storage:s3`，其默认有效基础服务变为 `db`/`redis`/`kafka`/`rabbitmq`/`s3`（注册表与预算同步）。manifest 仍可升级/检查；后续可在支持注册表登记底座组合获得正式级别。

### 4.4 MountNone、preflight 与 probe

- `contract.MountPoint` 新增 `MountNone MountPoint = "none"`；`Normalized()` 对显式 `MountNone` 返回自身，空值和未知值仍回退 `MountProtected`（保留 fail-closed 安全默认）。
- 无 HTTP 路由、`Wire` 返回 `nil` module 的 9 个能力改声明 `Mount: MountNone`：`breach`、`cache`、`encryption`、`grpc`、`notification`、`outbox`、`search`、`storage`、`ws`。
- `tools/generator/preflight/preflight.go` 的 `middlewareDiagnostics` 只对 `Normalized() == MountProtected` 的能力要求 provider；`MountNone` 不触发。运行时 `internal/app/bootstrap.go` 只对非 nil module 校验，行为保持不变；`MountNone` 的 module 不挂受保护组。
- 声明真实性门禁：`make check-capabilities` 校验 `MountNone` 能力不得实现 `RegisterHTTP`（`contract.Module` 的路由方法），有 `RegisterHTTP` 的能力不得声明 `MountNone`；防止声明与实现再次漂移。
- probe 静默：`assembly.ProbeAssemblyAt`/`probeWires` 使用无输出 logger（新增或复用 nop logger），抑制 `cache.Wire`/`auth.Wire` 等运行时降级告警；真实 Wire 错误仍返回。`jimu new`、`jimu check --report` 等不再打印与实际产物矛盾的 redis 告警。新增测试断言 probe 无 warning 输出。

### 4.5 Manifest schema v5

当前 schema 为 v4；本设计升级到 v5，字段变化：

```json
{
  "schema_version": 5,
  "user_owned": ["internal/business/"],
  "selection": {
    "shape": "auth",
    "template": "",
    "template_version": "",
    "profile": "",
    "support": "experimental",
    "capabilities": ["user", "access", "auth", "mfa"],
    "drivers": { "auth": ["redis"] },
    "services": []
  },
  "composition": {
    "contract_version": "v0.2",
    "requested": ["user", "access", "auth", "mfa"],
    "resolved": ["user", "access", "auth", "mfa"],
    "auto_added": [],
    "drivers": { "auth": ["redis"] },
    "base_services": ["db", "redis"],
    "validity": "valid",
    "support": "experimental"
  }
}
```

- `user_owned`：用户自有路径清单（前缀匹配，当前为 `["internal/business/"]`）；`jimu new` 写入 seed 但不计入 `generated_files` digest，`jimu check` 忽略漂移，`jimu upgrade`/`capability add` 永不覆盖/删除；v4 转换时为空。
- `selection.services`：**仅显式**基础服务规格（来自 `--services`/`--db` 别名），规范化排序去重（`db:mysql`/`db:postgres`/`redis`/`kafka`/`rabbitmq`/`s3`）；为空数组表示未显式声明，能力隐含的基础服务不写入。上例没有传 `--services`，因此为空；`auth` 需要的 `db`/`redis` 只体现在 `composition.base_services`。
- `composition.base_services`：有效基础服务名排序去重（`db`、`redis`、`kafka`、`rabbitmq`、`s3`），必须等于显式基础服务种类 ∪ 能力/驱动 `BaseServices`；`db` 方言不在其中（由 `selection.services` 决定，默认 mysql）。
- manifest v4 的 `capabilities[].runtime_services` 在 v5 改名为 `capabilities[].base_services`（按该能力所选驱动的有效集合合并）；`Resolution`/`--dry-run` 输出同步改名为 `base_services`。
- `selection.capabilities` 继续等于 `composition.resolved`（装配能力集）；迁移/编译携带的 copy-only 能力（如 auth 复制集里的 `tenant`）不出现在 `requested`/`resolved`/`auto_added`，仍在生成的 copy/migration 动作里。`auto_added` 只记录 resolver 为硬依赖补齐、且不在 requested 中的能力（上例 preset 基线已请求 user/access/auth，mfa 又只依赖已在集的 user，因此为空）。`composition.requested` 是 preset 基线能力 ∪ 显式 `--with` 能力（去重），用于升级重放。
- `composition.contract_version` 随组合契约变更（`RuntimeService`→`BaseService` 含 kafka/rabbitmq/s3、`MySQL→db`、`storage:s3→BaseServiceS3`、MountNone）升级到 `v0.2`；`v0.1` 旧 manifest 读取时兼容映射。
- `selection.template`/`template_version` 按 §4.2 的同一匹配键填写：命中官方模板条目时非空（包括 `--with` 得到等价集合的情况），扩展/自定义组合为空；`selection.support` 映射保持旧枚举。
- schema 读取兼容：v2/v3/v4 继续只读加载并在内存转换：
  - 能力/驱动需求中 `mysql` 映射为 `BaseServiceDatabase`（`db`），`redis`/`kafka`/`rabbitmq` 映射为对应 `BaseService`；v4 的 `storage` 能力若选 `s3`/`minio`/`oss` 驱动，按当前 Descriptor 补入 `BaseServiceS3`（旧 `runtime_services` 中没有 `s3`）；`selection.services=[]`（有效基础服务全部由能力/驱动推导），`runtime_services` 改名为 `base_services`；
  - v4 项目没有持久化 db 方言：只有当 v4 的有效服务集合包含 `db`（由能力/驱动需求推导）且项目生成物中存在受管文件 `internal/platform/db/postgres.go` 时，才补显式 `db:postgres`；包含 DB 但没有该文件时按默认 mysql；没有有效 DB 的项目（例如旧 `--db=postgres` 但无任何 DB 能力、DB 服务未生效）保持 `selection.services=[]`，不因保留的 driver 文件误开 DB 服务。测试覆盖 mysql/postgres 两种 DB fixture 与“无 DB 但保留 postgres.go”的反例；
  - writer 只写 v5，v1 继续 fail-closed；v4 不再写回。
- 重放与入口：
  - `jimu upgrade`/`jimu check`/`capability add` 从 manifest 的完整生效请求重建：能力 requested/drivers、`selection.services`、`generation`；模板只作为精确匹配时的快捷标识，不再作为唯一重放来源。
  - `jimu capability add` 保留现有显式服务与 generation，只更新能力/驱动与 `composition`；不自动加入显式基础服务之外的隐含项（能力/驱动需求变化按并集重算 `base_services`）。
  - `--dry-run` / `jimu check --json` 增加显示显式服务、有效基础服务与方言；诊断继续稳定排序。

### 4.6 CLI 兼容与示例

```bash
# 0 能力底座（issue 目标路径）
jimu new skylark --services=db:mysql,redis --deploy=compose

# 底座 + 能力；redis 由 cache:redis 隐含
jimu new skylark --with=cache:redis,storage:local --services=db:mysql --deploy=compose

# preset 叠加能力（不再互斥）
jimu new app --preset=auth --with=mfa
jimu new app --preset=minimal --with=cache:redis,storage:local

# cache 用内存驱动，但内核/自有代码需要 Redis 客户端
jimu new app --with=cache:memory --services=redis

# 只要 Kafka/RabbitMQ/S3 内核客户端（0 能力），或配合对应能力
jimu new app --services=kafka,rabbitmq,s3
jimu new app --with=queue:kafka    # db + kafka 自动进入有效基础服务
jimu new app --with=storage:s3     # storage 端口 + s3 内核基础服务
```

- `--preset`：新增；`--profile` 作为隐藏兼容别名保留至少一个版本（帮助文本只展示 `--preset`）。
- `--services`：新增；接受 `db`、`db:mysql`、`db:postgres`、`redis`。
- `--db`：改为兼容别名，映射为显式 `db:<dialect>`（默认值改为空以区分“未指定”）：`--db=postgres` 现在会显式请求 DB 服务并选 postgres 方言；与 `--services` 中已有 db 变体同时出现时报冲突错误。`--db=mariadb` 仍归一到 mysql。帮助文本标注 deprecated。
- `--with`：未给 `--profile`/`--preset` 时沿用专家默认；能力/驱动语法保持不变（`cap[:driver]`）；不再允许把 `db`/`redis` 当能力名。
- 其余 `--deploy`/`--runtime`/`--cli`/`--tests`/`--tools`/`--shape`/`--module`/`--report`/`--force`/`--no-tidy`/`--dry-run` 保留职责；帮助文本与 `dry-run` 输出更新。
- TUI 向导同步：模板/预设选择后可进入能力与服务选择；至少保证直接命令与 TUI 共用 `internal/cli/actions` 的同一输入模型（TUI 选项可保持精简，但不得绕过服务/叠加语义）。

## 5. 生成项目的用户扩展入口与代码约定

### 5.1 目标

每个生成项目（包括 0 能力底座项目）提供一个**用户自有**扩展入口 `internal/business/`，用户自己的业务代码（存量迁移项目的自写 JWT、业务路由、DB/Redis 查询等）可以在不修改生成器管理文件的前提下接入，并且 `jimu upgrade` / `capability add` 永不覆盖或删除它。

### 5.2 生成格式与装配 hook

- `internal/business/` 是保留给用户的目录，`jimu new` 生成一份可编译的 seed（仅 1 个小文件，用户可自由拆分/扩展）：`internal/business/business.go`：

```go
package business

import (
    "example.com/app/internal/assembly" // 生成时替换为实际 module path
    "example.com/app/internal/contract"
)

// Module 挂载用户自有路由/中间件/事件/任务；可按需拆到同包或子包。
type Module struct {
    ctx *assembly.Context
}

func NewModule(ctx *assembly.Context) *Module { return &Module{ctx: ctx} }

func (m *Module) Name() string { return "business" }

// 自管挂载与中间件（例如存量项目的自定义 JWT），不要求框架 auth/apikey 提供者。
func (m *Module) Descriptor() contract.Descriptor {
    return contract.Descriptor{Name: "business", Mount: contract.MountSelfManaged}
}

func (m *Module) RegisterHTTP(r contract.Router) {
    // 示例：rg := r.Group("/api/v1"); rg.GET("/business/health", ...)
}
func (m *Module) RegisterJobs(j contract.JobRegistry)      {}
func (m *Module) RegisterEvents(e contract.EventBus)       {}

// Register 是生成 profile 调用的固定入口，签名必须保持。
func Register(ctx *assembly.Context) error { return ctx.Register(NewModule(ctx)) }
```

- `internal/assembly.Assembly` 新增 `Extension func(*Context) error`（可为 nil）；`assembly.Run` 在 `WireFor` 之后、`Seed`/`Bootstrap` 之前调用：
  - 扩展可通过 `ctx.Register(module)` 注册 HTTP/事件/任务模块、`ctx.RegisterComponent` 注册生命周期组件、`ctx.RegisterJob` 注册定时任务、`ctx.Provide` 暴露端口；
  - 扩展模块 Descriptor 声明 `MountSelfManaged`（或 `MountPublic`），因此不会被 preflight/运行时强制要求框架 protected middleware provider；路由与中间件由用户自行掌控；
  - 扩展失败（返回 error / 注册冲突）使启动 fail-closed，错误信息带 `business` 扩展来源。
- 生成的 `internal/profiles/<shape>/assembly.go` 模板固定包含 `Extension: business.Register`（import 生成 module 的 `internal/business`）；该文件仍是生成器管理文件，升级时由模板保持这条 hook，不要求用户编辑它。
- 用户只允许在新目录/新文件中写业务代码，不改 `internal/assembly`、`internal/profiles`、`internal/capabilities/catalog`、`internal/app`、`cmd/server` 等管理文件；如果确实修改管理文件，按现有升级规则计 `conflict`。需要权限点/表/迁移/运行时能力门控的模块不走 `internal/business`，按能力模型另外设计/实现（本次不提供用户自定义能力骨架）。

### 5.3 用户自有文件的所有权与升级

- manifest v5 新增 `user_owned` 路径清单（当前为 `["internal/business/"]`）：
  - 这些路径下的文件由 `jimu new` 写入 seed，但**不进入** `generated_files` digest；`jimu check` 不把它们算作受管文件漂移；`jimu upgrade`/`capability add` 不覆盖、不删除、不改写其中的用户内容。
  - 升级/追加时若目标模板引入 `Extension: business.Register` 而项目尚无 `internal/business/business.go`，生成器只在文件缺失时补 seed；若路径被非普通文件占用则按现有 `conflict` fail-closed；已有内容绝不覆盖（包括用户已有但签名不兼容的情况，由生成的 build/test 阶段报错并回滚升级事务）。
  - v2–v4 manifest 升级读取时 `user_owned=[]`；新生成项目、升级到带 hook 的模板时按上述规则补齐 seed。
- 用户代码格式（约定，不是生成器强制解析的结构）：
  - 标准 Go 包，位于 `internal/business/` 或其子包；与项目其余代码一样通过 `gofmt`/`goimports`、`.golangci.yml`、`go vet`、`go test ./...`、`make ci`。
  - 日志使用 `ctx.Logger()` 等内核 logger，遵守 `logcheck` R1–R4（字段字面量 key、标准词汇表、无嵌套对象值）。
  - 基础设施通过 `ctx.DB()` / `ctx.Redis()` / `ctx.Kafka()` / `ctx.RabbitMQ()` / `ctx.S3()` 获取（仅服务已启用的项目可调用对应方法）；不要在业务代码里自建连接或读取未声明的基础服务。
  - 响应/错误码复用项目已有 `internal/shared/response` / `internal/shared/errors`（如生成）；启用多租户能力时租户从 `tenant.FromContext(ctx)` 读取，禁止从 header/query 接收租户；启用 `apidocs` 时新增 API 写中文 swagger 注解。
  - 测试沿用 Go 惯例 `_test.go` 放在同包/子包下，`make test`/`make ci` 会自动覆盖；不在 `internal/business` 中 import 其他能力的内部包（需要端口时经 `ctx.Port(...)`）。
- 明确不纳入能力体系：`internal/business` 不出现在 catalog、`requested`/`resolved`、`capabilities.enabled`、`/capabilities`、权限点种子、迁移集合与 support 匹配中；不提供用户自定义 `Descriptor`/迁移/能力门禁。

## 6. 同仓多 Go module 设计

### 6.1 目标模块与依赖方向

目标为两个模块（同仓）：

| 模块 | 目录 | module path | 内容 |
|---|---|---|---|
| 运行时/模板源 | 仓库根 | `jimu` | `internal/**`（kernel、24 能力、profiles、e2e）、`cmd/server`、`conf/`、`configs/`、`deploy/`、`proto/`、`docs/openapi/` 及模板源资产；`go.mod`/`go.sum` 只含运行期依赖 |
| 工具/CLI | `tools/` | `jimu/tools` | `tools/**` 现有工具；原 `cmd/jimu`、`cmd/cli`、`internal/cli`、`internal/templatesource`、模板 bundle 嵌入与打包代码；`go.mod` 以 `replace jimu => ..` 依赖根模块 |

- 依赖方向只允许 `jimu/tools → jimu`：根模块不 import 任何 `jimu/tools/...`；加门禁（扫描根模块 `go list -deps ./...` 或 AST）阻止反向依赖。
- 现有 `tools/generator/...`、`tools/checkcapabilities/...` 等 import path 不变（模块 path `jimu/tools` 正好覆盖 `tools/` 子树）。
- 移动后的 CLI/工具路径由实现决定但必须唯一：建议 `tools/cmd/jimu`、`tools/cmd/cli`、`tools/internal/cli`、`tools/internal/templatesource`、`tools/internal/templatebundle`；对应的 Makefile/工作流命令同步更新。
- `go.work` 不作为提交事实源：根模块与工具模块各自可独立 `go test ./...`；工具模块通过 `go.mod` 的 `replace jimu => ..` 解析本地根模块。若编辑器需要，可选择不提交 workspace 文件。
- 生成器源码根发现 `frameworkRoot()` 继续按“向上查找 module 为 `jimu` 的 `go.mod`”工作（工具模块的 `go.mod` 声明 `jimu/tools`，会继续找到根 `jimu`），测试覆盖从 `tools/` 启动的情形。

### 6.2 生成器与生成项目的适配

- 生成项目仍是单 module：复制目录时跳过嵌套模块边界文件（任何被复制子树内的 `go.mod`/`go.sum`，特别是 `tools/go.mod`、`tools/go.sum`）；根模块的 `go.mod` 作为模板基线的一部分而非直接复制。
- 生成项目的 `go.mod`/`go.sum` 由生成器合并根模块与工具模块的依赖基线后重写 module 名称，再走现有 runtime closure prune 与 `go mod tidy` 裁剪，保证：
  - 运行期能力依赖版本不变；
  - 生成项目保留的 `tools/checkcapabilities` 等工具依赖（如 `golang.org/x/tools`）版本与框架仓一致；
  - 版本冲突按框架两个模块现有要求解析（相同仓库版本，预期无冲突；实现需显式合并并测试）。
- `kernelDirs` 移除 `cmd/cli`：生成项目的 `cmd/cli` 文件全部由模板渲染（`main.go`、`activecaps.go`、`tui.go`），不依赖框架 CLI 源码；清理对应 `kernelExcludes` 死项。
- `toolSources` 路径保持不变（`tools/checkcapabilities`、`tools/logcheck`、`tools/internal/heavydeps`、`tools/internal/profileassets`），工具模块位于 `tools/` 下不影响源码根文件布局。
- 模板 bundle 不能再用 `go:embed` 直接跨模块内嵌（已验证：`go:embed` 拒绝位于不同 module 的目录，也会跳过嵌套 module）：
  - 新增确定性打包工具（如 `tools/cmd/bundlepack` 或扩展 `tools/bundlemeta`），按 `BundleRoots` 从 checkout 收集文件（包括嵌套 module 内的模板源与工具源），生成单文件归档；
  - 归档在 `tools` 模块内被 `//go:embed` 嵌入；开发/测试构建不嵌入（build tag，如 `release`），默认走本地 checkout/external source；release workflow 生成归档后以该 tag 构建 CLI；
  - 运行时把归档解压到临时目录，保持现有 `templatesource.Materialize` 后的目录布局不变；
  - `bundle-check` 校验归档内容与 git tracked 的 `BundleRoots` 集合/哈希一致；`jimu version` 的 bundle metadata 变量迁移到新包并更新 ldflags 路径。
- 发布 CLI 构建：在 `tools` 模块内执行 `go build ./cmd/jimu`（或移动后的路径），版本/commit/contract ldflags 使用新包路径；`template-bundle.json` 元数据生成仍针对相同的 `BundleRoots`。

### 6.3 开发/CI 工具适配

- Makefile 明确模块归属：
  - 根模块目标：`build-server`、`dev`、`test-framework`、`test-race-framework` 等对应 `./cmd/server`/`./internal/...`；
  - 工具模块目标：`build-cli`、`test-tools`、`check-capabilities`、`profiles-check`、`compose-report`、`check-log-usage`、`bundle-*`、`swagger`、`clean-room-e2e`、`test-scaffold-*`、`release-check*` 中跨模块步骤用 `go -C tools ...` 或显式 `cd tools`；
  - 根模块 `go test ./...` 不再包含 generator/CLI/tools 测试；`make test`/`make check` 覆盖两个模块（保持门禁语义不缩水）。
- `scripts/test_shards.sh`：按模块分片（根模块 runtime/能力/e2e 与 tools 模块 generator/composereport/checkcapabilities/...）；分片集合派生、覆盖率合并路径、`verify` 并集守卫、generator 权重表和 `shard-weights` 生成都要按模块目录运行；所有包/用例仍被覆盖且互不重叠。
- `scripts/check_profiles.sh`：`profileoverlay`/`profileassets` 从 tools 模块运行，overlay 路径输出给根模块 `go build -overlay ... ./cmd/server`；保留能力闭包 golden 与非法形态拒绝断言。
- `.github/workflows/{ci,ci-scaffold,release}.yml`、`.golangci.yml`、`.air.toml`、`githooks`、`scripts/test_makefile_contract.sh`、dependabot 配置按模块更新；`govulncheck`/`lint`/`vet`/`fmt` 覆盖两个模块；CI 分片矩阵与缓存 key 区分模块。
- 文档同步：`README.md`（CLI 新模型、模块开发命令、Makefile 速查）、`docs/CAPABILITIES.md`、`docs/design/{capability-architecture,capability-composition,profiles-and-project-generation}.md`、`docs/templates/v1`、`skills/jimu`、`docs/releases/<version>.md`；设计事实更新按仓库规则执行。

### 6.4 未选择的能力拆模块

把每个能力拆成独立 Go module 本设计不做，原因：

- 根模块的框架服务（`cmd/server` + `profiles/full` + `catalog` + `internal/e2e`）仍引用全部能力，拆能力 module 不会减少全量服务构建闭包，也不能让根模块 `go.mod` 摆脱能力外部依赖；主要局部收益是能力测试不再被根 `go test ./...` 运行，但 generator 测试（最大耗时源）已经通过 tools 模块拆出。
- 24 个能力 module 会要求 24 份 `go.mod`/`replace`、生成器依赖基线合并、能力目录复制时跳过嵌套模块文件、门禁/文档/版本同步全面多模块化；在未实测证明根模块剩余测试仍被能力测试拖慢前，收益不成比例。
- 后续若 profiling 显示能力测试仍主导，可再按领域组拆能力 module；本设计的依赖方向、bundle 归档和复制规则需为此保留扩展点。

## 7. 实施切片

1. **切片 A：选择模型与问题修复**
  - 契约：`RuntimeService` 统一为 `BaseService`（db/redis/kafka/rabbitmq/s3）与 v4 兼容映射；`MountNone`；caps 的 Mount 修正；
  - 内核基础服务补齐：`kafkaclient`/`rabbitmqclient`/`s3client`、`config.KafkaConfig`/`RabbitMQConfig`/`S3Config`、container bootstrap/context 变体、`queue` 与 `storage` 驱动注入内核客户端、config 模板与 Compose/K8s/Helm 资产、旧配置键诊断；
  - 解析/生成：`--preset` + `--with` 叠加、支持级别匹配注册表、`--services`（含 kafka/rabbitmq/s3）、`--db` 兼容别名、方言解析、service-only 生成路径（config/compose/backup/CLI migrate/catalog/profile assembly BaseServices/Container 接线）、`selectionRuntimeServices` 与 `len(copy)==0` 启发式清理；
   - preflight/probe：middleware 诊断按真实 Mount、静默 probe；
   - manifest v5：模型/校验/解码转换（v2–v4）/写入、upgrade/check/add 重放、v4 postgres 方言推断；
   - CLI/TUI 输入与帮助、dry-run 输出、文档；
   - 测试见 §8。
2. **切片 C：生成项目的用户扩展入口**
   - `internal/assembly.Assembly.Extension` hook 与 Run 调用时序；`internal/business` seed 模板；生成 profile 模板 `Extension: business.Register`；
   - manifest v5 `user_owned` 字段、digest/漂移/升级/追加跳过规则、旧项目缺失 seed 的补齐与 conflict 处理；
   - 生成器预算/模板契约、文档与验收（见 §8.1）。
3. **切片 B：同仓多模块**
   - 建 `tools/go.mod`、移动 CLI/template source/bundle 包、根模块清理依赖；
   - 生成器源根/复制规则/go.mod 合并、bundle 归档与 release build tag、release workflow；
   - Makefile/脚本/CI/文档模块化；
   - 生成 fixture/golden 与预算回归验证。
4. **后续独立切片**：heavy deps 归属门禁扩展、生成期空适配合成、门禁快检分层、可选能力拆 module。

切片可分别合并；A 先落地可立即解除 issue 阻塞，C 为 0 能力/存量迁移项目提供正式用户入口，B 不改生成产物行为（除 A/C 的预期变化），便于回归。

## 8. 测试与验收计划

### 8.1 选择模型与服务

- 组合/预检：
  - `--with=cache:redis,storage:local`（无 auth/apikey）在 preflight 通过；`jimu new` dry-run/generate 成功，不再报 `middleware_provider_missing`。
  - `--services=kafka,rabbitmq`（0 能力）生成：真实内核客户端/container 状态/配置段/Compose broker 服务与 env；无 queue 表/路由/迁移；`--with=queue:kafka` 同时生成 db 与 kafka 基础服务并注入客户端；`--services=db:mysql,redis` 产物仍与前面基线一致。
  - `--services=s3`（0 能力）生成：真实 `s3client`/container 状态、`s3` 配置段、Compose MinIO+建桶 init、`S3_*` env；无 storage 能力/uploadsec；`--with=storage:s3` 自动带 `s3` 基础服务并经 Storage 端口消费；`--with=storage:local` 不含 `s3` 基础服务与 AWS SDK；`full` 有效基础服务含 `s3` 且预算/闭包回归通过。
  - `--with=user` 等确有受保护路由的组合缺少 provider 仍报 `middleware_provider_missing`（防误放行）。
  - `cache`/`storage`/其余 7 个无路由能力 `MountNone` 后不再进入 middleware 诊断；有 `RegisterHTTP` 的能力声明 `MountNone` 被 `check-capabilities` 拒绝。
  - `--services` 解析：合法规格、排序去重、未知值/重复 db 方言/空元素错误；`--db` 别名映射与冲突；`--with` 中写 `db`/`redis`/`kafka`/`rabbitmq`/`s3` 被识别为服务提示错误。
  - 服务注册表：`--services=kafka,rabbitmq,s3` 合法（0 能力底座）；`--with=queue:kafka` 产生 `composition.base_services=["db","kafka"]`、`selection.services=[]`；`--with=queue:kafka --services=redis` 同时得到显式 redis；`--with=storage:s3` 产生 `base_services=["s3"]`，`--with=storage:local` 为空；`--with` 中写 `kafka`/`rabbitmq`/`s3` 仍报 unknown capability 并提示用 `--services` 或对应驱动；注册表与 preflight 配置段/部署资产判断一致。
  - 契约统一：`Descriptor.BaseServices`、`DriverSpec.BaseServices` 校验（db/redis/kafka/rabbitmq/s3）与 deep copy；未知 BaseService 报错；`RuntimeService` 旧类型移除后所有调用点编译通过。
  - 内核客户端与能力适配：`kafkaclient`/`rabbitmqclient`/`s3client` 的连接重试、Ping、Close、writer/reader/channel/对象操作单测；queue:kafka/rabbitmq 与 storage:s3 驱动使用注入内核客户端（fake writer/reader/channel/S3）；缺客户端 fail-closed；配置缺失 `kafka.brokers`/`rabbitmq.url`/`s3.bucket` 校验失败；旧 `queue.kafka.brokers`/`queue.rabbitmq.url`/`storage.*` 连接键触发迁移诊断；queue/storage 能力配置段不再含连接字段；AWS SDK 仅出现在 `internal/platform/s3client` / `storage` 适配层，`minimal`/`auth`/`storage:local` 不含 AWS 依赖。
  - 能力隐含基础服务与显式基础服务并集：auth/auth:redis、cache:redis、cache:memory+redis、queue:kafka 等；`selectionRuntimeServices`/有效基础服务与 manifest `composition.base_services` 一致。
- 用户扩展入口与代码约定：
  - 生成项目（minimal/auth/full/0 能力底座）均含可编译的 `internal/business/business.go` seed 与 profile `Extension: business.Register`；`assembly.Run` 时序/错误 fail-closed 测试。
  - 在生成项目 `internal/business` 中挂自定义 JWT 中间件与 `/api/v1/business/...` 路由可启动访问，不要求框架 auth/apikey provider；`ctx.DB()`/`ctx.Redis()` 等在服务启用时可用。
  - 用户修改 `internal/business/business.go` 并新增子包后，`jimu check` 不报漂移、`jimu upgrade`/`capability add` 保留文件且不覆盖；删除 seed 后升级按规则补齐、非普通文件占位报 conflict；构建/测试失败时升级回滚。
  - `internal/business` 中的代码被 `gofmt`/`golangci-lint`/`go test ./...`/`logcheck` 覆盖；用户扩展不出现在 catalog、`requested`/`resolved`、`/capabilities`、权限点/迁移集合中；模板预算按新增 seed 更新并通过。
  - preset+with 叠加：`--preset=auth --with=mfa`、驱动覆盖、重复能力报错；支持级别精确匹配/降级（含 generation 选项不影响匹配、服务变更降级）。
- 生成验收：
  - 0 能力 + `--services=db:mysql,redis --deploy=compose`：生成真实 `container_db.go`/`container_mysql_store.go`/`bootstrap_redis.go`/`container_redis.go`、`configs/app.yaml` db/redis/id/ratelimit 段、Compose mariadb+redis、备份与 init-secrets 脚本、CLI `migrate up/status` 可用（空迁移集）；无 `api_keys` 表/路由/CLI；`go build ./...` 与生成测试通过。
  - `--with=cache:redis,storage:local --services=db:mysql`：无 apikey 成功；`cache` 真实使用 Redis 客户端；Compose 包含 db/redis；`--services=db:postgres` 时 db 方言/迁移/搜索驱动/Helm/K8s patch 正确。
  - `minimal` 默认生成预算、文件/依赖闭包与现状一致（无 db/redis/kafka/rabbitmq/s3；空适配行为不变）；`auth`/`full` 预算与既有行为不退化（`--db=postgres`；full 新增 s3 基础服务后的预算按设计更新并验证）。
  - probe 静默：生成/`--report` 无 redis 假告警；真实 Wire 错误仍传播。
- Manifest/升级：
  - schema v5 round-trip、字段校验（services 格式/排序、base_services 并集、template 仅精确匹配、capabilities 事实改名）；
  - `jimu new` → `jimu check` → `jimu upgrade --dry-run` → `jimu upgrade` 对 `--with`、扩展 preset、0 能力底座、postgres 方言、`storage:s3`/`--services=s3` 均无 conflict 且保留服务/方言/generation；
  - `capability add` 保留显式服务与 generation，并按新能力需求更新 base_services；
  - v2/v3/v4 只读加载转换测试（含 v4 postgres 推断与无 DB 反例）；v1 fail-closed；退役模板仍硬失败；
  - 支持级别对 registry/matrix 匹配的确定性测试；`dry-run`/`check --json` 输出 schema 更新（如有字段变化需版本说明）。

### 8.2 多模块

- 根模块：`go test ./...` 与 `go build ./cmd/server` 成功，且 `go list ./...` 不含 `tools/...`；根模块依赖图不含 `jimu/tools`（门禁测试）。
- 工具模块：`go -C tools test ./...` 通过；generator/composereport/checkcapabilities 分片覆盖并集 == 全集；`scripts/test_shards.sh verify` 通过。
- `make check`、`make profiles-check`、`make check-capabilities`、`make bundle-check`、`make test-scaffold-audit`（按需 Docker）通过；生成的 minimal/auth/full 与拆分前 golden/预算对比无差异（切片 A 的预期变化除外）。
- Bundle：release 归档构建/校验/解压 materialize 测试；`go build -tags release` 下 `jimu version` 与嵌入模板生成项目 smoke；external source checkout 模式仍工作。
- 发布流程演练：从干净 checkout 跑 release workflow 对应本地命令（tools 模块构建 CLI、bundle 归档、template-bundle.json、校验和）。

## 9. 风险与缓解

- **`go:embed` 跨模块不可用**：已用最小实验确认；采用模块内归档 + release tag，保留 external source 开发路径。
- **生成项目 `go.mod` 依赖基线合并**：两模块同一仓库版本，合并后由 tidy/prune 校验；新增测试断言 auth/full 的直接依赖版本与预算不变，生成工具所需的 `x/tools` 等不外漏到无工具项目。
- **S3/AWS SDK 归属与配置迁移**：AWS SDK 只允许出现在 `internal/platform/s3client`（及 storage 适配层），由 `s3` 基础服务裁剪；旧 `storage.*` 连接键只给诊断不自动改写，新增迁移测试与文档。
- **内核客户端在无服务构建中的裁剪**：Kafka/RabbitMQ/S3 客户端依赖通过 build tag 空变体 + 生成器裁剪隔离，预算测试覆盖 minimal/auth/storage:local 不含对应依赖。
- **脚本/CI 模块路径遗漏**：以 `make check`/`profiles-check`/`bundle-check`/分片 verify 为收口；CI 分片守卫保证每个模块包都被覆盖。
- **支持级别语义变化**：精确集合匹配替代“flag 写法决定”；文档与矩阵测试钉住 case，避免 experimental 组合被误标 certified。
- **v4 升级方言推断**：以受管文件 `internal/platform/db/postgres.go` 存在为 postgres 依据并测试 mysql/postgres fixture；推断失败保持 fail-closed 可诊断。
- **v4 storage:s3 升级**：旧 manifest 的 `runtime_services` 不含 `s3`，需按当前 Descriptor/驱动补入 `BaseServiceS3`，并给旧 `storage.*` 连接键迁移诊断。
- **TUI 与直接命令漂移**：共用 `internal/cli/actions` 输入结构，不复制校验逻辑。

## 10. 给构建者的未决项

- 移动后 CLI/工具包在 `tools/` 下的具体目录名（`tools/cmd/jimu`、`tools/internal/cli` 等）可按现有结构就近选择，但导入路径与构建脚本需一次改齐。
- 支持注册表/matrix 的代码落点与数据结构（复用 `frameworkmanifest/presets.go` 或抽注册表）可按现有测试组织落地；必须保证单一事实源与确定性匹配。
- `manifest` v5 的 `composition.contract_version` 取值（v0.2）与 decode 兼容实现细节按现有 schema 测试风格落地。
- 文档与 release note 的具体版本号在实现时按当前 release 流程确定。
- 用户扩展 hook 的具体失败诊断文本、seed 模板中的示例路由是否保留（建议留一个 ping 示例或纯注释）由计划阶段确认。
