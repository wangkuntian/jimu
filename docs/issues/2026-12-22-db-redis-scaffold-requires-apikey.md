# [BUG] 缺无业务能力的 DB/Redis 底座生成路径：`--with=cache:redis,storage:local` 被 preflight 拦截，必须借 apikey 生成再手删

- 状态：closed（v0.14.0，2026-12-23 关闭）
- 日期：2026-12-22
- 标签：bug / generator / capabilities / preflight
- 复现版本：jimu v0.13.3（tag `339e21e1`），另在 HEAD `769e636c`（v0.13.3-5）复现

## 描述

`jimu new` 没有「只要 MySQL/Redis/迁移运行器/部署底座，不要任何业务能力」的选项，导致像 skylark 这种**已有数据库 + 自写 JWT、不能用 jimu auth/tenant/apikey** 的存量迁移项目，只能借 `apikey` 能力过校验、生成后再手工删掉 apikey 代码与迁移。

- `--profile=minimal`：`capabilities` 空、`services none`、`drivers none`、`migrations none`；只生成空壳桩（`internal/app/container_redis_empty.go`、`bootstrap_redis_empty.go`、`internal/assembly/context_redis_empty.go` 等），没有 MySQL 客户端、goose 迁移运行器、真实 Redis 装配和 DB Compose 资产。
- 想用 `--with=cache:redis,storage:local` 只要底座，preflight 直接拒绝：

  ```text
  Error: preflight: composition invalid
    [middleware_provider_missing] at capabilities.*.protected_http_middleware: protected routes are experimental but no capability provides protected middleware (fix: add one of: apikey, auth)
  ```

  `cache`/`storage` 这类纯基础设施能力声明 `Mount: MountProtected`，即使项目没有任何业务路由，也被强制要求一个受保护中间件 provider。
- 唯一可行组合 `--with=apikey,cache:redis,storage:local` 会把完整 apikey 业务能力带进来（`api_keys` 表、`001_api_keys.sql` / `002_api_keys_tenant.sql` 两条迁移、路由、CLI、seed 配置），必须手工删干净，否则会在存量库建出无关表 / 污染迁移。
- 附带疑似问题：即使 plan 的 `services` 已列出 `redis`、驱动已含 `cache:redis`，生成仍打印 `cache driver redis is experimental but no redis client is compiled in; falling back to memory`，告警与实际产物不一致。

## 复现步骤

1. 在 jimu 仓库运行（v0.13.3 / HEAD `769e636c` 均复现）：

   ```bash
   jimu new /tmp/probe --from . --with=cache:redis,storage:local \
     --module=example.com/probe --cli=direct --deploy=compose --dry-run
   ```

2. 观察 `preflight: composition invalid [middleware_provider_missing]`。
3. 改成 `--with=apikey,cache:redis,storage:local` 再生成：成功，但出现 `api_keys` 表 / 迁移、apikey 路由 / CLI / 配置（非 minimal 100 文件 → 288 文件）。
4. 对比 `--profile=minimal --dry-run`：`resolved none`、`services none`、`migrations none`，无 MySQL store / 迁移 / 真实 Redis 装配。

## 期望行为

`minimal` + `cache:redis,storage:local`（或新增明确的底座选项，如 `--with=db:mysql` / `--profile=service`）应能直接生成 MySQL/Redis 客户端、goose 迁移运行器、配置段、Compose/备份资产；只有项目确实声明了受保护 HTTP 路由时才校验 protected middleware provider。同时清理 `cache:redis` 那条与 plan 矛盾的 redis 告警。

## 实际行为

无业务能力 = 无 DB/Redis 底座；要底座 = 被迫带 apikey 再手删；redis 告警与实际产物不一致。

## 环境

- OS: macOS 27.2.0 (arm64)
- Go 版本: go1.27.3 darwin/arm64
- jimu: v0.13.3（tag `339e21e1`），另在 HEAD `769e636c`（v0.13.3-5）复现
- 数据库: MariaDB 12.1.2（目标存量库；生成器缺陷本身与库无关）

## 处理结果（v0.14.0）

- 新增一等 `--services=db[:mysql|postgres],redis,kafka,rabbitmq,s3` 选择：0 能力即可生成真实 DB/Redis 客户端、goose 迁移运行器、配置段、Compose/备份资产，并持久化到 manifest v5；`--db` 作为隐藏兼容别名保留。
- `cache`/`storage` 等无路由能力改为 `MountNone`，不再因不提供受保护中间件而被 preflight 拒绝；`--with=cache:redis,storage:local` 可直接生成。
- 0 能力 DB 基础服务项目启动时跳过 `StructuralSeed` 并记录告警，不再因缺少 `tenants` 表进入重启循环。
- probe 使用静默 logger，修复 `cache:redis` 与实际产物矛盾的 Redis 降级告警。
- 回归覆盖：`TestServicesOnlyPresetSkipsStructuralSeedEndToEnd`、`TestServiceOnlyProjectsCompile`、23 选区 heavy 编译矩阵与 services-only 实库启动验证。

## 附加信息

- 实际受害者：skylark 从 Python/FastAPI 迁 Go。存量 MySQL 18 表已有自己的 `users` 表与 `X-Auth-Token` JWT，不能用 jimu 的 user/access/auth/tenant/apikey（会撞表、加 `tenant_id`、JWT claims 不兼容），但为了拿 DB/Redis/goose/Compose 底座，只能 `--with=apikey,cache:redis,storage:local` 生成后裁剪；这会打乱 `.jimu/manifest.json` 的生成文件 digest，并使 `jimu capability add`/`upgrade` 路径失效，后续只能固定版本手工维护。
- 代码位置线索：preflight `middleware_provider_missing`（`protected_http_middleware`）；`cache`/`storage` capability 的 `Mount: MountProtected`；MySQL/Redis 运行时服务、迁移运行器与部署资产由「带表的能力」携带，而不是与内核绑定。
