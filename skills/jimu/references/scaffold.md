# 脚手架：生成项目 / 追加能力

**何时读**：要为一个新项目生成只含选中能力的代码库、在已生成项目上追加能力、或在本仓生成能力骨架时。

**权威口径**：README「[生成项目（`jimu new` / `jimu capability add`）](../../../README.md#生成项目jimu-new--jimu-capability-add)」、「[CLI 工具](../../../README.md#cli-工具)」。

## 两条裁剪路径（别混淆）

| 路径 | 做什么 | `go.mod` |
|---|---|---|
| 层① 脚手架 `jimu new` | 生成**独立 module**（复制内核 + 按复制集落地能力 + 渲染派生文件 + 基础服务接线 + `go mod tidy`） | **真的变小** |
| 层② 形态（profile） | 只决定哪些包与符号编进二进制 | **不变** |

## `jimu new <dir>`

```bash
./bin/jimu-cli new ./myapp --module=example.com/myapp --report                   # 默认 minimal
./bin/jimu-cli new ./myapp --preset=minimal --module=example.com/myapp           # 0 能力、无外部依赖
./bin/jimu-cli new ./myapp --preset=auth --module=example.com/myapp              # user/access/auth（certified）
./bin/jimu-cli new ./myapp --preset=full --module=example.com/myapp              # 全部 24 能力（validated）
./bin/jimu-cli new ./myapp --preset=auth --with=mfa --module=example.com/myapp   # 预设叠加能力
./bin/jimu-cli new ./myapp --with=user,access,auth --dry-run                     # 等价集合按注册表匹配 certified
./bin/jimu-cli new ./myapp --services=db:mysql,redis --deploy=compose            # 0 能力基础服务底座
./bin/jimu-cli new ./myapp --with=cache:redis,storage:local --services=db:mysql  # 无路由能力不再要求 provider
./bin/jimu-cli new ./myapp --services=kafka,rabbitmq,s3 --deploy=all              # 仅内核客户端与部署资产
./bin/jimu-cli check ./myapp                                                      # fast 生命周期检查
./bin/jimu-cli check ./myapp --deep                                               # 临时副本配置/build/test
./bin/jimu-cli check ./myapp --json                                               # 确定性机器结果
./bin/jimu-cli upgrade ./myapp                                                    # 显式升级：备份、安装、验证、回滚、更新 manifest
./bin/jimu-cli upgrade ./myapp --dry-run                                          # 只读三方 diff，不写项目目录
./bin/jimu-cli upgrade ./myapp --check                                            # 有 conflict 时退出非 0
./bin/jimu-cli upgrade ./myapp --check --json --diff                              # schema v1 + local→target diff
```

| 参数 | 说明 |
|---|---|
| `--preset=minimal\|auth\|full` | 官方预设；省略选择器时默认 `minimal`。`--profile` 是隐藏兼容别名（同给时值必须一致）。`basic-api`/`auth-api` 已在 v0.10.0 退役 |
| `--with=<cap>[:<drv>][,…]` | 在预设基线上叠加能力或替换驱动；单独使用时采用专家默认（部署 `all`、CLI `both`、工具 `all`）。只接受能力名；受保护路由组合需要 middleware provider（如 `auth`）。驱动省略取 `Descriptor.Drivers` 首项 |
| `--services=db[:mysql\|postgres],redis,kafka,rabbitmq,s3` | 显式基础服务，规范化排序去重；裸 `db` → `db:mysql`。`--db=mysql\|postgres` 是隐藏兼容别名，与显式 `db:` 规格冲突时报错 |
| `--shape=<name>` | 形态名；默认取预设名，仅 `--with`/仅 `--services` 时默认 `app` |
| `--module=<path>` | 重写 `go.mod` 的 module 指令与文本里的 `jimu/` 前缀；**不改**框架运行期名字 / CLI 名 / 镜像名 / protobuf 描述符；无法可靠推导时必须给出 |
| `--dry-run` | 只打印 requested/resolved/auto-added、驱动、显式 `services`、有效 `base services`、db 方言、迁移、status 与文件/资产计划，不落盘 |
| `--force` | 只覆盖带 `.jimu/manifest.json` 的产物（识别依据是 manifest，不是时间戳） |
| `--no-tidy` | 跳过最后一次 `go mod tidy`；闭包裁剪、构建与自检仍会跑 |
| `--report` | 写 `<dir>/docs/profiles/generated-report.md`（文件数 / 闭包 Go 文件数与代码行 / 直接依赖数 / 迁移数 / 表数 / 路由数 / 重型依赖 / 资产数） |

**选择模型**：能力选择（`--preset`/`--with`）、基础服务（`--services`/`--db`）与生成选项（`--deploy`/`--runtime`/`--cli`/`--tests`/`--tools`）正交。能力解析只产出 requested/resolved/auto_added 与驱动；服务不进入能力解析。有效基础服务 = 显式服务 ∪ 能力 `BaseServices` ∪ 所选驱动 `BaseServices`；`selection.services` 只记录显式服务规格，`composition.base_services` 记录有效抽象服务集合；db 方言由显式 `db:<dialect>` 决定（默认 `mysql`），并同步 `search` 方言驱动。支持级别与 `selection.template` 按“能力集 + 最终驱动 + 有效基础服务 + db 方言”匹配注册表：精确等价官方预设为 `certified`/`validated`，额外能力、服务或方言为 `experimental`；`generation` 不参与匹配。

**默认自检**：生成后跑 `go build ./...` 与生成项目自己的 `check-capabilities`，任一失败**整体回滚**。

**组合解析顺序（P0-2）**：输入校验 → 硬依赖闭包 → 冲突 → `Provides`/`Consumes` → 驱动 → 迁移 schema 依赖 → 表/迁移 → 基础服务/配置 → 中间件 → plan。诊断统一含 `code`/`capability`/`path`/`message`/`fix` 并稳定排序；非法组合在写目标目录前失败。`MountNone` 的无 HTTP 路由能力（`breach`/`cache`/`encryption`/`grpc`/`notification`/`outbox`/`search`/`storage`/`ws`）不要求中间件提供者，且不得实现 `RegisterHTTP`（`make check-capabilities` 校验）；真正受保护路由仍要求恰好一个 provider。probe 使用静默 logger，不输出与实际产物矛盾的 Redis 降级告警。`jimu check <dir>` 用同一套预检只读检查已有项目，合法退出 0、非法退出非 0。

`jimu check` 还复用 upgrade planner 检查受管文件漂移、目标版本、可用升级、conflict 和旧配置键诊断；这些状态是 warning，非法 manifest/组合和 deep 失败才退出非 0。`--deep` 在私有临时副本中串行执行配置校验、`go build ./...`、`go test ./...`，不运行 Make 或业务脚本。

**Provenance**：`.jimu/manifest.json` 只写 schema v5，`framework.commit` 来自 `git rev-parse --verify HEAD^{commit}`（支持普通 clone 与 worktree），记录 `framework.dirty`、`selection.services`、`composition.base_services`、官方匹配时的 `selection.template_version`、覆盖全部 `generated_files` 的 `generated_file_sha256`，以及 `composition` 组合块（contract `v0.2`、requested/resolved/auto-added、驱动、base_services、validity/support）。顶层 `user_owned` 为后续用户扩展切片预留（当前为空/省略，尚不驱动 `internal/business/` 保护）。能力事实字段是 `capabilities[].base_services`。`--dry-run` 与 `jimu check` 的 support 读取 `composition.support`。schema v2/v3/v4 只读：加载校验 digest 后内存转换为 v5；v4 仅在有效服务含 `db` 且受管 `internal/platform/db/postgres.go` 在清单且磁盘存在时推断 `db:postgres`（并归为 experimental），无 DB 项目不因遗留文件开启 DB；schema v1 fail-closed。

## `jimu upgrade <dir>`

默认执行显式升级事务：以 manifest 的 `generated_file_sha256` 为基线做三方比较，冲突在写盘前中止；从完整生效请求（`composition.requested`/驱动、`selection.services`、有效 db 方言、`generation`、`shape`）重放目标，模板只作精确匹配标识；变换文件先备份再逐个安装，受支持配置以现有段值为底合并；已有 `docs/profiles/generated-report.md` 时在暂存树重算并同批安装（本来没有则不创建）；随后在项目里跑 tidy/build/test，失败按原字节回滚；成功后更新 manifest，重复升级幂等。`--dry-run` 打印完整报告；`--check` 复用报告并在有冲突时退出非 0。两种检查模式都不写项目目录，`--no-tidy` 只跳过临时规划副本中的 tidy，升级后验证始终执行 tidy/build/test。旧项目的 `queue.kafka.brokers`、`queue.rabbitmq.url`、`storage.{endpoint,region,bucket,access_key,secret_key,path_style}` 会作为 `legacy_config_key` warning 提示改用顶层 `kafka.*`/`rabbitmq.*`/`s3.*`，不会静默改写配置。已退役模板项目直接硬失败。

**生成物是子集**：内核目录原样复制；能力按复制集（声明集 ∪ 编译闭包 ∪ schema 依赖的迁移携带目录 ∪ 内核 domain 依赖）落地；基础服务按有效集合决定真实内核客户端/配置段/Compose/K8s/Helm/备份资产或保留空变体；`internal/profiles/{registry,<shape>,active}`、`internal/capabilities/catalog/*`、`configs/*.yaml`、`Makefile`/`Dockerfile`/`scripts/check_profiles.sh` 按选择**渲染**；测试树按「逐文件 import 可满足性 + 资产依赖」裁剪（规则写入 `.jimu/manifest.json` 的 `prune` 段，文件清单写入 `generated_files`）。manifest 只支持 JSON，路径必须为相对路径。

三个预设都从当前主仓库按 import 闭包裁剪，不维护独立模板树。`minimal` 是 0 能力 + 默认无基础服务；`auth` 带 `user`/`access`/`auth` 与 `tenant` 闭包（certified），有效基础服务 db+redis，默认 Compose；`full` 带全部 24 能力、完整驱动集与 db/redis/kafka/rabbitmq/s3 有效基础服务（validated），默认全套部署资产。`--preset` 与 `--with` 叠加沿用预设生成默认；仅 `--services` 或仅 `--with` 使用独立默认（部署 none / all）。

## `jimu capability add <name>`

在已生成项目（预设或 `--with`）上增量追加能力：确定性重渲染、幂等（同一集合重跑逐字节等价）；写前复用与 `jimu new` / `jimu check` 相同的 resolver/preflight，缺失硬依赖、冲突、端口、驱动、迁移/配置/中间件问题都在写盘前失败；保留既有 `requested`/`auto_added`、驱动、显式 `selection.services`、db 方言与 `generation`，并按新需求重算 `composition.base_services` 与 `tools_resolved`（lean 项目加入能力时提升为 `standard`）。`configs/*.yaml` 与 `deploy/helm/values.yaml` 以项目现有文件为底补齐新增段，**不覆盖**用户手改的值。落盘复用 `jimu upgrade` 的 manifest 事务（备份、manifest 最后写、失败按原字节回滚），但不执行 tidy/build 自检；支持级别保持 `experimental`。只有已退役的 `basic-api` / `auth-api` 项目会被拒绝。

## `jimu capability create <name>`

**只**在本仓 `internal/capabilities/<name>/` 落典型 CRUD 骨架（`Descriptor` + `Wire` + 按职责分层代码 + 迁移），**不改任何注册点** —— 注册见 [capability.md](capability.md)。旧 `module create` 已移除；`capability add` 是向已生成项目追加已有能力，职责不同。

## 生成项目与本仓的门禁关系

- 生成项目的 `Makefile`/`Dockerfile`/`scripts/check_profiles.sh` 由 `templates/project/*.tmpl` 渲染，**不受框架 Makefile 改动影响**
- 本仓的模板漂移门禁是 `make check-templates`（生成最小项目并真构建 + 跑生成项目门禁）；真实生成项目的重型用例由 `JIMU_HEAVY_MATRIX=1` 门控（本地 `make test-scaffold-matrix`）；重型入口同时执行 `budgets.json` 三预设预算检查、`minimal` 无依赖 smoke、`auth` 新空库端到端与服务底座编译矩阵

## 验收命令与期望输出

```bash
./bin/jimu-cli new /tmp/sk-demo --preset=minimal --module=example.com/demo --dry-run      # 只打印计划
./bin/jimu-cli new /tmp/sk-demo --preset=auth --module=example.com/demo --report          # user/access/auth 预设
./bin/jimu-cli new /tmp/sk-demo --services=db:mysql,redis --deploy=compose                # 0 能力底座
./bin/jimu-cli check /tmp/sk-demo                                                         # 只读组合检查（退出 0）
cd /tmp/sk-demo && go build ./... && go run ./tools/checkcapabilities && go test ./... -count=1
grep -rn '"jimu/' /tmp/sk-demo --include='*.go'      # 期望 0 命中（module 已重写）
make check-templates                                 # 本仓模板漂移门禁
make test-scaffold-audit                             # minimal/auth 两棵生成树的构建、Compose 与 Secret 审计
make test-scaffold-matrix                            # 完整生成器矩阵（预算、基础服务、composition、upgrade）
```

## 常见红与定位

| 症状 | 定位 |
|---|---|
| `frameworkRoot` 找不到源根（错误里带层数与起点） | 从过深目录执行：向上找 `module jimu` 源根有以下上限（`internal/config` 的 `SearchDepthUp`，与找 `configs/` 共用），超限即 fail-closed |
| `go mod tidy` 失败 | 生成的 `go.mod` 与选中能力的 import 不一致；看 `--no-tidy` 是否能构建，定位是 tidy 还是复制集问题 |
| 生成项目门禁红 | 模板漂移：`make check-templates` 复现，改 `templates/**` 或生成器的复制集 |
| `unknown service "..."` / `--db conflicts` | 核对 `--services` 合法规格与 `--db` 别名冲突；基础服务不写入 `--with` |
| `middleware_provider_missing` | 组合确有受保护路由但缺 provider（如仅 `--with=user`）；无路由能力已 `MountNone`，不应报此错 |
| 旧配置键 warning | `jimu check`/`upgrade` 提示 `queue.kafka.brokers`、`queue.rabbitmq.url`、`storage.*` 连接字段改用顶层 `kafka.*`/`rabbitmq.*`/`s3.*`；工具不自动改写，需手工迁移 |
| 重生成覆盖了手改文件 | 手改的文件不在 manifest 的 `generated_files` 清单里，或用了 `--force`；报告与动作清单以 `.jimu/manifest.json` 为准 |
