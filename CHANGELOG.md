# Changelog

所有 notable 变更按版本号记录在 [docs/releases/](docs/releases/) 目录：

- 一个发布版本一个文件，文件名即版本号（`v<major>.<minor>.<patch>.md`）。
- 该文件同时是 GitHub Release 的 body 来源（`release.yml` 读取 `docs/releases/<tag>.md`）。
- 最新版本：[v0.13.2](docs/releases/v0.13.2.md)；完整历史直接看目录，不在本文件重复维护。

## 约定

- 新变更写入下一个待发布版本的文件（如 `v0.13.3.md`）；该版本打 tag 时在文首补充发布日期与验证结果。
- 改动 `internal/`、`cmd/` 或 `configs/` 的 PR 必须在同一 PR 里更新 release notes 文件，
  否则 CI 的 `Release notes check` 会失败（见 `.github/workflows/ci.yml`）。
- 格式基于 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.0.0/)，版本号遵循
  [Semantic Versioning](https://semver.org/lang/zh-CN/)。
