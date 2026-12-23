.PHONY: help build build-server build-cli clean dev
.PHONY: image ensure-image init prepare-secrets prepare-observability-secrets
.PHONY: up up-observability demo demo-e2e down restart status logs adminer
.PHONY: migrate migrate-down migrate-status seed
.PHONY: backup restore build-backup-image compose-db-backup compose-db-restore test-backup-restore
.PHONY: test test-coverage test-coverage-check test-race check-makefile check-config
.PHONY: vet fmt fmt-check lint check-log-usage check-capabilities check-templates metadata-sync metadata-check test-fast bundle-check bundle-pack bundle-meta bundle-sync bundle-release-check test-scaffold-official test-scaffold-audit test-scaffold-matrix test-scaffold-upgrade test-scaffold-composition
.PHONY: profiles-check compose-report check-skills skills-install
.PHONY: check-dependency-direction check-gate-selectors swagger swagger-check smoke-check compose-check govulncheck check ci ci-full release-check release-check-fast clean-room-e2e
.PHONY: test-tools
.PHONY: proto bench bench-ci loadtest cli hooks

.DEFAULT_GOAL := help
.NOTPARALLEL: up up-observability

BIN_DIR := bin
# 双模块：root 模块（jimu）与 tools 模块（jimu/tools，目录 tools/）。各自用 -C 显式定位，避免 cwd 漂移。
ROOT_GO := go
TOOLS_GO := go -C tools
# PROFILE 是编译形态；build、image、migrate、seed 与 dev 必须使用同一个值。
PROFILE ?= full
SERVER_PKG := ./cmd/server
SERVER_BIN = $(BIN_DIR)/jimu-server$(if $(filter-out full,$(PROFILE)),-$(PROFILE),)
CLI_BIN = $(BIN_DIR)/jimu-cli$(if $(filter-out full,$(PROFILE)),-$(PROFILE),)
SERVER_CMD := cmd/server/main.go
CLI_PKG := ./cmd/cli
BUNDLE_ARCHIVE := tools/internal/templatebundle/assets/template-bundle.tar.gz
# 本地完整脚手架矩阵的共享 Go 构建缓存；不设时每个重型用例各自冷编译依赖，矩阵约需 21 分钟。
# 共享后本地约 15 分钟（缓存当前约 9GB，已被 .gitignore 忽略）；CI 在 workflow 中显式设置并分片。
SCAFFOLD_TEST_GOCACHE ?= $(CURDIR)/.cache/scaffold-gocache

# official 档覆盖两个官方模板的发布门禁；full 仍由 test-scaffold-matrix 运行全部生成器用例。
#   - TestAuthPresetEmptyDatabaseEndToEnd 需要 Docker（bare MySQL/Redis 容器）；
#   - TestOfficialPresetAudit 生成 minimal/auth 两棵树并检查构建、Compose 与 Secret 接线；
#   - TestAuditInitSecretsUsesComposeProjectName 用假 docker 钉住卷探测使用 Compose 项目名。
# TestPresetBudgets 与 TestMinimalPresetStartsWithoutDependencies 不需要 Docker，已在
# CI (PR) 的 race 分片里全量跑过，这里再跑一遍是纯重复（实测 +44s），故不在 official。
SCAFFOLD_OFFICIAL_TESTS := ^(TestAuthPresetEmptyDatabaseEndToEnd|TestServicesOnlyPresetSkipsStructuralSeedEndToEnd|TestOfficialPresetAudit|TestAuditInitSecretsUsesComposeProjectName)$
SCAFFOLD_AUDIT_TESTS := ^(TestOfficialPresetAudit|TestAuditInitSecretsUsesComposeProjectName)$
SCAFFOLD_UPGRADE_TESTS := ^(TestUpgradeFixtures|TestUpgradeRejectsRetiredTemplates)$
SCAFFOLD_COMPOSITION_TESTS := ^(TestRepresentativeCompositionMatrix|TestCompositionMatrixBudget|TestCompositionNegativeMatrix)$

ENV ?= dev
VERSION ?= dev
APP_VERSION ?= dev
# 与 release.yml 一致：CLI 自报的 template bundle 元数据必须能通过 `--from` 校验。
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(APP_VERSION) -X jimu/tools/internal/templatebundle.BundleVersion=$(APP_VERSION) -X jimu/tools/internal/templatebundle.BundleCommit=$(GIT_COMMIT) -X jimu/tools/internal/templatebundle.ContractVersion=v0.1 -X jimu/internal/profiles.Version=$(APP_VERSION) -X jimu/internal/buildinfo.Version=$(APP_VERSION)

COMPOSE_FILE := deploy/compose/docker-compose.yml
COMPOSE_ALL_FILE := deploy/compose/compose.observability.yml
DOCKERFILE := deploy/docker/Dockerfile
COMPOSE = docker compose --project-directory $(CURDIR) --env-file /dev/null -f $(COMPOSE_FILE)
COMPOSE_ALL = $(COMPOSE) -f $(COMPOSE_ALL_FILE)
IMAGE_REPO ?= jimu
IMAGE_TAG = $(IMAGE_REPO):$(VERSION)
LATEST_TAG = $(IMAGE_REPO):latest
IMAGE_STAMP_DIR ?= .overlay/images
JIMU_SECRETS_DIR ?= $(CURDIR)/secrets
COMPOSE_ENV = APP_ENV=$(ENV) JIMU_SECRETS_DIR=$(JIMU_SECRETS_DIR) JIMU_IMAGE=$(IMAGE_TAG)

SWAG := $(ROOT_GO) run -mod=mod github.com/swaggo/swag/cmd/swag
# Upgrade fixtures are complete nested modules with their own response package;
# keep swag from resolving duplicate package names outside the framework module
# (tools test fixtures and the metadata-only contract package share base names).
SWAG_EXCLUDE ?= tools/generator/testdata,internal/contract/metadata
LINT_VERSION ?= v2.15.0
GOVULNCHECK_VERSION ?= v1.8.0

##@ 入门

help: ## 显示帮助
	@awk 'BEGIN { FS = ":.*## "; printf "\nJimu Backend Framework\n\nUsage:\n  make <target>\n" } /^##@/ { printf "\n%s\n", substr($$0, 5) } /^[a-zA-Z0-9_.-]+:.*## / { printf "  make %-24s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

##@ 本地开发

build: build-server build-cli ## 编译本机 server 和 CLI（不构建镜像）

build-server: ## 编译本机服务端（PROFILE=<name>）
	@mkdir -p $(BIN_DIR)
	tags="$$($(TOOLS_GO) run ./profileoverlay -tags "$(PROFILE)")" && overlay="$$($(TOOLS_GO) run ./profileoverlay "$(PROFILE)")" && $(ROOT_GO) build -tags "$$tags" -ldflags "$(LDFLAGS)" -overlay="$$overlay" -o $(SERVER_BIN) $(SERVER_PKG)

build-cli: ## 编译本机 CLI（PROFILE=<name>）
	@mkdir -p $(BIN_DIR)
	tags="$$($(TOOLS_GO) run ./profileoverlay -tags "$(PROFILE)")" && overlay="$$($(TOOLS_GO) run ./profileoverlay "$(PROFILE)")" && $(TOOLS_GO) build -tags "$$tags" -ldflags "$(LDFLAGS)" -overlay="$$overlay" -o "$(CURDIR)/$(CLI_BIN)" $(CLI_PKG)

dev: ## 启动依赖、迁移/种子并以 air 热重载（PROFILE=<name>）
	ENV=$(ENV) PROFILE=$(PROFILE) ./scripts/dev.sh

clean: ## 清理构建产物
	rm -rf $(BIN_DIR)
	rm -rf .overlay tools/.overlay
	rm -rf .coverage
	rm -f coverage.out coverage.html $(BUNDLE_ARCHIVE)

##@ Compose 生命周期

init: ## 初始化核心 Secret（旧 .env 仅用于显式迁移）
	@legacy_env="$(LEGACY_ENV_FILE)"; \
	if [ -z "$$legacy_env" ] && [ -f "$(CURDIR)/.env" ]; then legacy_env="$(CURDIR)/.env"; fi; \
	if [ -n "$$legacy_env" ]; then \
		LEGACY_ENV_FILE="$$legacy_env" SECRETS_DIR=$(JIMU_SECRETS_DIR) \
		ALLOW_NEW_SECURITY_KEYS="$(ALLOW_NEW_SECURITY_KEYS)" FORCE="$(FORCE)" \
		./deploy/scripts/init-secrets.sh; \
	else \
		SECRETS_DIR=$(JIMU_SECRETS_DIR) \
		ALLOW_NEW_SECURITY_KEYS="$(ALLOW_NEW_SECURITY_KEYS)" FORCE="$(FORCE)" \
		./deploy/scripts/init-secrets.sh; \
	fi

prepare-secrets:
	@SECRETS_DIR=$(JIMU_SECRETS_DIR) \
		ALLOW_NEW_SECURITY_KEYS="$(ALLOW_NEW_SECURITY_KEYS)" FORCE="$(FORCE)" \
		./deploy/scripts/init-secrets.sh --no-legacy

prepare-observability-secrets:
	@SECRETS_DIR=$(JIMU_SECRETS_DIR) \
		ALLOW_NEW_SECURITY_KEYS="$(ALLOW_NEW_SECURITY_KEYS)" FORCE="$(FORCE)" \
		./deploy/scripts/init-secrets.sh --observability --no-legacy

image: ## 无条件构建版本镜像并更新 latest
	@PROFILE="$(PROFILE)" VERSION="$(VERSION)" IMAGE_REPO="$(IMAGE_REPO)" \
		IMAGE_STAMP_DIR="$(IMAGE_STAMP_DIR)" FORCE=1 ./scripts/ensure-image.sh

ensure-image:
	@PROFILE="$(PROFILE)" VERSION="$(VERSION)" IMAGE_REPO="$(IMAGE_REPO)" \
		IMAGE_STAMP_DIR="$(IMAGE_STAMP_DIR)" FORCE=0 ./scripts/ensure-image.sh

up: prepare-secrets ensure-image ## 初始化 Secret、按需构建镜像并启动核心栈
	$(COMPOSE_ENV) $(COMPOSE) up -d --no-build

demo: ## 启动 full server + jimu-web 全栈 demo
	@./scripts/demo.sh

demo-e2e: ## 启动 full server 并运行真实后端 demo E2E
	@JIMU_DEMO_E2E=1 ./scripts/demo.sh

up-observability: prepare-observability-secrets ensure-image ## 启动观测栈并初始化 dashboard（配置 webhook 时同步告警）
	$(COMPOSE_ENV) $(COMPOSE_ALL) up -d --no-build
	JIMU_SECRETS_DIR=$(JIMU_SECRETS_DIR) ./deploy/scripts/observability.sh start

down: ## 停止全部 Compose 服务（保留数据卷）
	$(COMPOSE_ENV) $(COMPOSE_ALL) down

restart: ## 重启已有 Compose 容器（不重建镜像）
	$(COMPOSE_ENV) $(COMPOSE_ALL) restart

status: ## 查看 Compose 服务状态
	$(COMPOSE_ENV) $(COMPOSE_ALL) ps

logs: ## 跟踪服务端日志
	$(COMPOSE_ENV) $(COMPOSE_ALL) logs -f server

adminer: ## 显式启动 Adminer 开发工具
	$(COMPOSE_ENV) $(COMPOSE) --profile dev up -d adminer

migrate: ensure-image ## 按需构建所选 PROFILE 镜像并在当前 Compose 栈执行迁移
	$(COMPOSE_ENV) $(COMPOSE) run --rm jimu-init ./jimu migrate up

seed: ensure-image ## 按需构建所选 PROFILE 镜像并在当前 Compose 栈插入初始数据
	$(COMPOSE_ENV) $(COMPOSE) run --rm jimu-init ./jimu seed

##@ 数据库与备份

migrate-down: ensure-image ## 按需构建所选 PROFILE 镜像并在当前 Compose 栈回滚最后一次迁移
	$(COMPOSE_ENV) $(COMPOSE) run --rm jimu-init ./jimu migrate down

migrate-status: ## 在运行中的 server 容器查看迁移状态（不构建镜像）
	$(COMPOSE_ENV) $(COMPOSE) exec -T server ./jimu migrate status

backup: ## 主机侧备份数据库
	@deploy/scripts/backup.sh

restore: ## 主机侧恢复数据库（BACKUP_FILE=<path>）
	@deploy/scripts/restore.sh $(BACKUP_FILE)

build-backup-image: ## 构建备份任务镜像 jimu-backup
	docker build -f deploy/backup/Dockerfile -t jimu-backup:latest --build-arg PG_CLIENT_VERSION=$(or $(PG_CLIENT_VERSION),17) .

compose-db-backup: ## 在数据库容器内备份到 ./backups
	$(COMPOSE_ENV) $(COMPOSE) exec -T mariadb bash /opt/jimu/scripts/backup.sh /backups

compose-db-restore: ## 在数据库容器内恢复（FILE=/backups/<name>.sql.gz）
	@test -n "$(FILE)" || { echo "❌ 用法: make compose-db-restore FILE=/backups/jimu_YYYYmmdd_HHMMSS.sql.gz"; exit 1; }
	$(COMPOSE_ENV) $(COMPOSE) exec -T -e FORCE=1 mariadb bash /opt/jimu/scripts/restore.sh "$(FILE)"

test-backup-restore: ## 备份/恢复往返测试（CONTAINER=<name>）
	@./scripts/test_backup_restore.sh $(CONTAINER)

##@ 质量门禁

test: ## 运行测试（root 与 tools 两个模块）
	$(ROOT_GO) test ./... -v
	$(TOOLS_GO) test ./... -v

test-tools: ## 只运行 tools 模块测试
	$(TOOLS_GO) test ./... -v

test-coverage: ## 运行测试并生成覆盖率报告（两个模块合并，coverage.out + coverage.html）
	@set -euo pipefail; \
	tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	$(ROOT_GO) test ./... -coverprofile="$$tmp/root.out"; \
	$(TOOLS_GO) test ./... -coverprofile="$$tmp/tools.out"; \
	bash scripts/test_shards.sh merge-cover "$$tmp" coverage.out; \
	(cd tools && go tool cover -html="$(CURDIR)/coverage.out" -o "$(CURDIR)/coverage.html"); \
	echo "Coverage report: coverage.html"

test-coverage-check: ## 校验全仓覆盖率阈值与逐包下限
	@COVERAGE=$$(cd tools && go tool cover -func="$(CURDIR)/coverage.out" | grep -E '^total:' | awk '{print $$3}' | sed 's/%//'); \
	THRESHOLD=70; \
	printf '%s' "$${COVERAGE}" | grep -Eq '^[0-9]+([.][0-9]+)?$$' || { echo "❌ 无法解析总覆盖率：go tool cover -func 失败，或 coverage.out 陈旧/不可读（COVERAGE='$${COVERAGE}'）"; exit 1; }; \
	echo "📈 Total coverage: $${COVERAGE}%"; \
	if [ $$(awk "BEGIN{print ($${COVERAGE}<$${THRESHOLD})}") -eq 1 ]; then \
		echo "❌ Coverage $${COVERAGE}% is below threshold $${THRESHOLD}%"; \
		(cd tools && go tool cover -func="$(CURDIR)/coverage.out"); exit 1; \
	fi; \
	echo "✅ Coverage check passed ($${COVERAGE}% >= $${THRESHOLD}%)"
	@bash scripts/check_coverage_floors.sh coverage.out

test-race: ## 运行竞争检测测试（两个模块）
	$(ROOT_GO) test -race ./...
	$(TOOLS_GO) test -race ./...

vet: ## 静态分析（两个模块）
	$(ROOT_GO) vet ./...
	$(TOOLS_GO) vet ./...

fmt: ## 格式化代码（两个模块）
	$(ROOT_GO) fmt ./...
	$(TOOLS_GO) fmt ./...

fmt-check: ## 检查代码格式（不修改；覆盖两个模块，跳过本地生成/工具目录）
	@echo "Checking gofmt..."
	@files=$$(find . -type d \( -name .git -o -name .superpowers -o -name .overlay -o -name vendor \) -prune -o -type f -name '*.go' -print); \
	if [ -n "$$files" ] && gofmt -l $$files | grep -q .; then \
		echo "以下文件需要格式化:"; \
		gofmt -l $$files; \
		exit 1; \
	else \
		echo "所有文件格式正确"; \
	fi

lint: ## 静态检查（两个模块；版本与 CI 一致）
	@set -e; \
	config="$(CURDIR)/.golangci.yml"; \
	lint_one() { \
		dir="$$1"; \
		if command -v golangci-lint >/dev/null 2>&1 && golangci-lint version 2>/dev/null | grep -qw "$(LINT_VERSION:v%=%)"; then \
			(cd "$$dir" && golangci-lint run --config "$$config" ./...); \
		elif command -v golangci-lint >/dev/null 2>&1; then \
			echo "本地 golangci-lint 版本与 CI（$(LINT_VERSION)）不一致，改用 go run 固定版本"; \
			(cd "$$dir" && go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(LINT_VERSION) run --config "$$config" ./...); \
		else \
			echo "golangci-lint 未安装，使用 go vet 替代"; \
			(cd "$$dir" && go vet ./...); \
		fi; \
	}; \
	lint_one "$(CURDIR)" && lint_one "$(CURDIR)/tools"

check-dependency-direction: ## 校验 root 模块不 import jimu/tools
	@bash scripts/check_dependency_direction.sh

check-log-usage: ## 检查结构化日志调用（两个模块）
	@$(TOOLS_GO) run ./logcheck jimu/internal/... jimu/cmd/... jimu/tools/...

check-capabilities: ## 校验能力声明、迁移、驱动与资产归属
	@$(TOOLS_GO) run ./checkcapabilities

metadata-sync: ## 从运行时描述符刷新 internal/capmeta/data_gen.go
	@$(TOOLS_GO) run ./cmd/metadata-gen -out ../internal/capmeta/data_gen.go

metadata-check: ## 校验 capability 元数据与运行时描述符一致
	@$(TOOLS_GO) run ./cmd/metadata-gen -out ../internal/capmeta/data_gen.go -check

test-fast: ## 运行精简测试（-short，跳过真实构建/启动门禁）
	@$(ROOT_GO) test -short ./...
	@$(TOOLS_GO) test -short ./...

check-templates: ## 生成最小项目并执行构建与能力门禁
	JIMU_HEAVY_MATRIX=1 $(TOOLS_GO) test ./generator -run TestTemplatesDrift -count=1 -timeout 30m

bundle-pack: ## 生成确定性的 template bundle 归档（release 构建内嵌）
	@$(TOOLS_GO) run ./cmd/bundlepack --root "$(CURDIR)" --output "$(CURDIR)/$(BUNDLE_ARCHIVE)"

bundle-check: ## 检查 template bundle 根、归档与 git tracked 文件是否一致
	@$(TOOLS_GO) test ./internal/templatebundle -count=1
	@if [ -f "$(CURDIR)/$(BUNDLE_ARCHIVE)" ]; then $(TOOLS_GO) run ./cmd/bundlepack --root "$(CURDIR)" --output "$(CURDIR)/$(BUNDLE_ARCHIVE)" --check; fi

bundle-meta: ## 生成开发用 template-bundle.json（不入 embedded bundle）
	@$(TOOLS_GO) run ./bundlemeta --root "$(CURDIR)" --version "$(APP_VERSION)" --commit "$$(git rev-parse --short HEAD 2>/dev/null || true)" --contract v0.1 --output "$(CURDIR)/template-bundle.json"

bundle-sync: bundle-pack bundle-meta ## 重新生成 template bundle 归档与 template-bundle.json

bundle-release-check: bundle-pack ## 以 release 标签构建 CLI 并验证内嵌归档可在仓库外运行
	@$(TOOLS_GO) run ./cmd/bundlepack --root "$(CURDIR)" --output "$(CURDIR)/$(BUNDLE_ARCHIVE)" --check
	@set -euo pipefail; \
	work="$$(mktemp -d "$${TMPDIR:-/tmp}/jimu-release-bundle.XXXXXX")"; \
	trap 'rm -rf "$$work"' EXIT; \
	$(TOOLS_GO) build -tags release -o "$$work/jimu" ./cmd/jimu; \
	(cd "$$work" && ./jimu version >/dev/null && ./jimu new release-smoke --profile=minimal --dry-run >/dev/null); \
	echo "✅ release-tag CLI embedded bundle smoke passed"

test-scaffold-official: ## 运行两个官方模板的发布门禁（需 Docker）
	JIMU_HEAVY_MATRIX=1 $(TOOLS_GO) test ./generator -count=1 -timeout 30m -v -run '$(SCAFFOLD_OFFICIAL_TESTS)'

test-scaffold-audit: ## 审计 minimal/auth 生成产物的构建、Compose 与 Secret 接线
	JIMU_HEAVY_MATRIX=1 $(TOOLS_GO) test ./generator -count=1 -timeout 30m -v -run '$(SCAFFOLD_AUDIT_TESTS)'

test-scaffold-matrix: ## 运行完整生成器矩阵（夜间/手动；需 Docker）
	JIMU_HEAVY_MATRIX=1 JIMU_TEST_GOCACHE="$${JIMU_TEST_GOCACHE:-$(SCAFFOLD_TEST_GOCACHE)}" $(TOOLS_GO) test ./generator -count=1 -timeout 60m -v

test-scaffold-upgrade: ## 运行升级事务与退役模板拒绝门禁（现场生成 auth，需 Docker）
	JIMU_HEAVY_MATRIX=1 $(TOOLS_GO) test ./generator -count=1 -timeout 30m -v -run '$(SCAFFOLD_UPGRADE_TESTS)'

test-scaffold-composition: ## 运行固定 pairwise 组合与冲突负例门禁
	JIMU_HEAVY_MATRIX=1 $(TOOLS_GO) test ./generator -count=1 -timeout 30m -v -run '$(SCAFFOLD_COMPOSITION_TESTS)'

clean-room-e2e: ## 用本地 Release CLI 在临时目录验证 minimal/auth（需 Docker）
	@set -euo pipefail; \
	work="$$(mktemp -d "$${TMPDIR:-/tmp}/jimu-clean-room.XXXXXX")"; \
	trap 'chmod -R u+w "$$work" 2>/dev/null || true; rm -rf "$$work"' EXIT; \
	CGO_ENABLED=0 $(TOOLS_GO) build -o "$$work/jimu" ./cmd/jimu; \
	JIMU_BIN="$$work/jimu" WORKDIR="$$work/projects" bash scripts/clean_room_e2e.sh

profiles-check: ## 构建全部形态并检查依赖闭包
	@bash scripts/check_profiles.sh

compose-report: ## 生成形态编译面报告（按需）
	@$(TOOLS_GO) run ./composereport

check-skills: ## 校验 Agent skill 契约
	@./scripts/check_skills.sh

skills-install: ## 安装 skills/ 到 Agent 发现路径
	@./scripts/install_skills.sh

swagger: ## 生成 OpenAPI 文档
	@assets=$$($(TOOLS_GO) run ./profileassets "$(PROFILE)") || exit 1; \
	printf '%s\n' "$$assets" | grep -qx 'docs/openapi' || { echo "SKIP swagger：形态 $(PROFILE) 未编入 apidocs"; exit 0; }; \
	echo "$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE)"; \
	$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE)

swagger-check: ## 校验 OpenAPI 文档为最新
	@assets=$$($(TOOLS_GO) run ./profileassets "$(PROFILE)") || exit 1; \
	printf '%s\n' "$$assets" | grep -qx 'docs/openapi' || { echo "SKIP swagger-check：形态 $(PROFILE) 未编入 apidocs"; exit 0; }; \
	echo "$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE)"; \
	$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE) >/dev/null || exit 1; \
	git diff --exit-code docs/openapi || { echo "❌ docs/openapi 不是最新，请运行 make swagger"; exit 1; }; \
	echo "✅ OpenAPI 文档为最新"

smoke-check: ## 校验自动化脚本语法（全量 bash -n）
	@set -e; \
	count=0; failed=0; \
	for script in $$(find scripts deploy -type f -name '*.sh' | sort); do \
		count=$$((count+1)); \
		bash -n "$$script" || failed=1; \
	done; \
	[ "$$count" -gt 0 ] || { echo "❌ 未找到任何 .sh 脚本"; exit 1; }; \
	[ "$$failed" -eq 0 ] || { echo "❌ Smoke 脚本语法检查失败"; exit 1; }; \
	echo "✅ Smoke 脚本语法正确（$$count 个脚本）"

compose-check: ## 运行隔离 Compose 与 API 契约验证
	@./scripts/test_compose_runtime.sh

govulncheck: ## 扫描可达依赖漏洞（两个模块）
	@$(ROOT_GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...
	@(cd tools && go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...)

check-makefile: ## 校验 Makefile 生命周期、镜像缓存与 Secret 接线
	@./scripts/test_makefile_contract.sh

check-gate-selectors: ## 校验 SCAFFOLD_*_TESTS 选择器至少匹配一个真实测试
	@set -e; \
	list=$$($(TOOLS_GO) test ./generator -list '.*'); \
	for name in $$(grep -oE '^SCAFFOLD_[A-Z_]+_TESTS' Makefile | sort -u); do \
		selector=$$(sed -n "s/^$${name}[[:space:]]*:=[[:space:]]*//p" Makefile); \
		if ! printf '%s\n' "$$list" | grep -Eq -- "$$selector"; then \
			echo "❌ $$name 选择器未匹配任何测试：$$selector" >&2; exit 1; \
		fi; \
	done; \
	echo "✅ SCAFFOLD_*_TESTS 选择器均匹配到真实测试"

check-config: ## 校验 Secret、Compose、observability 与部署 manifest 契约
	@./scripts/test_init_secrets.sh
	@./scripts/test_config_contracts.sh all

# 门禁列表单一来源：新增/删除一个检查只改 CI_CHECKS；其余入口按差异派生。
CI_CHECKS := fmt-check vet lint check-dependency-direction check-log-usage check-capabilities metadata-check profiles-check check-makefile check-gate-selectors check-config test-coverage test-coverage-check test-race swagger-check smoke-check build govulncheck

check: $(filter-out test-coverage test-coverage-check test-race swagger-check smoke-check build govulncheck,$(CI_CHECKS)) test ## 运行开发质量门禁
	@echo "✅ All checks passed"

ci: $(CI_CHECKS) test-scaffold-official ## 运行本地 CI（官方模板门禁）
	@echo "✅ All local CI checks passed (official)"

ci-full: $(CI_CHECKS) test-scaffold-matrix ## 运行完整本地 CI（含 full 脚手架矩阵）
	@echo "✅ All local CI checks passed (full)"

release-check-fast: $(filter-out lint test-coverage test-coverage-check test-race swagger-check smoke-check build,$(CI_CHECKS)) test bundle-check bundle-release-check compose-check ## 运行发布前快速检查（不含完整脚手架矩阵）
	@echo "Fast release checks passed (full scaffold matrix skipped)"

release-check: release-check-fast test-scaffold-matrix ## 运行发布前检查（含完整脚手架矩阵）
	@echo "All checks passed"

##@ 工具

proto: ## 重新生成 gRPC 代码
	@command -v protoc >/dev/null 2>&1 || { echo "protoc 未安装: brew install protobuf"; exit 1; }
	@command -v protoc-gen-go >/dev/null 2>&1 || { echo "protoc-gen-go 未安装: go install google.golang.org/protobuf/cmd/protoc-gen-go@latest"; exit 1; }
	@command -v protoc-gen-go-grpc >/dev/null 2>&1 || { echo "protoc-gen-go-grpc 未安装: go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest"; exit 1; }
	protoc --go_out=. --go_opt=module=jimu \
	       --go-grpc_out=. --go-grpc_opt=module=jimu \
	       proto/jimu/v1/*.proto
	@echo "gRPC 代码已重新生成"

bench: ## 运行性能基准测试
	go test -bench=. -benchmem -run='^$$' ./internal/shared/id/... ./internal/capabilities/auth/application/... ./internal/capabilities/notification/... ./internal/platform/http/... ./internal/capabilities/queue/...

bench-ci: ## 运行性能回归门禁
	@./scripts/bench_ci.sh --absolute

loadtest: ## 本地 HTTP 压测
	@./scripts/loadtest.sh

cli: build-cli ## 编译 CLI

hooks: ## 启用仓库 git hooks
	git config core.hooksPath githooks
	@echo "git hooks enabled (hooksPath=githooks: commit-msg + pre-commit wrapper)"
