.PHONY: help build build-server build-cli clean dev
.PHONY: image ensure-image init prepare-secrets prepare-observability-secrets
.PHONY: up up-observability demo demo-e2e down restart status logs adminer
.PHONY: migrate migrate-down migrate-status seed
.PHONY: backup restore build-backup-image compose-db-backup compose-db-restore test-backup-restore
.PHONY: test test-coverage test-cover test-coverage-check test-coverage-check-local test-race check-makefile check-config
.PHONY: vet fmt fmt-check lint check-log-usage check-capabilities check-templates bundle-check bundle-meta test-scaffold-official test-scaffold-audit test-scaffold-matrix test-scaffold-upgrade test-scaffold-composition
.PHONY: profiles-check compose-report compose-report-check check-skills skills-install
.PHONY: check-gate-selectors swagger swagger-check smoke-check compose-check govulncheck check ci ci-full release-check release-check-fast clean-room-e2e
.PHONY: proto bench bench-ci loadtest cli all hooks

.DEFAULT_GOAL := help
.NOTPARALLEL: up up-observability

BIN_DIR := bin
# PROFILE 是编译形态；build、image、migrate、seed 与 dev 必须使用同一个值。
PROFILE ?= full
SERVER_PKG := ./cmd/server
SERVER_BIN = $(BIN_DIR)/jimu-server$(if $(filter-out full,$(PROFILE)),-$(PROFILE),)
CLI_BIN = $(BIN_DIR)/jimu-cli$(if $(filter-out full,$(PROFILE)),-$(PROFILE),)
SERVER_CMD := cmd/server/main.go
CLI_PKG := ./cmd/cli

# official 档覆盖两个官方模板的发布门禁；full 仍由 test-scaffold-matrix 运行全部生成器用例。
#   - TestAuthPresetEmptyDatabaseEndToEnd 需要 Docker（bare MySQL/Redis 容器）；
#   - TestOfficialPresetAudit 生成 minimal/auth 两棵树并检查构建、Compose 与 Secret 接线；
#   - TestAuditInitSecretsUsesComposeProjectName 用假 docker 钉住卷探测使用 Compose 项目名。
# TestPresetBudgets 与 TestMinimalPresetStartsWithoutDependencies 不需要 Docker，已在
# CI (PR) 的 race 分片里全量跑过，这里再跑一遍是纯重复（实测 +44s），故不在 official。
SCAFFOLD_OFFICIAL_TESTS := ^(TestAuthPresetEmptyDatabaseEndToEnd|TestOfficialPresetAudit|TestAuditInitSecretsUsesComposeProjectName)$
SCAFFOLD_AUDIT_TESTS := ^(TestOfficialPresetAudit|TestAuditInitSecretsUsesComposeProjectName)$
SCAFFOLD_UPGRADE_TESTS := ^(TestUpgradeFixtures|TestUpgradeRejectsRetiredTemplates)$
SCAFFOLD_COMPOSITION_TESTS := ^(TestRepresentativeCompositionMatrix|TestCompositionMatrixBudget|TestCompositionNegativeMatrix)$

ENV ?= dev
VERSION ?= dev
APP_VERSION ?= dev
# 与 release.yml 一致：CLI 自报的 template bundle 元数据必须能通过 `--from` 校验。
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(APP_VERSION) -X jimu.BundleVersion=$(APP_VERSION) -X jimu.BundleCommit=$(GIT_COMMIT) -X jimu.ContractVersion=v0.1 -X jimu/internal/profiles.Version=$(APP_VERSION)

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

SWAG := go run -mod=mod github.com/swaggo/swag/cmd/swag
# Upgrade fixtures are complete nested modules with their own response package;
# keep swag from resolving duplicate package names outside the framework module.
SWAG_EXCLUDE ?= tools/generator/testdata
LINT_VERSION ?= v2.15.0
GOVULNCHECK_VERSION ?= v1.8.0

##@ 入门

help: ## 显示帮助
	@awk 'BEGIN { FS = ":.*## "; printf "\nJimu Backend Framework\n\nUsage:\n  make <target>\n" } /^##@/ { printf "\n%s\n", substr($$0, 5) } /^[a-zA-Z0-9_.-]+:.*## / { printf "  make %-24s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

##@ 本地开发

build: build-server build-cli ## 编译本机 server 和 CLI（不构建镜像）

build-server: ## 编译本机服务端（PROFILE=<name>）
	@mkdir -p $(BIN_DIR)
	overlay="$$(go run ./tools/profileoverlay "$(PROFILE)")" && go build -ldflags "$(LDFLAGS)" -overlay="$$overlay" -o $(SERVER_BIN) $(SERVER_PKG)

build-cli: ## 编译本机 CLI（PROFILE=<name>）
	@mkdir -p $(BIN_DIR)
	overlay="$$(go run ./tools/profileoverlay "$(PROFILE)")" && go build -ldflags "$(LDFLAGS)" -overlay="$$overlay" -o $(CLI_BIN) $(CLI_PKG)

dev: ## 启动依赖、迁移/种子并以 air 热重载（PROFILE=<name>）
	ENV=$(ENV) PROFILE=$(PROFILE) ./scripts/dev.sh

clean: ## 清理构建产物
	rm -rf $(BIN_DIR)
	rm -rf .overlay
	rm -f coverage.out coverage.html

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

test: ## 运行测试
	go test ./... -v

test-coverage: ## 运行测试并生成覆盖率报告
	go test ./... -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

test-cover: ## 运行测试并生成 coverage.out
	go test ./... -coverprofile=coverage.out

test-coverage-check: ## 校验全仓覆盖率阈值与逐包下限
	@COVERAGE=$$(go tool cover -func=coverage.out | grep -E '^total:' | awk '{print $$3}' | sed 's/%//'); \
	THRESHOLD=70; \
	printf '%s' "$${COVERAGE}" | grep -Eq '^[0-9]+([.][0-9]+)?$$' || { echo "❌ 无法解析总覆盖率：go tool cover -func 失败，或 coverage.out 陈旧/不可读（COVERAGE='$${COVERAGE}'）"; exit 1; }; \
	echo "📈 Total coverage: $${COVERAGE}%"; \
	if [ $$(awk "BEGIN{print ($${COVERAGE}<$${THRESHOLD})}") -eq 1 ]; then \
		echo "❌ Coverage $${COVERAGE}% is below threshold $${THRESHOLD}%"; \
		go tool cover -func=coverage.out; exit 1; \
	fi; \
	echo "✅ Coverage check passed ($${COVERAGE}% >= $${THRESHOLD}%)"
	@bash scripts/check_coverage_floors.sh coverage.out

test-coverage-check-local: ## 本地覆盖率检查（SKIP_COVERAGE_FLOORS=1）
	SKIP_COVERAGE_FLOORS=1 $(MAKE) --no-print-directory test-coverage-check

test-race: ## 运行竞争检测测试
	go test -race ./...

vet: ## 静态分析
	go vet ./...

fmt: ## 格式化代码
	go fmt ./...

fmt-check: ## 检查代码格式（不修改）
	@echo "Checking gofmt..."
	@if gofmt -l . | grep -q .; then \
		echo "以下文件需要格式化:"; \
		gofmt -l .; \
		exit 1; \
	else \
		echo "所有文件格式正确"; \
	fi

lint: ## 静态检查（版本与 CI 一致）
	@if command -v golangci-lint >/dev/null 2>&1 && golangci-lint version 2>/dev/null | grep -qw "$(LINT_VERSION:v%=%)"; then \
		golangci-lint run ./...; \
	elif command -v golangci-lint >/dev/null 2>&1; then \
		echo "本地 golangci-lint 版本与 CI（$(LINT_VERSION)）不一致，改用 go run 固定版本"; \
		go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(LINT_VERSION) run ./...; \
	else \
		echo "golangci-lint 未安装，使用 go vet 替代"; \
		go vet ./...; \
	fi

check-log-usage: ## 检查结构化日志调用
	@go run ./tools/logcheck "./internal/..." "./cmd/..." "./tools/..."

check-capabilities: ## 校验能力声明、迁移、驱动与资产归属
	@go run ./tools/checkcapabilities

check-templates: ## 生成最小项目并执行构建与能力门禁
	JIMU_HEAVY_MATRIX=1 go test ./tools/generator/ -run TestTemplatesDrift -count=1 -timeout 30m

bundle-check: ## 检查 embedded template bundle 与 git tracked 文件是否一致
	@go test . -run TestTemplateBundleMatchesTrackedFiles -count=1

bundle-meta: ## 生成开发用 template-bundle.json（不入 embedded bundle）
	@go run ./tools/bundlemeta --root . --version "$(APP_VERSION)" --commit "$$(git rev-parse --short HEAD 2>/dev/null || true)" --contract v0.1 --output template-bundle.json

test-scaffold-official: ## 运行两个官方模板的发布门禁（需 Docker）
	JIMU_HEAVY_MATRIX=1 go test ./tools/generator/ -count=1 -timeout 30m -v -run '$(SCAFFOLD_OFFICIAL_TESTS)'

test-scaffold-audit: ## 审计 minimal/auth 生成产物的构建、Compose 与 Secret 接线
	JIMU_HEAVY_MATRIX=1 go test ./tools/generator/ -count=1 -timeout 30m -v -run '$(SCAFFOLD_AUDIT_TESTS)'

test-scaffold-matrix: ## 运行完整生成器矩阵（夜间/手动；需 Docker）
	JIMU_HEAVY_MATRIX=1 go test ./tools/generator/ -count=1 -timeout 60m -v

test-scaffold-upgrade: ## 运行升级事务与退役模板拒绝门禁（现场生成 auth，需 Docker）
	JIMU_HEAVY_MATRIX=1 go test ./tools/generator/ -count=1 -timeout 30m -v -run '$(SCAFFOLD_UPGRADE_TESTS)'

test-scaffold-composition: ## 运行固定 pairwise 组合与冲突负例门禁
	JIMU_HEAVY_MATRIX=1 go test ./tools/generator/ -count=1 -timeout 30m -v -run '$(SCAFFOLD_COMPOSITION_TESTS)'

clean-room-e2e: ## 用本地 Release CLI 在临时目录验证 minimal/auth（需 Docker）
	@set -euo pipefail; \
	work="$$(mktemp -d "$${TMPDIR:-/tmp}/jimu-clean-room.XXXXXX")"; \
	trap 'chmod -R u+w "$$work" 2>/dev/null || true; rm -rf "$$work"' EXIT; \
	CGO_ENABLED=0 go build -o "$$work/jimu" ./cmd/jimu; \
	JIMU_BIN="$$work/jimu" WORKDIR="$$work/projects" bash scripts/clean_room_e2e.sh

profiles-check: ## 构建全部形态并检查依赖闭包
	@bash scripts/check_profiles.sh

compose-report: ## 生成形态编译面报告
	@go run ./tools/composereport

compose-report-check: ## 校验形态编译面报告无漂移
	@go run ./tools/composereport -check

check-skills: ## 校验 Agent skill 契约
	@./scripts/check_skills.sh

skills-install: ## 安装 skills/ 到 Agent 发现路径
	@./scripts/install_skills.sh

swagger: ## 生成 OpenAPI 文档
	@assets=$$(go run ./tools/profileassets "$(PROFILE)") || exit 1; \
	printf '%s\n' "$$assets" | grep -qx 'docs/openapi' || { echo "SKIP swagger：形态 $(PROFILE) 未编入 apidocs"; exit 0; }; \
	echo "$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE)"; \
	$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE)

swagger-check: ## 校验 OpenAPI 文档为最新
	@assets=$$(go run ./tools/profileassets "$(PROFILE)") || exit 1; \
	printf '%s\n' "$$assets" | grep -qx 'docs/openapi' || { echo "SKIP swagger-check：形态 $(PROFILE) 未编入 apidocs"; exit 0; }; \
	echo "$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE)"; \
	$(SWAG) init -g $(SERVER_CMD) -o docs/openapi --exclude=$(SWAG_EXCLUDE) >/dev/null || exit 1; \
	git diff --exit-code docs/openapi || { echo "❌ docs/openapi 不是最新，请运行 make swagger"; exit 1; }; \
	echo "✅ OpenAPI 文档为最新"

smoke-check: ## 校验自动化脚本语法
	@bash -n scripts/dev.sh
	@bash -n scripts/ensure-image.sh
	@bash -n scripts/test_shards.sh
	@bash -n scripts/check_ci_gate.sh
	@bash -n scripts/test_compose_runtime.sh
	@bash -n deploy/scripts/install_db_clients.sh
	@bash -n deploy/scripts/db_common.sh
	@bash -n deploy/scripts/backup.sh
	@bash -n deploy/scripts/restore.sh
	@bash -n deploy/scripts/observability.sh
	@bash -n scripts/test_backup_restore.sh
	@bash -n scripts/test_config_contracts.sh
	@bash -n scripts/test_init_secrets.sh
	@echo "✅ Smoke 脚本语法正确"

compose-check: ## 运行隔离 Compose 与 API 契约验证
	@./scripts/test_compose_runtime.sh

govulncheck: ## 扫描可达依赖漏洞
	@go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

check-makefile: ## 校验 Makefile 生命周期、镜像缓存与 Secret 接线
	@./scripts/test_makefile_contract.sh

check-gate-selectors: ## 校验 SCAFFOLD_*_TESTS 选择器至少匹配一个真实测试
	@go run ./tools/checkgateselectors

check-config: ## 校验 Secret、Compose、observability 与部署 manifest 契约
	@./scripts/test_init_secrets.sh
	@./scripts/test_config_contracts.sh all

check: fmt-check vet lint check-log-usage check-capabilities profiles-check compose-report-check check-makefile check-gate-selectors check-config test ## 运行开发质量门禁
	@echo "✅ All checks passed"

CI_CHECKS := fmt-check vet lint check-log-usage check-capabilities profiles-check compose-report-check check-makefile check-gate-selectors check-config test-cover test-coverage-check-local test-race swagger-check smoke-check build govulncheck

ci: $(CI_CHECKS) test-scaffold-official ## 运行本地 CI（官方模板门禁）
	@echo "✅ All local CI checks passed (official)"

ci-full: $(CI_CHECKS) test-scaffold-matrix ## 运行完整本地 CI（含 full 脚手架矩阵）
	@echo "✅ All local CI checks passed (full)"

release-check-fast: fmt-check vet check-log-usage check-capabilities profiles-check compose-report-check check-makefile check-gate-selectors check-config bundle-check test govulncheck compose-check ## 运行发布前快速检查（不含完整脚手架矩阵）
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

all: fmt vet test build ## 格式化、静态检查、测试并编译

hooks: ## 启用仓库 git hooks
	git config core.hooksPath githooks
	@echo "git hooks enabled (hooksPath=githooks: commit-msg + pre-commit wrapper)"
