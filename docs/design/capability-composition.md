# 能力组合设计

## 背景与范围

Jimu 的脚手架只从固定 catalog 选择能力，不接入第三方能力或插件源。组合阶段要把用户请求的任意子集解析成一份自洽的装配事实，并在写入目标目录前拒绝未知能力、缺失依赖、冲突、端口、驱动、迁移、运行时服务和中间件问题。

本文定义固定 catalog 子集的组合契约、解析顺序、诊断、状态和持久化规则。具体能力清单、驱动、迁移路径和错误文案由代码与门禁派生，不在本文复制完整清单。

非目标：运行时动态加载能力、跨框架版本的插件协议、固定 catalog 的全幂集兼容承诺，以及生成项目的存量数据库迁移。

## 设计目标与非目标

设计目标：

- 任意请求子集都得到确定性结果，重复解析不改变顺序、驱动或状态。
- 同一套组合校验（resolver + preflight）服务 `jimu new`、`jimu check`、`jimu upgrade` 和 `jimu capability add`。
- 非法组合在创建暂存目录或写入目标之前失败，并给出可定位、可修复的诊断。
- 结构合法性与官方支持级别分开表达，不用“能生成”暗示“已认证”。

非目标：让所有合法子集都获得官方 E2E、预算或升级承诺；把组合器做成运行时控制面。

## 设计方案

### 契约声明

能力根包在 [`contract.Descriptor`](../../internal/contract/capability.go) 中声明组合所需事实：

| 字段 | 组合含义 |
|---|---|
| `Requires` | 硬依赖；解析时补齐闭包。 |
| `Conflicts` | 不能同时启用的能力名；声明本身必须非空、不自引用、不重复且目标已知。 |
| `Provides` / `Consumes` | contract 端口的提供与消费关系；`Consumes.Required` 表示缺失提供方即非法。 |
| `Drivers` / `DriverSpecs` | 能力支持的驱动，以及选中驱动后额外需要的内核基础服务（`BaseServices`）。 |
| `MigrationSchemaDeps` | 本能力迁移依赖的其他能力 schema。 |
| `Owns` | 本能力拥有的表；每张表只能有一个所有者。 |
| `BaseServices` | 启动所需内核基础服务：`db`、`redis`、`kafka`、`rabbitmq`、`s3`；生成器据此推导配置、Compose 与诊断。 |
| `Mount` | 路由挂载方式；`MountNone` 表示无 HTTP 路由、不参与受保护中间件提供者要求。 |
| `ProtectedHTTPMiddleware` | 受保护路由链的 primary/fallback 提供方式。 |

声明级不变量由 `make check-capabilities` 校验：未知/自引用/重复冲突、全仓重复提供方、每个形态内必需消费者缺失、非法驱动声明，以及 `MountNone` 能力不得实现 `RegisterHTTP`。组合级规则由 resolver 和生成前 preflight 执行。

### 选择模型与基础服务

`jimu new` 的请求由三层正交输入组成：能力选择（`--preset` 为宏，`--with` 叠加能力或替换驱动；`--profile` 是隐藏兼容别名）、基础服务（`--services`，`--db` 为隐藏兼容别名）与生成选项（`--deploy`/`--runtime`/`--cli`/`--tests`/`--tools`）。能力解析只产出 requested/resolved/auto_added 与驱动；服务不进入能力解析，也不触发 `capabilities.enabled`。

- `--services` 只接受规格 `db`、`db:mysql`、`db:postgres`、`redis`、`kafka`、`rabbitmq`、`s3`，规范化排序去重（裸 `db` → `db:mysql`）；未知规格、空元素或冲突的 db 方言在写盘前报错。`--with` 中出现服务名会按 unknown capability 拒绝并提示改用 `--services` 或对应驱动。
- `selection.services` 只保存**显式**服务规格；`composition.base_services` 保存有效抽象服务并集（显式 ∪ 能力 `BaseServices` ∪ 所选驱动 `BaseServices`），不含方言。db 方言由显式 `db:<dialect>` 决定（否则默认 `mysql`），并同步 `search` 方言驱动。
- 路由缺失的能力声明 `MountNone`；preflight 的中间件诊断只要求 `Normalized() == MountProtected` 的能力有唯一提供者。
- 0 能力 + `--services` 是合法底座请求：显式基础服务决定真实客户端、配置段、空迁移 catalog/CLI migrate、Compose/K8s/Helm 与备份资产；能力表、路由与迁移仍只由能力声明产生。

### 状态模型

组合状态使用两个正交维度，定义在 [`internal/contract/composition.go`](../../internal/contract/composition.go)：

| 维度 | 取值 | 含义 |
|---|---|---|
| `validity` | `valid` / `invalid` | 是否通过静态组合规则；只表示结构合法性。 |
| `support` | `certified` / `validated` / `experimental` | 官方支持程度；不因组合合法自动获得。 |

支持级别的当前含义：

| 级别 | 适用范围 | 承诺 |
|---|---|---|
| `certified` | 有效选择键精确匹配 `minimal` 或 `auth` 官方预设 | 固定契约、硬预算、端到端验收和发布阻断门禁。 |
| `validated` | 有效选择键精确匹配 `full` 预设 | 通过完整发布门禁，但不承诺与 `certified` 相同的组合级稳定性。 |
| `experimental` | 其他组合（含 `capability add` 后的项目） | 允许生成/追加并通过组合预检，但不承诺组合稳定性、预算、E2E 或升级兼容。 |

支持级别按“能力集（排序）+ 每个能力的最终驱动集（排序）+ 有效基础服务集合（排序）+ 有效 db 方言”匹配注册表，`generation` 选项不参与。来源与写法不影响匹配：`--with=user,access,auth` 与 auth 默认键一致仍匹配 `auth`，`--preset=auth --services=redis`/`--db=mysql` 仍匹配 `auth`（auth 已隐含 redis）；额外能力、预设未隐含的额外服务或 `--db=postgres` 偏离预设降为 `experimental`。`selection.template`/`template_version` 使用同一匹配键，仅命中官方条目时填写。非法组合仍可携带支持级别用于报告；合法组合也不一定是 `certified`。内部 profile 只服务 Jimu 自身构建，其 manifest 的 `selection.support` 保持 `internal`，`composition.support` 映射为 `experimental`。

### 解析顺序

resolver（[`internal/capability/compose.go`](../../internal/capability/compose.go)）按固定阶段解析：

1. 输入校验：空能力名、未知能力、重复请求、未知驱动键。
2. 硬依赖闭包：新建项目时补齐并记录 `auto_added`；检查已有项目时只报告缺失依赖，不静默补入。
3. 冲突：只检查已选中的能力对。
4. `Provides` / `Consumes`：重复提供方和必需消费者缺失。
5. 驱动：校验选择、补默认驱动（仅新建路径），并把驱动级 `BaseServices` 并入有效基础服务。
6. 迁移 schema 依赖：检查覆盖并按规则携带迁移能力。
7. 表与迁移：表所有权唯一、迁移文件唯一、拥有表必须有迁移。
8. 基础服务/配置：preflight 把有效基础服务映射到顶层配置段，并检查 manifest 的合并事实。
9. 中间件：存在 `MountProtected` 能力时必须恰好有一个 primary，或没有 primary 时恰好有一个 fallback；`MountNone`/公开路由不要求提供者。
10. plan：调用方校验 manifest 能生成确定性执行计划。

前七个阶段由 `capability.Compose` 完成，运行时配置和中间件阶段由 [`tools/generator/preflight`](../../tools/generator/preflight/preflight.go) 追加，plan 阶段由生成器执行；`jimu check` / `jimu upgrade` 会把 plan 失败转成诊断，`jimu new` 直接失败。任一阶段可返回部分结果，便于一次报告多条诊断。

### 诊断

每条诊断包含 `code`、`capability`、`path`、`message` 和 `fix`，并按阶段、能力、路径、错误码、消息稳定排序。稳定错误码当前包括：

| 阶段 | 错误码 |
|---|---|
| 输入 | `unknown_capability`、`duplicate_capability` |
| 依赖闭包 | `missing_dependency` |
| 冲突 | `conflict` |
| 端口 | `duplicate_provider`、`missing_provider` |
| 驱动 | `unknown_driver`、`missing_driver` |
| 迁移 schema | `missing_migration_schema_dependency` |
| 表/迁移 | `duplicate_table_owner`、`missing_migration`、`duplicate_migration` |
| 基础服务/配置 | `unknown_runtime_service`、`missing_runtime_service_config`（兼容历史错误码名，语义为 `BaseServices`） |
| 中间件 | `middleware_provider_missing`、`middleware_conflict` |
| plan | `invalid_plan` |

错误码的完整定义以 [`internal/capability/diagnostic.go`](../../internal/capability/diagnostic.go) 为准；新增错误码必须同时有阶段、稳定排序和表驱动测试。

### 持久化

生成器只写 schema v5 manifest。`composition.contract_version` 为 `v0.2`，`composition` 记录 `requested`、`resolved`、`auto_added`、驱动、`base_services`、`validity` 与 `support`；`selection` 记录 `services`（仅显式基础服务规格，排序去重）；能力事实使用 `capabilities[].base_services`；顶层 `user_owned` 记录用户自有路径前缀（当前为 `internal/business/`），这些路径不进受管摘要、不参与冲突判定。上述字段是升级和诊断的事实来源。

manifest 校验保证：

- `composition.resolved` 与 `selection.capabilities` 的集合一致。
- `requested` 和 `auto_added` 都是 `resolved` 的子集，且两者不重叠。
- `drivers` 的键必须属于 `resolved`。
- `selection.services` 与 `composition.base_services` 使用已登记的规范值并排序去重；`base_services` 等于显式服务种类、能力 `BaseServices` 与驱动 `BaseServices` 的并集。
- `contract_version`、`validity` 和 `support` 必须是已定义值；`template`/`template_version` 只在有效键命中官方条目时非空。

生成时只写 `validity: valid`；非法组合不会产生目标目录。schema v2/v3/v4 只读：加载时先按各自 schema 校验 digest，再在内存确定性转换到 v5。v2/v3 按历史规则补全 `composition`/`generation`；v4 没有持久化 db 方言，只有有效服务含 `db` 且受管文件 `internal/platform/db/postgres.go` 在 `generated_files` 中且磁盘存在时才推断 `db:postgres`（并同步把模板/支持级别归为 `experimental`），含 DB 但无该文件按 mysql，无 DB 项目不因遗留文件开启 DB。writer 拒绝旧 schema；schema v1 继续 fail-closed。需要判断当前组合是否仍然合法时，应重新运行 resolver，而不是依赖旧 schema 推导值。

`selection.support` 保留历史的 `official` / `experimental` / `internal` 取值；组合状态以 `composition.support` 的 `certified` / `validated` / `experimental` 为准。`jimu check` 和 `--dry-run` 读取后者。

### 入口行为

| 入口 | 组合输入 | 校验 | 写行为 |
|---|---|---|---|
| `jimu new` | `--preset`、可叠加的 `--with`、`--services`（`--profile`/`--db` 为隐藏别名） | 预设展开 + `--with` 叠加走 resolver，显式服务并入有效基础服务；执行 preflight + 生成项目 tidy/build/自检 | 通过后才发布目标目录；支持级别与模板身份按有效键匹配注册表，额外组合标记 `experimental`。 |
| `jimu check` | 已有 `.jimu/manifest.json` | 执行组合 preflight/plan，并以同一 upgrade planner 检查受管文件、目标版本和 conflict | fast 只读；受管文件漂移/升级/conflict 为 warning，非法组合退出非 0；`--deep` 只在临时副本运行配置、build、test。 |
| `jimu upgrade` | manifest 的完整生效请求：`composition.requested` + 驱动 + `selection.services` + 有效 db 方言 + `generation` + `shape`（模板只作精确匹配标识） | 按生效请求重建目标 manifest；执行 preflight 和 plan；旧配置键给 warning 诊断 | `--dry-run` / `--check` 只读；默认事务备份、安装、验证并在失败时回滚。 |
| `jimu capability add` | 已有项目的生效声明集 + 本批次（逗号分隔）的能力 | 严格依赖闭包（不自动补依赖；依赖须已在项目或同批次内）、resolver、preflight | 复用 upgrade 的 manifest 事务；`--driver` 可指定新增能力的驱动，省略取首个声明驱动；保留显式服务、方言与 generation；不执行 tidy/build；支持级别保持 `experimental`。 |

预设项目可以继续用 `jimu capability add` 追加能力；只有已退役的 `basic-api` / `auth-api` 项目会被拒绝。`jimu check` 是框架仓命令，不复制进生成项目。

### 升级语义

`jimu upgrade` 是显式 opt-in，不做隐式重生成。规划阶段以 manifest 的 `generated_file_sha256` 为基线，把 manifest 记录的选择集按当前框架渲染到系统临时目录，再与项目当前内容做三方比较：

- `untouched`：不动作。
- `modified`：安装目标产物。
- `conflict`：本地已偏离基线（修改、删除或路径被占用）；绝不覆盖，事务在写盘前中止。
- `new`：安装目标新增文件。
- `deleted`：保留本地副本，不自动删除，只从后续 manifest 基线移除。

默认事务先备份所有将改变的文件（含 manifest 和可能被 tidy 改写的 `go.mod`/`go.sum`），逐文件安装；受支持配置按 manifest 的 `merges.strategy=sections` 以项目现有段值为底合并；随后执行 `go mod tidy`、`go build ./...` 和 `go test ./...`。任一安装、验证或 manifest 写入失败都按原字节恢复。成功后才写回新 manifest 的最终文件哈希与组合块；文件和 manifest 都没变化时不重复验证，重复执行幂等。

发布门禁不再依赖固定的 v0.5.0 快照：fixture 现场生成当前预设，覆盖 untouched、用户修改冲突、不在 `generated_files` 的普通用户文件保留（不依赖 `user_owned` 路径规则）、模板删除、重复升级与失败回滚；已退役模板（`basic-api`/`auth-api`）直接硬失败。`--with`、`--services` 等非官方精确匹配组合是 `experimental`，升级不获得与官方预设相同的兼容承诺；已有数据库 schema 不在升级范围内。`jimu check`/`upgrade` 只对旧配置键给出 `legacy_config_key` warning，不会静默改写用户配置。

### 生命周期诊断

`jimu check` 与 `jimu upgrade --check` 读取同一 upgrade plan。`check --json` 使用 schema version 1 输出 summary、`services`/`base_services`/`db_dialect`、稳定排序的诊断（含 `legacy_config_key`）、受管文件、upgrade 和 deep 结果；该 JSON 不含时间戳。`upgrade --check --json --diff` 使用 schema `v1` 输出同一计划的条目与诊断，manifest baseline 只提供哈希，不伪造三方正文。

受管文件出现 `modified`、`missing` 或 baseline 缺失时，`check` 输出 warning 和修复建议；非法 manifest、非法组合、无法形成 upgrade plan 或 deep 失败输出 error 并退出非 0。deep 在私有临时副本中串行执行配置校验、`go build ./...` 和 `go test ./...`，不调用 Make、业务脚本或项目内写入流程。

本地实验口径和 v0.8.0 基线见 [EXPERIMENTS](../EXPERIMENTS.md) 与 [experiments/v0.8.0](../experiments/v0.8.0.md)。实验只做本地显式采集，不上传数据，不作为 CI、生产或真实项目采用证据。

## 关键决策

- **写前失败。** 组合、预检或 plan 非空时不得创建目标目录或修改项目。
- **同一套规则。** `new`、`check`、`upgrade`、`capability add` 复用同一 resolver 和诊断，不按入口维护第二份组合逻辑。
- **合法与支持分离。** `validity` 只回答结构是否自洽，`support` 只回答官方承诺程度；二者不能互相推导。
- **新建补齐、存量严格。** `jimu new` 可以记录自动补齐的硬依赖；检查已有项目时缺失依赖只报告，避免掩盖 manifest 已分叉的事实。
- **manifest 是事实来源。** 组合结果持久化到 schema v5（含显式 `selection.services` 与 `composition.base_services`，以及记录用户自有路径的 `user_owned`），升级和诊断从完整生效请求重放；schema v2/v3/v4 只读转换为 v5，schema v1 fail-closed。
- **用户文件优先。** 冲突绝不覆盖，删除不自动同步；升级事务只触碰生成器管理的路径。
- **支持级别由有效键决定。** 只匹配官方预设能力/驱动/有效服务/db 方言键的组合获得对应级别；等价 `--with` 不降级，额外能力、预设未隐含的服务或不同方言降为 `experimental`；`capability add` 组合不会冒充预设。固定 pairwise 矩阵是回归网，不是支持级别提升。

## 约束与不变量

- 任何生成、检查或升级路径都不得绕过 resolver/preflight。
- 诊断顺序必须稳定；同一输入重复解析必须得到相同 `requested`、`resolved`、`auto_added`、驱动和服务集合。
- 组合契约变更时同步更新 `internal/contract`、resolver、preflight、manifest schema 校验、生成器入口和对应测试。
- 新增能力或驱动时，至少补一个真实组合交互；不要通过扩大全幂集来替代代表性用例。
- 官方模板的整文件配置被用户修改时按 `conflict` 处理；只有 manifest 声明段合并的项目才保留段值。
- schema v1 继续 fail-closed；不得为兼容 v1 放宽当前校验。writer 只写 v5，旧 schema 只读转换。
- `selection.services` 只记录显式基础服务；`composition.base_services` 必须是显式服务、能力 `BaseServices` 与所选驱动 `BaseServices` 的并集。服务不进入能力解析。
- `MountNone` 能力不得实现 `RegisterHTTP`；存在 `MountProtected` 能力时必须恰好有一个中间件提供者。

## 实现映射

- 契约：[`internal/contract/composition.go`](../../internal/contract/composition.go)、[`contract.Descriptor`](../../internal/contract/capability.go)
- resolver 与诊断：[`internal/capability/compose.go`](../../internal/capability/compose.go)、[`internal/capability/diagnostic.go`](../../internal/capability/diagnostic.go)
- 声明门禁：[`tools/checkcapabilities/composition.go`](../../tools/checkcapabilities/composition.go)
- 写前预检：[`tools/generator/preflight/preflight.go`](../../tools/generator/preflight/preflight.go)
- manifest：[`tools/generator/manifest/model.go`](../../tools/generator/manifest/model.go)、[`validate.go`](../../tools/generator/manifest/validate.go)、[`decode.go`](../../tools/generator/manifest/decode.go)
- 选择模型与基础服务：[`tools/generator/frameworkmanifest/export.go`](../../tools/generator/frameworkmanifest/export.go)、[`presets.go`](../../tools/generator/frameworkmanifest/presets.go)、[`support.go`](../../tools/generator/frameworkmanifest/support.go)、[`services.go`](../../tools/generator/frameworkmanifest/services.go)
- 生成与升级：[`tools/generator/upgrade.go`](../../tools/generator/upgrade.go)、[`tools/generator/check.go`](../../tools/generator/check.go)、[`tools/generator/legacyconfig.go`](../../tools/generator/legacyconfig.go)、[`tools/generator/workspace/upgrade.go`](../../tools/generator/workspace/upgrade.go)、[`tools/generator/add.go`](../../tools/generator/add.go)
- CLI：[`internal/cli/scaffold/new.go`](../../internal/cli/scaffold/new.go)、[`internal/cli/scaffold/check.go`](../../internal/cli/scaffold/check.go)、[`internal/cli/scaffold/upgrade.go`](../../internal/cli/scaffold/upgrade.go)、[`internal/cli/scaffold/add.go`](../../internal/cli/scaffold/add.go)
- 测试：`go test ./internal/capability/... ./tools/generator/...`、`make test-scaffold-composition`、`make test-scaffold-upgrade`

## 相关设计

- [能力架构](capability-architecture.md)：能力声明、装配与运行时筛选。
- [形态与项目生成](profiles-and-project-generation.md)：profile、生成流程和升级事务。
- [模板契约 v0.1](../templates/v1/README.md)：官方模板、预算和支持边界。
