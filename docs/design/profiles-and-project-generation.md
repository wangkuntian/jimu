# 形态与项目生成设计

## 背景与范围

Jimu 在服务构建、进程启动和项目生成三个阶段选择代码。若把这些阶段视为同一种“启用能力”操作，会混淆二进制组成、运行时装配和生成项目的依赖边界。

本文区分 profile 构建、运行时装配和 `jimu new` 独立项目生成，并说明三者对依赖、驱动和资产的影响。具体成员从实现和生成结果获取，不在本文列出固定清单。

### 设计目标与非目标

设计目标：

- profile 以编译期组合控制服务二进制中的包和符号。
- 运行时配置只筛选已编入的能力，不改变构建依赖。
- `jimu new` 生成独立 Go module，由生成结果决定项目依赖。

非目标：运行时从网络下载或动态加载能力，以及把 profile 机制用作独立发布框架包的替代方案。

## 设计方案

### Profile：服务二进制组成

profile assembly 通过 Go import 图决定哪些能力包进入服务二进制。`internal/profiles/active` 只选择一个 profile，`cmd/server` 经该选点启动；`internal/profiles/registry` 供构建和检查工具查询完整 profile 清单，不由服务入口导入。构建工具通过 Go overlay 替换选点文件，不改仓库源码。

profile 还声明每项能力所选的驱动；`Descriptor.Drivers` 描述能力支持的驱动，profile 的 `assembly.Capability.Drivers` 描述当前构建选中的子集，并由 profile 的 blank import 注册。未编入的驱动不能在该二进制中启用。非代码资产的所有权和按 profile 选择规则由 `Descriptor.Assets` 与资产工具共同实现。

profile 不改变框架 `go.mod`。运行时 `capabilities.enabled` 只能筛选已编入且受门控的能力，无法增加 profile 外的包。profile 构成及依赖闭包由 `make profiles-check` 和能力门禁验证；文档不复制逐项组成清单。

```mermaid
flowchart LR
    A[cmd/server] --> X[profiles/active]
    X --> P[单一 profile 包]
    P --> I[Go import 闭包]
    I --> B[服务二进制]
    O[profileoverlay] -. 构建时替换 active .-> X
    R[capabilities.enabled] --> S[已编入能力中的运行时筛选]
    B --> S
```

### `jimu new`：独立 Go 项目

`jimu new <dir>` 通过统一的选择模型生成独立 Go module：`--preset` 选择官方预设，`--with` 在预设上叠加能力或替换驱动，`--services` 声明基础服务（`db[:mysql|postgres]`、`redis`、`kafka`、`rabbitmq`、`s3`），`--db` 是 `--services=db:<dialect>` 的隐藏兼容别名。生成器根据声明闭包和必要的 schema/编译依赖，复制或渲染源码、配置、驱动与资产，随后整理生成项目的 module 依赖。预设不是框架内部构建形态；生成项目拥有自己的 `go.mod`，因此可以随选择收缩依赖。

对外产品入口是 `--preset=minimal|auth|full`，不传选择器时默认 `minimal`；`--profile` 是隐藏兼容别名（同一值同时给出时必须一致）。`--with` 不再与预设互斥：它在预设基线上追加能力，带 `:driver` 时替换该能力的驱动集，不带时保留基线驱动；未给预设时保持专家默认。`--services=` 只接受基础服务规格，规范化排序去重后写入 `selection.services`；有效基础服务集合是显式服务、能力 `BaseServices` 与所选驱动 `BaseServices` 的并集。支持级别和官方模板身份不再由 flag 写法决定，而是按“能力集 + 最终驱动集 + 有效基础服务集合 + 有效 db 方言”匹配注册表：精确匹配 `minimal`/`auth`/`full` 分别得到 `certified`/`certified`/`validated`，额外能力、驱动、服务或方言降为 `experimental`；`generation` 选项不参与匹配。脚手架 CLI 不再暴露框架内部 profile；`minimal`/`full` 同名值按官方预设解释，不选择内部 profile。保留的内部 profile 只有 `full`（开发、测试和 demo 的全量形态）与 `minimal`（冻结，仅保持构建和闭包门禁）；`enterprise`、`machine`、`saas` 已按 [ADR 0007](../adr/0007-profiles-are-internal-build-shapes.md) 退役。预设、预算、支持级别和兼容窗口的机器可读事实源是 [`docs/templates/v1`](../templates/v1/README.md)，实现门禁和生成器不得另建第二份选择集定义。

官方模板是可再生成一次的起始基线，不是持续管理的投影。生成后的工程归用户所有；`.jimu/manifest.json` 只记录来源、选择集和摘要，不授予 Jimu 覆盖用户文件的权利。v0.5.0 不提供隐式升级；v0.6.0 起提供显式 `jimu upgrade`，只在无冲突时修改生成器管理文件，并在备份后执行 tidy/build/test，失败按原字节回滚。schema v1 继续 fail-closed，也不提供自动项目/存量数据库迁移；v2/v3/v4 项目在内存中只读转换为当前 schema v5 后参与检查与升级，v0.4.x 生成项目仍只支持“重新生成 + 人工迁移”。安全修复只保证当前 0.13.x 的最新 patch；0.x 跨 minor 不承诺升级兼容，当前裁定见 [升级](../UPGRADING.md) 与 [ADR 0003](../adr/0003-upgrade-support-window.md)。

三个预设都从**当前主代码仓库**按 import 闭包裁剪，而不是维护独立的模板树：

- `minimal` — 0 能力，只保留最小内核，默认不选择基础服务。`internal/platform`/`internal/shared`/`config`/`contract` 都不依赖能力，唯一耦合点曾是与能力 domain 共享的种子模型，现已抽到 `internal/platform/seedmodel`。默认生成项目不含数据库/Redis 客户端、数据库 SQL 测试夹具、`internal/e2e`、Dockerfile 或 `deploy/` 部署资产，配置也不含 `db`/`redis`/`id`/`ratelimit`/`capabilities` 段；无数据库时 CLI 不注册 `migrate`/`seed`，Makefile 也不生成数据库目标，`conf/rbac_model.conf` 只在 `access` 能力存在时生成；0 能力项目还不复制能力端口与系统角色定义（`contract/ports.go`、`contract/systemroles.go`）、`assembly/context_auth.go`，以及能力错误码、错误文案和响应映射（`shared/{errors,i18n,response}/capability.go`）。显式 `--services` 会独立生成真实基础服务接线：`db` 带 `container_db`/空迁移 catalog/`migrate` 命令，`redis` 带真实 Redis 客户端与配置段，`kafka`/`rabbitmq`/`s3` 带对应内核客户端、配置段和所需 Compose/K8s/Helm 资产，不生成能力表、路由或迁移。`init-secrets.sh` 只在有数据库、认证类能力或 `observability` 组件时复制；lean 配置裁掉 no-op 的 `server.rate_limit_*` 与没有 Redis 消费者的 `security.idempotency_*`，无数据库时也不校验 `id.worker_id`。显式选择 `observability` 时，`minimal` 的默认运行时从 `lean` 自动提升为 `standard`，因为观测栈需要 OTel/reporter/metrics 消费者；显式 `--runtime=lean` 仍会拒绝该组合。生成项目统一带 `.dockerignore` 和按实际能力渲染的 README；Docker builder 与仓库一致固定 `golang:1.27.5-alpine`，Compose 项目名由项目名派生，`make up`/`make up-observability` 会先自动补齐 secrets，`make clean` 只移除空的 `logs/`；`init-secrets.sh` 的卷探测和 Secret 目标显式使用 Compose 项目名，`up-observability` 会初始化观测凭据并调用 `observability.sh start`。根路径服务自述按 `apidocs`/`observability`/运行时形态裁剪。默认 `go build`、`go test`、`go run` 都不需要外部服务，`GET /api/v1/ping` 由内核提供。
- `auth` — `user` + `access` + `auth`（含 `tenant` 编译闭包），有效基础服务为 `db`（默认 mysql 方言）+ `redis`，支持级别 `certified`。生成 MySQL/Redis 客户端、迁移与默认 Compose（`deploy/compose/`、`deploy/docker/Dockerfile`），不生成 K8s/Helm/observability；需要其他目标时通过 `--deploy` 指定。`--preset=auth --with=mfa` 追加能力并保持 auth 默认生成策略；`--preset=auth --services=db:postgres` 或预设未隐含的额外服务使有效键偏离预设，降为 `experimental`（auth 已隐含 redis，故 `--services=redis` 仍匹配 auth）。
- `full` — 全部 24 个能力 + 完整驱动集（`s3`/`local`、`kafka`/`rabbitmq`/`redis`、`cache:redis`/`cache:memory`、`excel`/`csv`），有效基础服务含 `db`、`redis`、`kafka`、`rabbitmq`、`s3`，支持级别 `validated`，默认生成 `compose,k8s,helm,observability` 全套部署资产。`--with` 的缺省驱动只取首个，无法表达完整驱动集，因此 `full` 改成从 `internal/profiles/full/assembly.go` 派生；AWS SDK 只出现在 `internal/platform/s3client` 与 `storage` 适配层。

预设只是裁剪起点：manifest 只在最终请求精确匹配官方模板条目时记录 `selection.template`/`template_version`（`--with` 得到等价集合时也匹配），否则为空；`jimu capability add` 只拒绝已退役的 `basic-api`/`auth-api`，预设项目可以继续加能力。由已退役模板生成的项目执行 `jimu upgrade` 直接硬失败（`ErrRetiredTemplate`），不提供迁移命令。

预设的门禁按「需不需要 Docker」分工，避免重复执行：

- `CI (PR)` 的 race 分片跑 `TestPresetBudgets`（读 `budgets.json` 实测 minimal/auth/full 三份生成树）与 `TestMinimalPresetStartsWithoutDependencies`（两种 env 下起真实进程验 `/livez`、`/readyz`、`/api/v1/ping`）。它们不需要 Docker，因此每个 PR 都有覆盖 —— 包括不触发 `CI (Scaffold)` 的 `feature/*`。
- `make test-scaffold-official`（`CI (Scaffold)` 的 official 档）跑 `TestAuthPresetEmptyDatabaseEndToEnd`、`TestOfficialPresetAudit` 与 `TestAuditInitSecretsUsesComposeProjectName`：前者需要裸 MySQL/Redis 容器；`TestOfficialPresetAudit` 生成 minimal/auth 两棵真实项目树并检查构建、Compose 与 Secret 接线；`TestAuditInitSecretsUsesComposeProjectName` 用假 docker 钉住卷探测使用 Compose 项目名。它们在 race 分片里会被 `requireHeavyMatrix` 直接 skip，只能在这里跑。`TestPresetBudgets` 与 `TestMinimalPresetStartsWithoutDependencies` 不需要 Docker，已在 CI (PR) 的 race 分片里全量跑过，放进来只会重复。

`make test-scaffold-matrix` 保留为 full 档，继续覆盖全部 `--with` 与内部 profile 的生成/构建/测试选区，在手动触发或夜间定时运行。

`make test-scaffold-audit` 是一次可重复的生成产物审计：同时生成默认 `minimal` 与 `auth --deploy=compose,observability`，检查两棵树的 `go build`/`go vet`/`go test`、Makefile/Compose/README 接线、`COMPOSE_PROJECT_NAME` 传播、`init-secrets.sh` 的卷探测和观测 Secret；它只需要 Docker CLI（`docker compose config`），不需要 Docker daemon。full 矩阵的 `invariants` shard 也会运行该审计。

官方门禁仍是 `release/*` 与 `dependabot/*` → `master` PR 的必需检查；full 只允许 `workflow_dispatch` 与夜间定时，不回到每个 PR。full 在全部 `--with`/内部 profile 选区之外增加固定、代表性的 pairwise 组合清单和 v0.5 upgrade fixtures。组合清单不遍历全幂集：每个用例最多请求两个代表性能力加必要的受保护中间件提供方，预算最多 10 个生成项目、2 个 CI shard，每个项目只做 build/vet，不承诺组合级 E2E；清单与上限的唯一事实源是 [`composition_matrix_test.go`](../../tools/generator/composition_matrix_test.go)。CI 的每个 shard 把耗时写入 step summary；显式运行时测试必须报告 `PASS`，`SKIP` 视为门禁失败，避免 full 在 CI 中静默跳过。

生成器从框架读取能力、profile、contract 和资产信息的唯一适配层是 [`tools/generator/frameworkmanifest`](../../tools/generator/frameworkmanifest)。适配层导出校验后的 manifest；计划、渲染、文件工作区和报告逻辑消费 manifest，不直接依赖框架内部包。唯一例外是叶子包 [`internal/capability`](../../internal/capability)：它只 import `internal/contract`，提供组合 resolver 与结构化诊断，不携带能力、形态或资产事实；`preflight` 复用该包以保持生成器与 `jimu check` 同一套组合规则。

manifest 记录项目选择、复制与模板动作、合并和重写规则、资产、测试裁剪、生成文件及摘要；它也是识别生成产物和 `jimu capability add` 增量更新的依据。当前 writer 只写 schema v5：在 schema v4 的 provenance、`composition` 与 `generation` 之外，新增 `selection.services`（仅显式基础服务规格，规范化排序去重）和 `composition.base_services`（显式 ∪ 能力/驱动需求的有效基础服务名，不含方言）；顶层 `user_owned` 记录用户自有路径前缀（当前所有生成项目为 `internal/business/`），这些路径不进 `generated_files`/`generated_file_sha256`；能力事实 `capabilities[].runtime_services` 改名为 `base_services`；`composition.contract_version` 为 `v0.2`。`selection.template`/`template_version` 只在实际匹配官方注册表时填写。`runtime` 取 `lean|standard`；省略时按 `standard` 解释，保持旧项目兼容。`composition` 是升级与诊断的事实来源，`--dry-run` 与 `jimu check` 的 support 也读取该字段；组合状态的完整定义见[能力组合](capability-composition.md)。生成时只写 `validity: valid`，支持级别使用 `certified|validated|experimental`，内部 profile 统一映射为 `experimental`。schema v2/v3/v4 只读：加载时先按各自 schema 校验 digest，再在内存中确定性转换为 v5。v4 无持久化 db 方言，只有有效服务含 `db` 且受管文件 `internal/platform/db/postgres.go` 在 manifest 列表且磁盘存在时才推断 `db:postgres`；无 DB 项目不因遗留文件开启 DB。writer 拒绝旧 schema，schema v1 继续 fail-closed。commit 只通过 `git rev-parse --verify HEAD^{commit}` 从框架根解析，因此普通 clone 与 linked worktree 使用同一路径；解析或 dirty 检查失败时在写目标前终止。生成文件哈希在 tidy、自检和配置合并后计算，排除 manifest 与报告自身。更新能力时，生成器根据新的选择重算产物，并保留受支持的用户配置合并规则。

`jimu new` 的生成策略由 `--tests=selected|all|none`、`--tools=auto|all|none`、`--runtime=lean|standard` 与 `--deploy` 控制。`minimal` 默认 `tests=selected`、`tools=auto`（无能力时只带 `logcheck`；有受门控能力时带 `checkcapabilities` 及其编译依赖）；`auth`/`full` 默认保留全部工具。`tools=none` 同时移除生成项目的工具目录和 Makefile 中的对应目标。`runtime=lean` 移除调度器、出站 HTTP 客户端、错误上报器、Prometheus 指标与依赖 `golang.org/x/time/rate` 的全局限流实现，只保留并发保护；`standard` 保留全部内核运行期组件。`minimal` 默认 `lean`，`auth`/`full`/`--with` 默认 `standard`；`lean` 不允许搭配声明能力，显式 `--deploy=observability` 时默认运行时自动提升为 `standard`（显式 `--runtime=lean` 仍拒绝），`capability add` 向 lean 项目添加能力时也自动提升为 `standard`。`--deploy` 接收 `compose`、`k8s`、`helm`、`observability` 的逗号组合，或 `all`/`none`；`minimal` 默认 `none`，`auth` 默认 `compose`，`full`/`--with` 默认 `all`。`deploy/` 是部署资产唯一入口；Dockerfile、compose 按组件渲染，K8s/Helm/observability 按组件复制，MySQL 能力派生备份资产。未选择数据库时，compose/k8s/helm 只保留 `init-secrets.sh`，数据库脚本不进入产物；观测脚本只在 `observability` 组件下生成。`generation.tools_mode` 记录用户模式，`generation.tools_resolved` 记录解析后的实际工具，`capability add` 在能力集变化后重算后者。运行时裁剪先在暂存树内执行一次容错 tidy，再按 `cmd/server`、`cmd/cli` 与显式工具入口计算多平台 package 闭包；`--no-tidy` 只跳过最后一次 tidy，闭包计算、裁剪、构建和门禁仍执行。`capability add` 与 `upgrade` 保留既有 `generation`（含 `deploy` 与 `runtime`）；v3 项目升级时使用保守默认，不因升级启用 Compose 或 TUI，也不移动旧部署文件。

项目先写入暂存目录，再执行依赖整理、构建和能力门禁自检；通过后才发布到目标路径。失败时清理暂存内容。`make check-templates` 检查生成模板与当前框架结构的一致性。

生成前由组合 resolver 校验硬依赖、冲突、端口、驱动、迁移 schema 依赖、表/迁移、基础服务配置段、中间件与 plan；诊断统一输出 `code`/`capability`/`path`/`message`/`fix` 并稳定排序，任一非法组合在创建暂存目录前终止，因此不会写目标目录。固定解析顺序和错误码见[能力组合](capability-composition.md)。`MountNone` 的无路由能力（`breach`、`cache`、`encryption`、`grpc`、`notification`、`outbox`、`search`、`storage`、`ws`）不参与受保护中间件提供者要求，因此 `--with=cache:redis,storage:local` 不再被误报缺 provider；真正有 `RegisterHTTP` 受保护路由的组合仍必须恰好有一个提供者。`jimu new --dry-run`/`--report` 的 probe 使用静默 logger，不再输出与实际产物矛盾的 Redis 降级告警；真实 Wire 错误仍返回。`jimu check <dir>` 对已有项目的 `.jimu/manifest.json` 复用同一预检，并进一步报告受管文件漂移、当前/目标版本、升级可用性、旧配置键诊断和下一步命令；`--deep` 只在私有临时副本中运行配置、build 和 test。`--with` 与预设路径都经过该预检；支持级别按最终有效键匹配注册表，而不是一律标记 `experimental`。

### 用户扩展钩子与 `user_owned`

每个生成项目都渲染 `internal/business/business.go` 作为用户自有 seed，并在 profile 的 `Assembly` 中设置 `Extension: business.Register`；`assembly.Run` 在能力 Wire 完成后、Seed/Bootstrap 之前调用该钩子，钩子错误包为 `extension: …` 并回收容器后终止启动。扩展模块使用 `MountSelfManaged`（不要求框架受保护中间件提供者），不进入 catalog、能力解析集、`capabilities.enabled`、`/capabilities`、权限、迁移或支持级别匹配；生成的 profile 仍按 `BaseServices` 构造内核容器，因此扩展可经 `ctx.DB()`/`ctx.Redis()` 等访问已启用的内核客户端。

`internal/business/` 写入 manifest 的 `user_owned`。阶段写入与 `capability add` 过滤该前缀，seed 仅在目标缺失时写入；`upgrade` 的规划与事务同样排除 `user_owned` 路径：用户修改、额外文件不产生 `conflict`，也不被覆盖或删除，缺失的 seed 仅在路径不存在时补写，路径被目录或非普通文件占用等非普通文件冲突失败并回滚。`jimu check` 对缺失 seed 输出 `user_owned_seed_missing` 警告，不把用户自有内容当受管文件漂移。扩展代码遵守生成项目约定：`gofmt`，以及生成时未用 `--tools=none` 时的 `make lint`（golangci-lint）和保留 `logcheck` 工具时的 `make check-log-usage`（结构化日志），HTTP 响应使用统一响应封装并保持租户隔离。

### CLI 直接模式与 TUI

CLI 的默认产品形态是可直接脚本化的 Cobra 命令，TUI 只是同一动作层的交互外壳。两者共用 `internal/cli/actions`，TUI 不通过 shell 回调自身。入口规则：

| 场景 | 行为 |
|---|---|
| 无参数 `jimu`、无目录 `jimu new`、显式 `jimu tui` | 在 TTY 中打开 TUI |
| 带完整参数的命令 | 直接执行，不进入 TUI |
| `--no-tui` 或 `JIMU_NO_TUI=1` | 强制直接模式 |
| 非 TTY、CI、重定向 | 永不启动 TUI；无参数时打印 help 或返回用法错误 |

生成项目由 manifest 的 `generation.cli_ui` 控制：`both` 同时编入直接命令和 `cmd/cli/tui.go`，`direct` 只保留直接命令。`minimal` 与仅 `--services` 的请求默认 `direct`，避免把 Bubble Tea 和 lipgloss 依赖带回最小项目；`auth`、`full`、`--with` 与显式 `--preset --with` 默认 `both`，显式 `--cli=direct` 可收缩依赖。TUI 代码不进入 `cmd/server` 的 package 闭包，因此不增加服务二进制。`upgrade` 原样携带 `cli_ui`，旧 schema 项目的保守默认保持 `direct`。

`jimu new` 的 TUI 按“模板 → 项目信息 → 确认”分步，首屏只暴露模板选择；目录和模块字段带焦点条、闪烁光标和示例提示，数据库/测试/工具/运行时用左右键单选，部署组件用空格多选，高级选项默认折叠。生成阶段用动画进度反馈，避免长任务看起来卡住；成功后展示结果并自动退出，失败则保留错误页。TUI 状态同时使用符号、文字和颜色，不依赖红绿二色。`--no-color` 或非空 `NO_COLOR` 会关闭全部 ANSI 样式；非 TTY 的直接命令输出也保持无 ANSI。

### 新建项目流程

```mermaid
flowchart TD
    CLI[jimu new] --> F[frameworkmanifest 读取框架事实]
    F --> D[构造并校验 manifest]
    D --> P[plan 生成确定性动作计划]
    P --> T[workspace 建暂存区并执行 copy/render/rewrite]
    T --> M[go mod tidy]
    M --> C[build + check-capabilities 自检]
    C -->|通过| W[写 manifest 与报告]
    W --> I[发布到目标目录]
    C -->|失败| E[返回错误并清理暂存区]
```

### 增量追加流程

```mermaid
flowchart TD
    CLI[jimu capability add] --> L[读取并校验现有 manifest]
    L --> X[resolver/preflight 并导出新选择]
    X --> P[plan 与暂存重渲染]
    P --> M[合并配置并计算托管文件差异]
    M --> B[备份将改变的文件]
    B --> I[逐文件安装新增或变化的产物]
    I -->|成功| D[完成 manifest 与文件写入]
    I -->|失败| R[恢复已备份文件]
```

新增能力复用与 `jimu new` / `jimu check` 相同的组合 resolver 和 preflight：硬依赖必须已经在项目装配集中或写在同一批次里（`capability add a,b,c` 整批校验一次），不会静默追加依赖；冲突、端口、驱动、迁移、基础服务配置和中间件问题都在创建暂存目录或写目标文件前失败。组合结果保留既有 `requested` / `auto_added`、驱动、显式 `selection.services` 与 db 方言，并按新需求重算 `composition.base_services`，以 schema v5 写回；`generation` 的测试模式、部署组件、运行时和 CLI 形态保持不变，只按新能力集重算 `tools_resolved`（lean 项目加入能力时自动提升为 `standard`）。未使用 `--force` 且项目 manifest 摘要已变化时，追加操作拒绝继续。

更新仅安装生成器管理的差异文件，并保留现有配置值；落盘复用 `jimu upgrade` 的 manifest 事务：先备份所有受影响文件，逐文件安装，manifest 最后写入，任一失败按原字节恢复。该增量追加流程不执行新建项目使用的 `go mod tidy` 和构建自检，支持级别保持 `experimental`。预设项目是裁剪起点，可以继续 `capability add`；只有已退役的 `basic-api` / `auth-api` 项目会被拒绝。

### 显式升级规划

`jimu upgrade` 是独立的显式升级入口，不复用 `capability add` 或隐式重生成。规划阶段只读：读取现有 manifest（v2/v3/v4 在内存转换为 v5，v4 按受管 DB 驱动文件推断 postgres 方言），从完整生效请求重建当前框架下的目标 manifest：`composition.requested`（或旧 manifest 的声明集）+ `composition.drivers` + `selection.services` + 有效 db 方言 + `generation` + `shape`；模板名只作为精确匹配后的标识，不再作为唯一重放来源。`generation` 原样带入目标请求，不因升级把旧项目扩成 Compose/TUI。随后把目标产物渲染到系统临时目录；启用 `runtime_closure` 的目标先做容错 tidy，再按运行时入口裁剪并做最终 tidy。项目已有 `docs/profiles/generated-report.md` 时，在同一暂存树重算报告并纳入比较。旧项目配置中的 `queue.kafka.brokers`、`queue.rabbitmq.url`、`storage.{endpoint,region,bucket,access_key,secret_key,path_style}` 会作为 `legacy_config_key` warning 报告，提示改用 `kafka.*`/`rabbitmq.*`/`s3.*` 顶层键；升级不静默改写用户配置，旧项目也不会因新基础服务模型被自动扩成多服务项目。规划器比较三份事实：manifest 的 `generated_file_sha256` 基线、项目当前文件、目标模板产物（含重算后的报告）。

| 分类 | 判定 | 动作 |
|---|---|---|
| `untouched` | 本地与目标都等于基线（或本地已与目标一致） | 不安装 |
| `modified` | 本地等于基线，目标模板变化 | 安装目标产物 |
| `conflict` | 本地偏离基线（修改、删除、路径被非普通文件占用），或目标新增路径已被本地文件占用 | 保留本地，报告路径和原因 |
| `new` | 目标模板新增，本地不存在 | 安装 |
| `deleted` | 目标模板不再生成基线文件；本地副本保持原状，不自动删除 | 不安装、不删除 |

`--dry-run` 输出完整分类报告；`--check` 复用同一报告，存在 `conflict` 时退出非 0。两者都不写项目目录，临时目录中的目标渲染和 `go mod tidy` 在报告结束后清理。`--json` 从同一报告输出稳定 schema `v1`；`--diff` 物化 local→target 文本差异，二进制只保留元数据。两个 flag 只允许用于只读模式。

### 显式升级事务

不带 `--dry-run` / `--check` 的 `jimu upgrade` 执行写入事务：先按规划器结论拒绝冲突，再把每个将改变的路径（含 manifest，以及可能被 tidy 改写的 `go.mod`/`go.sum`）备份到项目外的临时目录；随后逐文件安装目标产物，受支持配置在暂存副本里以项目现有段值为底合并。安装完成后在同一项目上执行 `go mod tidy`、`go build ./...` 与 `go test ./...`（`--no-tidy` 只跳过规划临时副本的 tidy，不跳过这里的验证）；任一安装、验证或 manifest 写入失败都按原字节恢复所有已触碰文件并删除本次新增的空目录。

验证通过后才写入新 manifest：重新计算 `generated_files` 的最终哈希（覆盖 tidy 产生的变化），记录当前框架 provenance 与组合块，并重新计算 digest。文件与 manifest 都没变化时事务不做任何写入，也不重复跑验证。`conflict` 绝不静默覆盖；`deleted` 不自动删除用户目录中的文件，只从后续 manifest 基线中移除。

升级发布门禁不再依赖固定的 v0.5 快照：模板退役后无法再用旧模板渲染目标树，`tools/generator/upgrade_fixture_test.go` 改为现场生成 `auth` 预设作为 fixture，覆盖 untouched、用户修改判冲突、用户自有文件保留、用户删除、模板删除、重复升级和验证失败回滚。`TestUpgradeRejectsRetiredTemplates` 单独钉住旧模板的硬失败路径。`make test-scaffold-upgrade` 运行该门禁，完整 `make test-scaffold-matrix` 也包含它。

## 关键决策

- **profile 不负责缩小框架 `go.mod`。** 它通过 Go import 图改变服务构建闭包；真正拥有独立依赖清单的是 `jimu new` 生成的项目。
- **运行时开关不能补入未编译代码。** `capabilities.enabled` 只控制当前 profile 已编入的能力集合，保持构建期和运行期职责清晰。
- **生成器通过 manifest 适配框架事实。** 仅 `frameworkmanifest` 读取框架内部结构，生成步骤消费校验后的 manifest；`internal/capability` 作为只依赖元数据 contract 的叶子例外，提供共享的组合 resolver/诊断。CLI/生成器读取 [internal/capmeta](../../internal/capmeta/meta.go)、[internal/catalogmeta](../../internal/catalogmeta/catalog.go) 与 [internal/profiles/meta](../../internal/profiles/meta/meta.go) 的纯元数据，不链接 `assembly`/`profiles/active` 或能力运行时实现；运行期 `contract` 包对元数据做类型别名以保持兼容。内部包调整的影响集中在适配层与这些元数据包。
- **生成结果先验证再发布。** 暂存目录承载依赖整理、构建和能力门禁自检；验证通过后才写入目标路径。
- **Manifest 是生成计划和更新识别的共同契约。** 计划不直接探测框架包；manifest 校验动作有效性后，渲染层执行它描述的操作。这样读取框架内部事实与写文件事务能分别测试。
- **增量更新只管理已生成文件。** manifest 保存生成文件集合、摘要与合并规则，更新对受管理产物计算变更；这保留受支持的配置合并，同时为覆盖风险提供显式 `--force`。
- **官方模板与内部 profile 是两套产品契约。** 模板定义对外承诺、硬预算和端到端验收；profile 仍只描述 Jimu 服务二进制的编译期组成。两者可共享能力声明，但不能互相替代。
- **基础服务是内核契约。** `--services` 只选择内核拥有的 `db`/`redis`/`kafka`/`rabbitmq`/`s3` 连接器与部署资产；能力与驱动通过 `BaseServices` 声明需求，生成器取并集，不把服务名混入能力解析。
- **支持级别由最终有效选择决定。** 只有能力集、最终驱动、有效基础服务与 db 方言键精确命中原生预设的组合才获得 `certified`/`validated`；`--with` 等价集合或预设已隐含的 `--services=redis` 不改变级别，额外能力/未被预设隐含的服务/不同方言降为 `experimental`。

## 约束与不变量

仓库为双 module：根模块 `jimu` 与 `tools/` 下的 `jimu/tools`（模块路径 `jimu/tools`）；依赖方向只有 `jimu/tools → jimu`，根模块不 import `jimu/tools`。CLI、生成器、overlay 与报告工具位于 tools 模块，开发命令使用 `go -C tools ...`；生成项目仍是单 module，不携带嵌套 `go.mod`/`go.sum`。profile 选择必须只通过 active 选点进入服务构建；registry 留在工具侧。生成器读取框架内部事实只经 `frameworkmanifest`（以及只依赖 contract 的 `internal/capability` 叶子包），其余生成逻辑消费 manifest。服务 profile 不改变框架 `go.mod`；只有独立生成项目可以整理自身依赖。默认 CLI 路径执行自检，绕过自检的选项只留给受控测试调用方。生成器写 manifest 只写 schema v5；读取 v2/v3/v4 只在内存转换，schema v1 继续 fail-closed。无 HTTP 路由的能力必须声明 `MountNone` 且不得实现 `RegisterHTTP`。更改组成、复制规则或预算时同步更新对应门禁和本文，不在 README 重复内部裁剪算法。

## 实现映射

- Profile：[internal/profiles](../../internal/profiles)、[tools/profileoverlay](../../tools/profileoverlay)
- 项目生成：[tools/generator](../../tools/generator)、[frameworkmanifest](../../tools/generator/frameworkmanifest)
- 契约与事务：[manifest model](../../tools/generator/manifest/model.go)、[manifest validation](../../tools/generator/manifest/validate.go)、[workspace staging](../../tools/generator/workspace/stage.go)
- 升级规划与事务：[upgrade classifier](../../tools/generator/upgrade/classify.go)、[upgrade facade](../../tools/generator/upgrade.go)、[workspace transaction](../../tools/generator/workspace/upgrade.go)
- 增量追加：[add facade](../../tools/generator/add.go)、[framework manifest export](../../tools/generator/frameworkmanifest/export.go)、共享 [workspace transaction](../../tools/generator/workspace/upgrade.go)
- 验证：`go -C tools test ./generator/...`、`go -C tools test ./composereport/...`、`go test ./...`（root 模块）、`jimu check <generated-dir>`、`jimu upgrade <generated-dir> --dry-run`、`make profiles-check`、`make check-capabilities`、`make test-scaffold-official`、`make test-scaffold-audit`、`make test-scaffold-composition`、`make test-scaffold-upgrade`、`make test-scaffold-matrix`
- CLI 参数和操作示例见 README「[生成项目](../../README.md#生成项目jimu-new--jimu-capability-add)」；能力声明和运行时装配见[能力架构](capability-architecture.md)。
