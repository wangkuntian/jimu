# Jimu

Jimu 是面向生产团队的 **Go 后端项目脚手架/工程基线**：

> 从一个可运行的 Go 服务开始，按需组合生产级能力；代码归使用者，升级可检查、可回滚。

Jimu 不是运行时框架，也不要求业务代码依赖 Jimu SDK。`jimu new` 生成的是独立 Go module，生成后由使用者拥有和维护。

## 适合谁

适合：

- 需要一个独立 Go API/BFF，希望从健康的工程基线开始。
- 希望保留代码所有权，同时有明确的 `check` / `upgrade` 路径。
- 需要认证、租户、队列、审计或可观测性等生产能力的团队。

不适合：

- 需要低代码、PaaS、应用托管或 Kubernetes Operator。
- 需要任意 experimental 能力组合的生产兼容承诺。
- 需要开箱即用的多租户 SaaS 或全栈模板。

## 选择预设

| 预设 | 能力集 | 外部依赖 |
|---|---|---|
| `minimal` | 0 能力，只含最小内核 | 无数据库、Redis 或消息队列 |
| `auth` | user + access + auth（含 tenant 闭包） | MySQL 8.4、Redis 7 |
| `full` | 全部 24 个能力 | MySQL 8.4、Redis 7、Kafka、RabbitMQ 或 S3（按驱动） |

默认预设是 `minimal`。`full` 首发支持级别是 `validated`，不是 `certified`。
预设只是裁剪起点：生成后可用 `jimu capability add` 继续组合能力。追加带驱动的能力时用
`--driver=<name>` 指定实现；省略则取该能力声明的首个驱动。

`--preset` 与 `--with` 不再互斥：`--with` 在预设基线上叠加能力，带 `:driver` 时替换该能力驱动；
`--profile` 仍是 `--preset` 的隐藏兼容别名。`jimu new app --preset=auth --with=mfa` 在 auth 上追加
MFA。支持级别按最终“能力集 + 驱动集 + 有效基础服务集合 + db 方言”匹配官方预设注册表：精确等价
`minimal`/`auth`/`full` 的组合仍为 `certified`/`certified`/`validated`，额外能力、预设未隐含的
服务或方言降为 `experimental`；`--preset=auth --services=redis` 仍匹配 auth（auth 已隐含 redis），
`--preset=auth --services=db:postgres` 降为 experimental。

`auth` 默认用 Redis 保存会话、限流、失败计数和密码重置码；单实例或无 Redis 场景可用
`jimu new demo --with=auth:memory`，运行时若选 Redis 但客户端不可用会告警并降级到内存。

基础服务通过 `--services` 声明：`db`（默认 `mysql`；可选 `db:postgres`）、`redis`、`kafka`、
`rabbitmq`、`s3`。`--db=mysql|postgres` 是 `--services=db:<dialect>` 的隐藏兼容别名，二者同时给
db 规格会报冲突。有效基础服务 = 显式服务 ∪ 能力需求 ∪ 所选驱动需求；`minimal` 默认无服务，
`auth` 需求为 db+redis，`full` 需求含 db/redis/kafka/rabbitmq/s3。`--services` 可单独用于 0 能力
底座（如 `jimu new app --services=db:mysql,redis,s3 --deploy=compose`），生成真实客户端、配置段、
空迁移 catalog、CLI migrate 与相应部署资产，不生成能力表或路由。`minimal` 默认产物不含 Redis、
Casbin、AWS SDK 与 OTel 导出器，server 二进制约 27 MB。

> `basic-api` 与 `auth-api` 已在 v0.10.0 退役。由它们生成的项目执行 `jimu upgrade` 会硬失败，
> 需要按 `minimal`/`auth` 重新生成。

## 安装 Release CLI

从 GitHub Release 下载对应平台的 `jimu` 二进制：

```bash
# 以 Linux amd64 为例；macOS 将 OS/ARCH 改为 darwin/arm64
OS=linux ARCH=amd64; curl -fL "https://github.com/wangkuntian/jimu/releases/download/v0.7.1/jimu-${OS}-${ARCH}" -o jimu
chmod +x jimu
```

| 操作系统 | 架构 |
|---|---|
| Linux | amd64 / arm64 |
| macOS | amd64 / arm64 |

Release asset 名为 `jimu-<os>-<arch>`；不支持 Windows。

Release 同时提供 `template-bundle.json` 和 SHA-256 checksum 文件。需要时先校验下载，再把 `jimu` 放入 `PATH`。

## 快速开始：minimal

```bash
OS=linux ARCH=amd64; curl -fL "https://github.com/wangkuntian/jimu/releases/download/v0.7.1/jimu-${OS}-${ARCH}" -o jimu && chmod +x jimu
./jimu new demo --preset=minimal
cd demo && make dev
```

服务启动后可访问：

- `GET http://127.0.0.1:8080/api/v1/ping`
- `GET http://127.0.0.1:9090/livez`
- `GET http://127.0.0.1:9090/readyz`

`minimal` 生成项目不需要数据库、Redis 或其他外部服务。无数据库项目不会复制数据库
SQL 测试夹具，CLI 只保留 `version` 与 `config` 命令；`conf/rbac_model.conf` 也只在
`access` 能力存在时生成。

默认只保留选中运行时包可达的源码与测试；需要调整生成面时使用
`--tests=selected|all|none` 和 `--tools=auto|all|none`。`--no-tidy` 只跳过最后一次
`go mod tidy`，运行时闭包裁剪、构建和自检仍会执行。

内核运行面由 `--runtime=lean|standard` 控制：`lean` 不编入调度器、出站 HTTP 客户端、
错误上报器和 Prometheus 指标，适合 0 能力的 `minimal` 项目；`standard` 保留这些内核组件。
`minimal` 与仅 `--services` 的请求默认 `lean`；`auth`/`full` 及带能力的 `--with` 默认 `standard`。
`lean` 只能用于没有能力的项目；显式 `--deploy=observability` 时默认运行时自动提升为 `standard`，
显式 `--runtime=lean` 仍会被拒绝。后续用 `capability add` 添加能力时也会自动提升为 `standard`。

部署资产由 `--deploy` 控制：`compose,k8s,helm,observability` 可组合，`all` 与 `none`
是快捷值。`minimal` 与仅 `--services` 请求默认不生成部署资产，`auth` 默认 `compose`，`full`
与单独使用 `--with` 的专家请求默认 `all`；`--preset` 与 `--with` 叠加时沿用预设默认。
数据库基础服务会自动带上备份资产；`--deploy=none` 不生成 Dockerfile、compose、K8s/Helm 或
备份资产。
未选择数据库时，`compose`/`k8s`/`helm` 只复制 `init-secrets.sh`，不会带入
`backup.sh`/`restore.sh` 等数据库脚本；`observability.sh` 只在 `--deploy=observability`
时生成。

生成项目默认编译 MySQL 驱动。需要 PostgreSQL 时使用 `--services=db:postgres`（`--db=postgres`
仍作为兼容别名）：只编译所选驱动与对应方言的迁移，另一套驱动不会进入产物。

```bash
./jimu new demo --preset=auth --services=db:postgres
```

## 快速开始：auth

```bash
OS=linux ARCH=amd64; curl -fL "https://github.com/wangkuntian/jimu/releases/download/v0.7.1/jimu-${OS}-${ARCH}" -o jimu && chmod +x jimu
./jimu new demo --preset=auth
cd demo
make migrate
make seed
make dev
```

`auth` 预设默认生成 Compose 编排，位于 `deploy/compose/`；`make up` 会构建镜像并启动
服务。数据库与 Redis 连接信息通过 `DB_*` 与 `REDIS_*` 环境变量覆盖。首次启动前运行
`make migrate` 与 `make seed`，seed 会读取 `ADMIN_PASSWORD`（或 `ADMIN_PASSWORD_FILE`）
创建管理员账号。

## 生成项目（`jimu new` / `jimu capability add`）

常用参数（隐藏兼容别名在括号内）：

| 参数 | 说明 |
|---|---|
| `--preset=minimal\|auth\|full`（`--profile`） | 官方预设；省略时默认 `minimal`。`--preset` 与 `--with` 可叠加 |
| `--with=<cap>[:<drv>][,…]` | 在预设上叠加能力或替换该能力驱动；单独使用时为专家默认（部署 `all`、CLI `both`、工具 `all`）。仅接受能力名，基础服务用 `--services` |
| `--services=db[:mysql\|postgres],redis,kafka,rabbitmq,s3`（`--db`） | 显式基础服务；规范化排序去重。`--db=mysql\|postgres` 等价 `--services=db:<dialect>`，与显式 db 规格冲突时报错 |
| `--shape=<name>` | 形态名；默认取预设名，仅 `--with`/仅 `--services` 时为 `app` |
| `--module=<path>` | Go module 路径；无法从目录可靠推导时必须给出 |
| `--tests=selected\|all\|none`、`--tools=auto\|all\|none`、`--runtime=lean\|standard`、`--deploy=…`、`--cli=both\|direct` | 生成选项，不参与支持级别匹配 |
| `--dry-run` | 打印 requested/resolved/auto-added、驱动、显式服务、有效基础服务、db 方言、迁移、status 与文件/资产计划，不落盘 |
| `--report` | 写 `<dir>/docs/profiles/generated-report.md` |
| `--force` | 只覆盖带 `.jimu/manifest.json` 的已生成项目 |
| `--no-tidy` | 跳过最后一次 `go mod tidy`；闭包裁剪、build 与自检仍执行 |

```bash
jimu new skylark --services=db:mysql,redis --deploy=compose
jimu new app --with=cache:redis,storage:local --services=db:mysql --deploy=compose
jimu new app --preset=auth --with=mfa
jimu new app --preset=minimal --with=cache:redis,storage:local
jimu new app --with=cache:memory --services=redis
jimu new app --services=kafka,rabbitmq,s3
jimu capability add app queue:kafka --driver=kafka
```

无 HTTP 路由的能力（`breach`、`cache`、`encryption`、`grpc`、`notification`、`outbox`、`search`、
`storage`、`ws`）声明 `MountNone`，不再因缺少认证中间件提供者被预检误拒；真正注册受保护路由的
组合仍要求恰好一个提供者。生成器 probe 使用静默 logger，不再输出与实际产物矛盾的 Redis 降级告警。

生成项目先写暂存目录，再执行 `go mod tidy`、构建与能力门禁自检，全部通过后原子发布；`jimu new`
写 schema v5 manifest（`selection.services`、`composition.base_services`、`user_owned` 等）。
`jimu check` / `upgrade` / `capability add` 从 manifest 的完整生效请求重放并保留显式服务、db 方言与
`generation`；schema v2/v3/v4 只读转换为 v5，v1 继续 fail-closed。`capability add` 在现有项目上
追加能力，保留显式服务/方言/generation，不执行 tidy/build，支持级别为 `experimental`。

### 用户扩展：`internal/business`

每个生成项目都带有用户自有目录 `internal/business/`（seed 为 `internal/business/business.go`），
profile 的 `Assembly.Extension` 固定调用 `business.Register`，在能力装配完成后、Seed/Bootstrap 之前执行。
扩展模块声明 `contract.Descriptor{Name: "business", Mount: contract.MountSelfManaged}`，可经装配上下文
`ctx.DB()`、`ctx.Redis()`、`ctx.EventBus()` 等访问已启用的内核件（未启用时对应句柄为 nil），并自行注册
路由、中间件（例如自定义 JWT）、任务与事件；它不要求框架 auth/apikey 保护中间件，也不进入 catalog、
`capabilities.enabled`、`/capabilities`、权限、迁移与支持级别匹配。`Register` 返回错误会带 `business:` 前缀并
中止启动。

`internal/business/` 在 manifest 的 `user_owned` 中声明：seed 仅在文件不存在时写入，不进入
`generated_files`/`generated_file_sha256`；`jimu upgrade` 与 `capability add` 不覆盖、不删除其中的用户修改
和额外文件，也不把它们报告为受管文件冲突。仅当 seed 路径确实缺失时升级才补写；路径被目录或非普通文件占用
等冲突会失败并回滚整个事务。`jimu check` 对缺失的 seed 给出 `user_owned_seed_missing` 警告，不视为受管文件漂移。
扩展代码沿用生成项目约定：提交前运行 `gofmt`；生成时脚本未设为 `--tools=none` 时可用
`make lint`（golangci-lint），保留 `logcheck` 工具（`--tools=auto|all`）时可用 `make check-log-usage`；
HTTP 响应使用 `internal/shared/response` 风格并保持租户隔离，日志使用结构化 logger。

## 交互模式与颜色

`jimu` 同时提供直接命令和 TUI：在交互式终端执行无参数 `jimu`、无目录的 `jimu new`，
或显式执行 `jimu tui` 会打开 TUI；带参数的命令仍走直接模式。非 TTY、CI 和重定向输出
永不启动 TUI。`--no-tui` 或 `JIMU_NO_TUI=1` 可强制直接模式。

`jimu new` 的 TUI 是三步向导：选择模板、填写项目信息、确认生成。首屏只要求选择起点，
模板列表支持直接输入搜索，
目录和模块输入有焦点条、闪烁光标与示例提示；数据库、测试、工具、运行时用左右键单选，部署组件用
空格多选；这些高级选项默认收进“高级设置”；
生成过程中显示动画进度，成功后短暂展示结果并自动返回 shell。

生成项目由 `jimu new --cli=both|direct` 选择 CLI 形态：`both` 同时编入直接命令和 TUI，
`direct` 不引入 Bubble Tea。`minimal` 与仅 `--services` 请求默认 `direct`，`auth`、`full` 与
单独 `--with` 默认 `both`。需要最小依赖时对 `auth` 项目使用 `--cli=direct`。

TUI 默认使用颜色与符号双重区分状态。设置 `--no-color` 或非空 `NO_COLOR` 后，TUI
不再输出 ANSI 转义序列；直接命令在非 TTY 环境下也不输出 ANSI。

## 检查与升级

```bash
./jimu version
./jimu check demo
./jimu check demo --deep
./jimu check demo --json
./jimu upgrade demo --check
./jimu upgrade demo --check --json --diff
./jimu upgrade demo --dry-run
./jimu upgrade demo
```

`jimu check` 默认只读检查 manifest（按 schema v5 读取；v2/v3/v4 只读转换，v4 按受管文件推断 postgres 方言）、能力组合、受管文件漂移、目标版本、升级状态、旧配置键诊断和下一步命令；`--json` 输出包含 `services`、`base_services`、`db_dialect` 与稳定排序诊断。受管文件漂移、可用升级、conflict 与 `legacy_config_key` warning 不会改变退出码；非法 manifest/组合退出非 0。`--deep` 在私有临时副本中串行执行配置校验、`go build ./...` 和 `go test ./...`，不会改写项目。

`upgrade --check --json --diff` 输出 schema `v1` 的确定性机器结果与 local→target 内容差异；升级从 `composition.requested`/驱动、`selection.services`、db 方言与 `generation` 重放目标，模板只作精确匹配标识。旧项目的 `queue.kafka.brokers`、`queue.rabbitmq.url`、`storage.{endpoint,region,bucket,access_key,secret_key,path_style}` 会提示改用顶层 `kafka.*`/`rabbitmq.*`/`s3.*`，不静默改写配置。升级只修改 manifest 管理的文件；数据库 schema 不在自动升级范围内。详见[升级](docs/UPGRADING.md)。

`jimu version` 同时显示 CLI、template bundle、template contract 和 commit。

## 文档

- [能力目录](docs/CAPABILITIES.md)
- [配置](docs/CONFIGURATION.md)
- [运维](docs/OPERATIONS.md)
- [升级](docs/UPGRADING.md)
- [本地实验指标](docs/EXPERIMENTS.md)
- [本地全栈 demo](docs/DEMO.md)
- [真实项目升级验证](docs/UPGRADE-VALIDATION.md)
- [与常见方案的区别](docs/COMPARISON.md)
- [生产上线与模板检查清单](docs/PRODUCTION.md)

模板预算、兼容窗口和发布阻断规则见[模板契约 v0.1](docs/templates/v1/README.md)。生成器、manifest 和能力组合的稳定设计见[设计文档索引](docs/design/README.md)。

## 从本仓开发

仓库分为两个 Go module：根模块 `jimu`（server、内核与能力）和 `tools/` 下的 `jimu/tools`（CLI、生成器与门禁工具）。依赖方向只允许 `jimu/tools → jimu`，根模块不 import `jimu/tools`（`make check-dependency-direction` 守卫）。

本仓自身是完整服务，保留 `full`/`minimal` 两个内部 profile、运维与集成测试：

```bash
make init
make up
make check

# 分模块命令
go test ./...            # root 模块（server/内核/能力）
go -C tools test ./...   # tools 模块（CLI/生成器/门禁工具）
go -C tools build ./cmd/jimu
go -C tools run ./profileoverlay full
```

`make test` / `make check` 覆盖两个模块；`make build-server` 在 root 构建 `cmd/server`，`make build-cli` 在 tools 模块构建 `cmd/cli`。`scripts/check_profiles.sh` 通过 `go -C tools run ./profileoverlay <profile>` 生成 overlay 与 profile build tags，再把绝对路径传给 root 的 `go build -tags ... -overlay` 构建各形态（例如 `minimal` 排除 Kafka/RabbitMQ/S3 客户端依赖）。本地快速迭代可用 `make test-fast`（`-short`，跳过真实构建/启动型测试）；修改能力 Descriptor、迁移、内部 profile 或 route 贡献表后用 `make metadata-sync` 刷新 `internal/capmeta/data_gen.go`，`make metadata-check`（CI 门禁）校验元数据与运行时一致。

验证发布 CLI 的仓库外生成链路（需要 Docker）：

```bash
make clean-room-e2e
```

生成产物审计（minimal + auth，检查构建、Compose 与 Secret 接线）：

```bash
make test-scaffold-audit
```

贡献流程见[CONTRIBUTING](docs/CONTRIBUTING.md)；默认分支、发布分支和 tag 规则以该文档为准。

## License

MIT
