# 升级

`jimu upgrade` 是显式升级入口，不会在生成后自动覆盖用户项目。

## 支持窗口

**v1.0.0 之前不保证跨版本升级。** 0.x 的 `jimu upgrade` 保证的是同一 minor 内 Release CLI 之间的三方比较、冲突不覆盖与失败回滚；跨 minor 的升级结果不承诺可用，需重新生成并人工合并。

| 项目类型 | 是否支持升级 | 说明 |
|---|---|---|
| 同一 minor 的 Release CLI 之间 | 支持 | 升级前先运行 `--check`；冲突不覆盖、失败自动回滚 |
| 跨 minor（如 `v0.12.x` → `v0.13.x`） | 不保证 | 0.x 不承诺跨版本升级；用目标版本重新生成到新目录，人工 diff 后迁移 |
| `v0.4.x` 或 schema v1 项目 | 不支持直接升级 | 用目标版本重新生成到新目录，人工 diff 后迁移 |
| manifest schema v2/v3/v4 项目 | 只读转换到 v5 | 加载时按各自 schema 校验 digest 后转换为当前 schema；v4 postgres 方言按受管 `internal/platform/db/postgres.go` 推断，无 DB 项目不因遗留文件开启 DB；writer 不再写回旧 schema |
| `--with` 组合、扩展预设（预设未隐含的额外 `--services`/`--with`/不同方言）与 `capability add` 项目 | 不承诺 | 保持 `experimental`；只保证显式可检查与显式服务/方言/generation 重放，不承诺组合稳定性 |
| 已有数据库 schema | 不自动迁移 | 升级只更新生成项目文件；数据库迁移按项目发布流程单独执行 |

安全修复只保证当前 0.13.x 的最新 patch。旧版本不提供安全 backport；需要修复时先升级到最新 patch。策略与取舍见 [ADR 0003](adr/0003-upgrade-support-window.md)（该 ADR 所述窗口已被 0.x 裁定替代）。

跨 minor 时 `--check` 只报告差异，不保证升级后可用。确需尝试时，在分支或临时副本上执行，遇到 `conflict` 保留本地改动、人工合并后重新检查；不要用 `--force` 或其他方式绕过冲突。

## 基本命令

```bash
jimu upgrade <dir> --dry-run   # 只读三方比较，输出完整分类
jimu upgrade <dir> --check     # 有 conflict 时退出非 0，适合 CI
jimu upgrade <dir> --check --json --diff
jimu upgrade <dir>             # 备份、安装、tidy/build/test，失败回滚
```

默认升级会读取 `.jimu/manifest.json` 中的 `generated_file_sha256` 基线，并从完整生效请求（`composition.requested`/驱动、`selection.services`、有效 db 方言、`generation`、`shape`）按当前 template bundle 重新渲染到临时目录，再比较；模板名只作为精确匹配时的标识：

| 分类 | 判定 | 用户处理方式 |
|---|---|---|
| `untouched` | 本地与目标都等于基线 | 不动作；继续使用本地文件 |
| `modified` | 目标变化，本地仍等于基线 | 检查报告后可让事务安装目标文件 |
| `conflict` | 本地偏离基线（修改、删除或路径被占用） | 先保留本地，手动合并或恢复基线后重新运行 `--check` |
| `new` | 目标新增且本地不存在 | 检查新文件后让事务安装 |
| `deleted` | 目标不再生成 | 保留本地副本，不自动删除；确认不再需要后自行清理 |

升级只改动生成器管理的文件；用户自有文件和 manifest 之外的路径不触碰。manifest `user_owned` 声明的 `internal/business/` 目录（包括 `business.go` 的修改与额外文件）不进入受管摘要、不参与冲突判定，也不被覆盖或删除；仅当其中的 seed 路径缺失时升级才补写，路径被目录或非普通文件占用等冲突会失败并回滚。`configs/*.yaml` 是整文件模板，手改会判为 `conflict`；`--with` 项目的配置段按段合并。旧项目的废弃连接键（`queue.kafka.brokers`、`queue.rabbitmq.url`、`storage.{endpoint,region,bucket,access_key,secret_key,path_style}`）会以 `legacy_config_key` warning 报告并提示改用顶层 `kafka.*`/`rabbitmq.*`/`s3.*`，不会静默改写用户配置。

`--json` 输出 schema `v1`，包含状态、当前/目标框架版本、模板选择、分类计数、稳定排序的条目与诊断、各侧存在状态与 SHA-256、下一步动作；`jimu check --json` 额外输出 `services`、`base_services` 与 `db_dialect`。manifest 只保存 baseline 哈希，因此 `baseline_content_available` 固定为 `false`；conflict 的 diff 方向是 local → target。

`--diff` 为 `conflict`、`modified`、`new`、`deleted` 生成统一 diff，默认省略 `untouched`。二进制或非法 UTF-8 文件只输出元数据和 `diff_unavailable_reason`。`--json` 与 `--diff` 可以组合，但只允许用于 `--dry-run`/`--check`；实际升级接受任一 flag 都会失败。`--json` 不改变 conflict 的非零退出语义，机器输出不含时间戳。

## CI 配方

### GitHub Actions

在生成项目的 CI 中锁定 Release CLI 版本，并加入只读检查。`--check` 在存在 `conflict` 时退出非 0；没有冲突但可升级时仍返回 0，便于合并前发现风险而不阻塞所有构建。

```yaml
name: jimu-upgrade-check

on:
  pull_request:

jobs:
  upgrade-check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4

      - name: Install Jimu CLI
        env:
          JIMU_VERSION: v0.7.1
          JIMU_OS: linux
          JIMU_ARCH: amd64
        run: |
          set -euo pipefail
          base="https://github.com/wangkuntian/jimu/releases/download/${JIMU_VERSION}"
          curl -fL "${base}/jimu-${JIMU_OS}-${JIMU_ARCH}" -o jimu
          curl -fL "${base}/jimu-${JIMU_VERSION}-checksums.txt" -o checksums.txt
          grep " jimu-${JIMU_OS}-${JIMU_ARCH}$" checksums.txt | sha256sum -c -
          chmod +x jimu

      - name: Check project upgrade
        run: ./jimu upgrade . --check
```

Windows 不受支持；macOS runner 使用 `darwin` 和 `amd64`/`arm64`。不要把 `latest` 作为 CLI 版本。

### Makefile

如果团队已有 CLI 缓存目录，可以在生成项目中加入：

```make
JIMU ?= jimu

.PHONY: jimu-upgrade-check
jimu-upgrade-check:
	$(JIMU) check .
	$(JIMU) upgrade . --check
```

本地可用 `make jimu-upgrade-check JIMU=/path/to/jimu`。CI 应把缓存目录注入同一个变量，并锁定 CLI 版本。

## 数据库 schema

`jimu upgrade` 只更新生成项目中的代码、配置和迁移文件，**不会自动修改正在运行的数据库 schema**。数据库迁移仍需按项目自己的发布流程执行，并在升级前备份。

生成项目的迁移和 seed 命令由其自己的 CLI 提供；显式选择 `db` 的 0 能力底座项目也生成空迁移 catalog，可运行 `migrate status/up`：

```bash
./jimu migrate up
./jimu seed
```

升级事务的 `go build` / `go test` 通过不代表线上数据库已经迁移；部署顺序应保持“备份 -> 迁移 -> 启动应用”或项目既定的兼容顺序。

## 安全修复

安全修复进入生成项目的流程、公告格式和演练记录见[安全政策](SECURITY.md#安全修复进入生成项目)。用户应至少执行：

```bash
jimu check <dir> --json
jimu check <dir> --deep
jimu upgrade <dir> --check --json --diff
```

`jimu check` fast 模式验证 manifest、组合、受管文件和升级状态；受管文件漂移、可用升级、conflict 与旧配置键诊断只产生 warning。`--deep` 在临时副本中执行配置、build 和 test，不运行 Make 或业务脚本。`upgrade --check` 判断是否存在需要人工处理的冲突。所有只读模式都不写项目目录。

## 支持边界

当前支持窗口见本节开头的 0.x 裁定；跨 minor 不保证成功。遇到 `conflict` 时先保留本地改动，人工合并后重新运行 `--check`。

真实项目参与跨版本升级验证的资格、证据字段和隐私边界见[真实项目升级验证](UPGRADE-VALIDATION.md)。
