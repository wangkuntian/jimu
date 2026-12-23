# 能力目录

Jimu 交付的是**独立 Go 项目**，不是运行时插件系统。生成项目只包含所选模板或 experimental 组合真正需要的代码、迁移、配置段和资产；未选择的代码不会进入项目。

## 官方预设

| 预设 | 支持级别 | 适用场景 | 主要能力 |
|---|---|---|---|
| `minimal` | `certified` | 零外部依赖的 HTTP API、BFF、轻量服务 | 最小内核、`/livez`/`/readyz`、`/api/v1/ping`、结构化日志、优雅停机；默认无基础服务，`--services` 可加真实底座 |
| `auth` | `certified` | 需要登录和权限的业务服务 | `user`/`access`/`auth`，MySQL、Redis、迁移、seed、管理员初始化、默认 Compose |
| `full` | `validated` | 完整能力集的起点 | 全部 24 个能力、完整驱动集与 db/redis/kafka/rabbitmq/s3 有效基础服务 |

预设是裁剪起点，生成后可用 `jimu capability add` 继续组合。`basic-api` 与 `auth-api` 已在 v0.10.0 退役。
`add` 接受逗号分隔的批次并按同一份装配集校验一次，所以互相要求的组合必须写在同一批里：
`jimu capability add user,access,auth`。

预设的预算、兼容窗口和发布阻断规则见[模板契约 v0.1](templates/v1/README.md)；生成流程与 manifest 规则见[形态与项目生成](design/profiles-and-project-generation.md)。

## experimental 组合

`jimu new --preset=minimal|auth|full` 是官方起点；`--with=<cap>[:<driver>]` 在预设上叠加能力或替换驱动，`--services=db[:mysql|postgres],redis,kafka,rabbitmq,s3` 声明内核基础服务（`--db` 为兼容别名）。支持级别按最终能力+驱动+有效基础服务+db 方言匹配官方预设：精确等价仍为 `certified`/`validated`，额外能力、服务或方言标记为 `experimental`，不承诺任意组合的兼容性。无 HTTP 路由的能力（`breach`/`cache`/`encryption`/`grpc`/`notification`/`outbox`/`search`/`storage`/`ws`）声明 `MountNone`，不要求认证中间件提供者；`--with=<cap>[:<driver>]` 与 `jimu capability add <name>[,<name>...]` 仍按同一套硬预检执行。

| 领域 | 能力 |
|---|---|
| 身份与租户 | `user`、`access`、`auth`、`tenant`、`apikey`、`oauth`、`mfa`、`passkey` |
| 数据与异步 | `queue`、`outbox`、`dataops`、`search`、`cache` |
| 安全与通信 | `encryption`、`breach`、`captcha`、`uploadsec`、`notification`、`ws`、`grpc` |
| 运维与观测 | `audit`、`console`、`apidocs`、`storage` |

驱动和资产会随能力选择、语言运行时服务和 profile 一起裁剪。具体实现以能力 `Descriptor`、`jimu check` 输出和生成项目 `.jimu/manifest.json` 为准。

## 检查与升级

- `jimu check <dir>`：只读检查 manifest（写 schema v5，v2/v3/v4 只读转换）、组合依赖、驱动、基础服务、迁移、配置段、旧连接键诊断和生成计划。
- `jimu upgrade <dir> --dry-run`：按完整生效请求重放并输出 `untouched` / `modified` / `conflict` / `new` / `deleted` 分类。
- `jimu upgrade <dir> --check`：有冲突时退出非 0，适合用户 CI。
- `jimu upgrade <dir>`：先备份、再逐文件安装，失败按原字节回滚；显式保留显式服务、db 方言与 `generation`。

详细的升级策略和 CI 示例见[升级](UPGRADING.md)。

## API 文档

框架自身启动后可访问 Swagger UI：

```text
http://localhost:8080/swagger/index.html
```

生成项目只包含其预设需要的 API；`auth` 预设的端点、迁移和验证方式见生成项目自己的 `README.md`。
