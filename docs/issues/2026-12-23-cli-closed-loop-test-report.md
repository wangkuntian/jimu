# CLI 生成项目闭环测试报告（2026-12-23）

## 测试环境

- 仓库分支：`feature/selection-request-multi-module`（工作区代码未提交）
- CLI：`make build-cli` 构建的 `./bin/jimu-cli`（基于当前工作区）
- 测试目录：`/tmp/jimu-cli-e2e-20261223122534`（测试结束后删除）
- Docker：本地 Docker/OrbStack；已准备 `mariadb`、`redis`、`apache/kafka`、`rabbitmq`、`rustfs/rustfs:1.1.0`、`rclone/rclone:1.76.1`
- 生成的测试项目全部使用独立 module 路径 `example.com/e2e/<name>`，未写入仓库工作区

## 测试矩阵与结果

| 项目 | 生成命令 | 生成 | check 快速检查 | test/build | 运行时闭环 | 结果 |
|---|---|---|---|---:|---:|---|
| minimal | `jimu-cli new <dir> --preset=minimal --module=example.com/e2e/minimal` | PASS（4s） | PASS（106 managed files） | PASS（2.4s / 0.5s） | PASS：`/livez`、`/readyz`、`/api/v1/ping` 均 200 | PASS |
| services-only | `jimu-cli new <dir> --services=db:mysql,redis --deploy=compose --module=example.com/e2e/services` | PASS（16s） | PASS（191 managed files） | PASS（11.3s / 1.8s） | Compose 构建、migrate、seed 启动链路通过，但 **server 启动失败并重启循环** | **FAIL** |
| auth | `jimu-cli new <dir> --preset=auth --deploy=compose --module=example.com/e2e/auth` | PASS（13s） | PASS（387 managed files） | PASS（14.3s / 2.6s） | PASS：Compose 全栈启动；migrate+seed；`/livez`、`/readyz`、登录、鉴权用户列表 200 | PASS |
| full | `jimu-cli new <dir> --preset=full --module=example.com/e2e/full`（默认 `deploy=all`） | PASS（24s） | PASS（826 managed files） | PASS（41.6s / 4.8s） | PASS：Compose 启动 MariaDB/Redis/Kafka/RabbitMQ/RustFS+rclone 建桶；server 连接全部 5 个基础服务；migrate+seed；登录/鉴权接口 200 | PASS |

### 各项目补充验证

- **minimal**
  - `make test`、`make build` 通过；启动 `bin/minimal-server` 后三个探针/内核路由均返回 200。
  - `capability add cache --driver memory` 通过（80 个文件变化），用户自有文件 `internal/business/business.go` 中的自定义标记保留；追加后 `make test`、`make build`、`/livez`、`/readyz` 均通过。
  - `jimu-cli check --json` 返回 `status=passed`、0 conflict / 0 warning。
- **services-only**
  - Compose 首次运行因宿主机已有容器占用 `13306`/`16379` 端口失败；改用空闲高端口后构建、启动、`jimu-init`（迁移成功，无能力时跳过 seed）均通过。
  - `jimu-cli check --json` 在运行前返回 `status=passed`、0 conflict / 0 warning。
  - `server` 容器进入重启循环，`/livez`、`/readyz` 始终无法访问，详见下方问题 1。
- **auth**
  - `jimu-init` 输出迁移完成和 seed 完成（含 Casbin policies）。
  - 使用生成的临时 secrets 中管理员密码登录成功（返回 access_token / refresh_token）；携带 Bearer token 请求 `GET /api/v1/users` 返回 200，结果包含 `admin`。
- **full**
  - 默认生成 `full` 形态（24 个项目能力 + manifest schema v5，有效基础服务为 `db/redis/kafka/rabbitmq/s3`）。
  - 生成的 Compose 使用 `rustfs/rustfs:1.1.0` + `rclone/rclone:1.76.1` 建桶，实际启动成功；server 日志显示 db、redis、kafka、rabbitmq、s3 全部连接成功。
  - `jimu-init` 迁移和 seed 成功；管理员登录和 `GET /api/v1/users` 返回 200。
  - `jimu-cli check --json` 返回 `status=passed`、0 conflict / 0 warning。

## 发现的问题

### 问题 1（高）：0 能力 + DB 基础服务项目启动时 server 崩溃循环

**复现：**

```bash
./bin/jimu-cli new <dir> --services=db:mysql,redis --deploy=compose --module=example.com/e2e/services
cd <dir>
make up
# 等待 jimu-init 完成后观察 server
```

**实际现象：**

- `jimu-init` 成功：`Migrations applied successfully` / 无能力时跳过 seed。
- `server` 容器状态变为 `Restarting (1)`；`/livez`、`/readyz` 无法访问。
- server 日志重复出现：

```text
seed assembly "app": seed default tenant failed:
Error 1146 (42S02): Table 'services.tenants' doesn't exist
```

**原因定位：**

- `--services=db:mysql,redis` 是合法的 0 能力基础服务项目，没有能力迁移文件，数据库中没有 `tenants` 等能力表。
- 生成的 `internal/profiles/seed_db.go` 中 `StructuralSeed` 只要 `ctx.DB() != nil` 且部署提供了管理员密码，就调用 `seeding.RunSeedWithCasbin(ctx.DB(), ctx.Capabilities())`，没有判断能力集为空或相关 schema 是否存在。
- `internal/platform/seeding/seed.go:32` 的 `RunSeed` 无条件查询/创建 `tenants`，因此 0 能力项目启动失败。
- CLI 的 `seed` 命令已有 `len(caps) == 0` 时直接跳过并打印 “No capabilities ...; nothing to seed” 的保护，但 server 启动路径的 `StructuralSeed` 没有对齐该保护。

**影响：**

- 0 能力基础服务项目（如只生成 DB/Redis 底座）无法作为独立服务启动，违背 `--services` 独立基础服务生成的目标。
- 同类风险：任何启用了 DB 基础服务、但能力集合不包含 tenant/user/access 等建表能力的组合（例如 `--with=cache:memory --services=db:mysql`）都会走到相同的无条件 seed 路径；此项由代码路径推断，未单独运行验证。

**建议修复：**

- 与 CLI seed 对齐：`StructuralSeed` 在能力集为空时跳过；更稳妥地按能力集是否有需要结构性种子的 schema（或直接按 `User/Tenant` 等表是否存在做预检）决定是否执行 `RunSeed`，缺失时记录跳过告警而不让服务退出。
- 补充生成项目测试：对 `--services=db:mysql,redis` 项目启动 server 并断言 `/livez`/`/readyz` 为 200；同时补测“有 DB 基础服务但无 tenant 迁移”的组合。

### 问题 2（低 / 使用体验）：`capability add` 驱动写法与 `jimu new --with` 不一致

- `jimu new` 接受 `--with=cache:memory`；但 `jimu capability add cache:memory` 会把 `cache:memory` 当作能力名并报 `unknown_capability`（错误信息包含 available capability 列表并提示选能力名）。
- 正确写法是 `jimu capability add cache --driver memory`，`--help` 中已说明；这是文档/操作习惯上的差异，不是功能缺陷。测试中首次误用后按 `--driver` 方式成功。

### 问题 3（低 / 噪音）：rclone 建桶日志出现默认配置提示

- 生成的 RustFS/rclone 初始化容器退出码为 0，桶已创建且 server `/readyz` 返回 200；但日志包含：

```text
NOTICE: Config file "/config/rclone/rclone.conf" not found - using defaults
```

- 不影响功能；如希望日志干净，可在 Compose 中给 rclone 指定空配置或 `--config=/dev/null`。

## 清理记录

测试完成后已删除：

- `/tmp/jimu-cli-e2e-20261223122534` 下全部生成的 minimal/services/auth/full 项目及临时 secrets 目录
- `e2e-services`、`e2e-auth`、`e2e-full` 的 Compose 容器、网络、数据卷
- 本地测试镜像 `e2e-services:latest`、`e2e-auth:latest`、`e2e-full:latest`

清理后确认无残留的 `e2e-*` 容器/网络/卷/镜像，临时测试根目录已不存在。

## 关闭状态（v0.14.0）

- 问题 1：已修复。`StructuralSeed` 在无能力或缺少所需 schema 时跳过并告警；services-only 实库启动测试已纳入官方门禁（`TestServicesOnlyPresetSkipsStructuralSeedEndToEnd`），`/livez`/`/readyz` 返回 200。
- 问题 2：已修复。`jimu capability add` 支持 `<name>:<driver>` 写法，并补充 `--dry-run` 测试覆盖。
- 问题 3：已修复。Compose 中 rclone 建桶命令增加 `--config=/dev/null`，不再输出默认配置提示。
- 原始测试记录保留在上方；以上回归项在 v0.14.0 发布门禁中通过。
