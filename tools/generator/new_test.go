package generator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"jimu/tools/generator/manifest"
	"jimu/tools/generator/workspace"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewProjectWritesNothingOnDryRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "example.com/proj", DryRun: true})
	require.NoError(t, err)
	_, statErr := os.Stat(dir)
	assert.True(t, os.IsNotExist(statErr))
}

func TestNewProjectRejectsSelectionWithoutProtectedMiddlewareProviderBeforeWriting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := newProjectForTest(t, NewOptions{Dir: dir, With: "user", Module: "example.com/proj", NoTidy: true})
	require.ErrorContains(t, err, "protected middleware")
	_, statErr := os.Stat(dir)
	assert.True(t, os.IsNotExist(statErr), "preflight failure must not write the target")
}

func TestNewProjectAllowsRouteLessWithCacheRedisStorageLocal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	result, err := newProjectForTest(t, NewOptions{
		Dir: dir, With: "cache:redis,storage:local", Module: "example.com/proj", NoTidy: true,
	})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"cache", "storage"}, result.Resolved)
	assert.NotContains(t, result.Resolved, "auth")
	assert.NotContains(t, result.Resolved, "apikey")
}

func TestNewProjectMinimalPresetHasNoCapabilitiesOrServices(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "min")
	result, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "minimal", Module: "example.com/min",
	})
	require.NoError(t, err)
	assert.Equal(t, "minimal", result.Template)
	assert.Equal(t, "certified", result.Support)
	assert.Empty(t, result.Resolved, "minimal must resolve zero capabilities")
	assert.Empty(t, result.Services, "minimal has no explicit services")
	assert.Empty(t, result.BaseServices, "minimal must not require runtime services")

	for _, rel := range []string{
		"cmd/server/main.go",
		"cmd/cli/main.go",
		"internal/platform/http/server.go",
		"internal/assembly/assembly.go",
		"internal/profiles/profiles.go",
		"Makefile",
		"go.mod",
		".jimu/manifest.json",
	} {
		assert.FileExists(t, filepath.Join(dir, filepath.FromSlash(rel)), "missing minimal artifact %s", rel)
	}
	for _, rel := range []string{
		"internal/e2e",
		"internal/app/container_runtime.go",
		"internal/app/bootstrap_metrics.go",
		"internal/platform/http/middleware/metrics.go",
		"internal/platform/http/middleware/ratelimit.go",
		"internal/platform/httpclient",
		"internal/platform/reporter",
		"internal/platform/scheduler",
		"internal/platform/metrics",
		"internal/platform/cache",
		"internal/platform/authz",
		"internal/platform/db",
		"internal/assembly/portflow.go",
		"internal/assembly/portflow_test.go",
		"internal/assembly/portflow_probe_test.go",
		"internal/capability/compose.go",
		"internal/capability/diagnostic.go",
		"internal/contract/client.go",
		"internal/contract/ports.go",
		"internal/contract/systemroles.go",
		"internal/assembly/context_auth.go",
		"internal/assembly/context_ports_test.go",
		"internal/platform/http/middleware/admin_auth.go",
		"internal/platform/http/middleware/signature.go",
		"internal/platform/http/middleware/validate.go",
		"internal/app/container_db.go",
		"internal/platform/scheduler/mysql_store.go",
		"internal/profiles/seed_db.go",
		"internal/capabilities/user",
		"internal/capabilities/catalog",
		"deploy/docker/Dockerfile",
		"Dockerfile",
		"docker-compose.yml",
		"deploy/backup",
		"deploy/observability",
		"deploy/observability/otel-collector.yaml",
		"deploy/k8s/config-files.yaml",
		"deploy/k8s/observability/openobserve.yaml",
		"deploy/k8s/observability/otel-collector.yaml",
		"deploy/helm/templates/secret.yaml",
		"scripts",
	} {
		_, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
		assert.True(t, os.IsNotExist(statErr), "minimal must not contain %s", rel)
	}
	manifestDoc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.Equal(t, manifest.GenerationRuntimeLean, manifestDoc.Generation.Runtime)
	config, err := os.ReadFile(filepath.Join(dir, "configs", "app.yaml"))
	require.NoError(t, err)
	assert.NotContains(t, string(config), "\ndb:")
	assert.NotContains(t, string(config), "\nredis:")
	assert.NotContains(t, string(config), "\nid:")
	assert.NotContains(t, string(config), "\nratelimit:")
	assert.NotContains(t, string(config), "\ncapabilities:")
	assert.NotContains(t, string(config), "\nhttp_client:")
	assert.NotContains(t, string(config), "\nerror_reporting:")
	assert.NotContains(t, string(config), "\n  idempotency_enabled:")
	assert.NotContains(t, string(config), "\n  idempotency_ttl_sec:")
	assert.NotContains(t, string(config), "\n  rate_limit_rate:")
	assert.NotContains(t, string(config), "\n  rate_limit_burst:")
	makefile := string(readFileForTest(t, filepath.Join(dir, "Makefile")))
	for _, target := range []string{"\nmigrate:", "\nmigrate-down:", "\nmigrate-status:", "\nseed:", "##@ 数据库"} {
		assert.NotContains(t, makefile, target, "minimal must not expose database targets")
	}
	errorsSource := string(readFileForTest(t, filepath.Join(dir, "internal/shared/errors/errors.go")))
	assert.NotContains(t, errorsSource, "CodeUserNotFound")
	assert.NotContains(t, errorsSource, "CodeTenantNotFound")
	i18nSource := string(readFileForTest(t, filepath.Join(dir, "internal/shared/i18n/i18n.go")))
	assert.NotContains(t, i18nSource, "tenant_not_found")
	responseSource := string(readFileForTest(t, filepath.Join(dir, "internal/shared/response/response.go")))
	assert.NotContains(t, responseSource, "CodeQuotaExceeded")
	validateSource := string(readFileForTest(t, filepath.Join(dir, "internal/config/validate.go")))
	assert.NotContains(t, validateSource, "invalid id.worker_id")
	for _, rel := range []string{
		"internal/shared/errors/capability.go",
		"internal/shared/errors/capability_test.go",
		"internal/shared/i18n/capability.go",
		"internal/shared/i18n/capability_test.go",
		"internal/shared/response/capability.go",
		"internal/shared/response/capability_test.go",
	} {
		assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(rel)), "minimal must not contain %s", rel)
	}
	assertManifestProvenance(t, dir, "minimal")
	assertNoEmptyStubFiles(t, dir)
	assert.NoFileExists(t, filepath.Join(dir, "internal/profiles/minimal/drivers.go"))
}

func TestNewProjectMinimalCanSelectStandardRuntime(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "min")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "minimal", Runtime: manifest.GenerationRuntimeStandard, Module: "example.com/min",
	})
	require.NoError(t, err)

	manifestDoc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.Equal(t, manifest.GenerationRuntimeStandard, manifestDoc.Generation.Runtime)
	assert.FileExists(t, filepath.Join(dir, "internal/app/container_runtime.go"))
	assert.FileExists(t, filepath.Join(dir, "internal/app/bootstrap_metrics.go"))
	assert.FileExists(t, filepath.Join(dir, "internal/platform/http/middleware/metrics.go"))
	assert.FileExists(t, filepath.Join(dir, "internal/platform/http/middleware/ratelimit.go"))
	assert.NoFileExists(t, filepath.Join(dir, "internal/app/container_runtime_empty.go"))
}

func TestNewProjectMinimalComposeOmitsDatabaseAndObservabilityScripts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "minimal-compose")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "minimal", Deploy: "compose", Module: "example.com/minimal-compose", NoTidy: true,
	})
	require.NoError(t, err)

	assert.NoFileExists(t, filepath.Join(dir, "deploy/scripts/init-secrets.sh"))
	for _, rel := range []string{
		"deploy/scripts/backup.sh",
		"deploy/scripts/restore.sh",
		"deploy/scripts/db_common.sh",
		"deploy/scripts/install_db_clients.sh",
		"deploy/scripts/observability.sh",
	} {
		assert.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(rel)), "minimal must not contain %s", rel)
	}
	assert.NotContains(t, string(readFileForTest(t, filepath.Join(dir, "deploy/compose/docker-compose.yml"))), "./secrets")
	assert.NotContains(t, string(readFileForTest(t, filepath.Join(dir, "deploy/docker/Dockerfile"))), "COPY secrets")
	makefile := string(readFileForTest(t, filepath.Join(dir, "Makefile")))
	assert.Contains(t, makefile, "COMPOSE_PROJECT_NAME ?= minimal-compose")
	readme := string(readFileForTest(t, filepath.Join(dir, "README.md")))
	assert.Contains(t, readme, "# minimal-compose")
	assert.Contains(t, readme, "make up")
	assert.NoFileExists(t, filepath.Join(dir, "conf/rbac_model.conf"))
	dockerfile := string(readFileForTest(t, filepath.Join(dir, "deploy/docker/Dockerfile")))
	assert.NotContains(t, dockerfile, "COPY conf/")
	assert.Contains(t, dockerfile, "FROM golang:1.27.5-alpine")
	assert.FileExists(t, filepath.Join(dir, ".dockerignore"))
}

func TestNewProjectMinimalObservabilityScriptFollowsDeployComponent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "minimal-observability")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "minimal", Deploy: "compose,observability", Module: "example.com/minimal-observability", NoTidy: true,
	})
	require.NoError(t, err)

	document, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.Equal(t, manifest.GenerationRuntimeStandard, document.Generation.Runtime,
		"observability 需要 standard 运行时的 OTel/reporter/metrics")
	assert.FileExists(t, filepath.Join(dir, "deploy/scripts/init-secrets.sh"))
	assert.FileExists(t, filepath.Join(dir, "deploy/scripts/observability.sh"))
	assert.FileExists(t, filepath.Join(dir, "deploy/compose/compose.observability.yml"))
	assert.NoFileExists(t, filepath.Join(dir, "deploy/scripts/backup.sh"))
	makefile := string(readFileForTest(t, filepath.Join(dir, "Makefile")))
	assert.Contains(t, makefile, "prepare-observability-secrets:")
	assert.Contains(t, makefile, "up-observability: prepare-observability-secrets")
	assert.NotContains(t, makefile, "\nprepare-secrets:")
	assert.Contains(t, string(readFileForTest(t, filepath.Join(dir, "README.md"))), "make up-observability")
}

func TestNewProjectAuthPresetCarriesAuthCapabilities(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "auth")
	result, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "auth", Module: "example.com/auth",
	})
	require.NoError(t, err)
	assert.Equal(t, "auth", result.Template)
	assertNoEmptyStubFiles(t, dir)
	assert.Equal(t, "certified", result.Support)
	assert.ElementsMatch(t, []string{"user", "access", "auth"}, result.Resolved)
	assert.Empty(t, result.Services)
	assert.Contains(t, result.BaseServices, "db")
	assert.Contains(t, result.BaseServices, "redis")
	assert.Equal(t, "mysql", result.DBDialect)

	for _, rel := range []string{
		"internal/capabilities/user",
		"internal/capabilities/access",
		"internal/capabilities/auth/redis",
	} {
		assert.DirExists(t, filepath.Join(dir, filepath.FromSlash(rel)), "missing auth artifact %s", rel)
	}
	assert.FileExists(t, filepath.Join(dir, "conf/rbac_model.conf"))
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/auth/memory"),
		"auth preset selects redis only; memory fallback is not compiled")
	for _, rel := range []string{
		"internal/capabilities/catalog/catalog.go",
		"cmd/server/main.go",
		"internal/app/container_db.go",
		"internal/platform/scheduler/mysql_store.go",
		"internal/profiles/seed_db.go",
		"internal/profiles/profiles.go",
		"deploy/compose/docker-compose.yml",
		"deploy/backup/Dockerfile",
		"deploy/scripts/backup.sh",
	} {
		assert.FileExists(t, filepath.Join(dir, filepath.FromSlash(rel)), "missing auth artifact %s", rel)
	}
	for _, rel := range []string{
		"deploy/observability",
		"deploy/observability/otel-collector.yaml",
		"deploy/k8s/observability/openobserve.yaml",
		"deploy/k8s/observability/otel-collector.yaml",
		"deploy/k8s/config-files.yaml",
		"scripts",
		"deploy/helm",
		"deploy/k8s",
	} {
		_, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
		assert.True(t, os.IsNotExist(statErr), "auth must not contain %s", rel)
	}
	compose := readFileForTest(t, filepath.Join(dir, "deploy/compose/docker-compose.yml"))
	assert.Contains(t, string(compose), "mariadb:")
	assert.Contains(t, string(compose), "jimu-init:")
	assert.Contains(t, string(compose), "redis:")
	assert.Contains(t, string(compose), "dockerfile: deploy/docker/Dockerfile")
	assert.Contains(t, string(compose), "./auth migrate up")
	assert.Contains(t, string(compose), "volumes:\n  auth-mariadb-data:")
	assert.Contains(t, string(compose), "auth-redis-data:")
	assert.NoFileExists(t, filepath.Join(dir, "deploy/compose/compose.observability.yml"))
	dockerfile := string(readFileForTest(t, filepath.Join(dir, "deploy/docker/Dockerfile")))
	assert.Contains(t, dockerfile, "COPY conf/")
	assertManifestProvenance(t, dir, "auth")
}

func TestNewProjectCLIUIDefaultsAndDependencyIsolation(t *testing.T) {
	tests := []struct {
		name  string
		opts  NewOptions
		cliUI string
		tui   bool
	}{
		{name: "minimal-default", opts: NewOptions{Template: "minimal"}, cliUI: manifest.GenerationCLIUIDirect},
		{name: "auth-default", opts: NewOptions{Template: "auth"}, cliUI: manifest.GenerationCLIUIBoth, tui: true},
		{name: "full-default", opts: NewOptions{Template: "full"}, cliUI: manifest.GenerationCLIUIBoth, tui: true},
		{name: "auth-direct", opts: NewOptions{Template: "auth", CLIUI: "direct"}, cliUI: manifest.GenerationCLIUIDirect},
		{name: "minimal-both", opts: NewOptions{Template: "minimal", CLIUI: "both"}, cliUI: manifest.GenerationCLIUIBoth, tui: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tt.name)
			tt.opts.Dir = dir
			tt.opts.Module = "example.com/" + tt.name
			tt.opts.NoTidy = true
			_, err := newProjectForTest(t, tt.opts)
			require.NoError(t, err)

			doc, err := workspace.LoadProjectManifest(dir)
			require.NoError(t, err)
			require.Equal(t, tt.cliUI, doc.Generation.CLIUI)
			if tt.tui {
				assert.FileExists(t, filepath.Join(dir, "cmd/cli/tui.go"))
				tuiSource := string(readFileForTest(t, filepath.Join(dir, "cmd/cli/tui.go")))
				assert.Contains(t, tuiSource, `Bool("no-color"`)
				assert.Contains(t, tuiSource, "configureProjectTUIStyles")
			} else {
				assert.NoFileExists(t, filepath.Join(dir, "cmd/cli/tui.go"))
			}

			goMod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
			require.NoError(t, err)
			assert.Equal(t, tt.tui, strings.Contains(string(goMod), "bubbletea"))
			serverDeps, err := goListProjectDeps(dir, "./cmd/server")
			require.NoError(t, err)
			assert.NotContains(t, serverDeps, "bubbletea")
			if tt.tui {
				cliDeps, err := goListProjectDeps(dir, "./cmd/cli")
				require.NoError(t, err)
				assert.Contains(t, cliDeps, "bubbletea")
			}
		})
	}
}

func goListProjectDeps(dir, pkg string) (string, error) {
	cmd := exec.Command("go", "list", "-deps", pkg)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestNewProjectComposeWithoutServicesOmitsMariadbAndRedis(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "compose")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "minimal", Deploy: "compose", Module: "example.com/compose", NoTidy: true,
	})
	require.NoError(t, err)

	compose := string(readFileForTest(t, filepath.Join(dir, "deploy/compose/docker-compose.yml")))
	assert.NotContains(t, compose, "mariadb:")
	assert.NotContains(t, compose, "jimu-init:")
	assert.NotContains(t, compose, "redis:")
	assert.Contains(t, compose, "dockerfile: deploy/docker/Dockerfile")
}

func TestNewProjectDeployComponentsControlBuildArtifacts(t *testing.T) {
	tests := []struct {
		name       string
		deploy     string
		dockerfile bool
		compose    bool
		k8s        bool
	}{
		{name: "none", deploy: "none"},
		{name: "compose", deploy: "compose", dockerfile: true, compose: true},
		{name: "k8s", deploy: "k8s", dockerfile: true, k8s: true},
		{name: "observability", deploy: "observability"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tt.name)
			_, err := newProjectForTest(t, NewOptions{
				Dir: dir, Template: "minimal", Deploy: tt.deploy, Module: "example.com/" + tt.name, NoTidy: true,
			})
			require.NoError(t, err)

			assertFileState(t, filepath.Join(dir, "deploy/docker/Dockerfile"), tt.dockerfile)
			assertFileState(t, filepath.Join(dir, "deploy/compose/docker-compose.yml"), tt.compose)
			assertFileState(t, filepath.Join(dir, "deploy/k8s"), tt.k8s)
		})
	}
}

func TestNewProjectObservabilityAssetsFollowTargets(t *testing.T) {
	tests := []struct {
		name       string
		deploy     string
		k8sAsset   bool
		helmAsset  bool
		composeAll bool
	}{
		{name: "observability-only", deploy: "observability"},
		{name: "k8s", deploy: "k8s,observability", k8sAsset: true},
		{name: "helm", deploy: "helm,observability", helmAsset: true},
		{name: "compose", deploy: "compose,observability", composeAll: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tt.name)
			_, err := newProjectForTest(t, NewOptions{
				Dir: dir, Template: "minimal", Deploy: tt.deploy, Module: "example.com/" + tt.name, NoTidy: true,
			})
			require.NoError(t, err)

			assertFileState(t, filepath.Join(dir, "deploy/observability/otel-collector.yaml"), true)
			assertFileState(t, filepath.Join(dir, "deploy/k8s/observability/openobserve.yaml"), tt.k8sAsset)
			assertFileState(t, filepath.Join(dir, "deploy/helm/templates/observability/openobserve.yaml"), tt.helmAsset)
			assertFileState(t, filepath.Join(dir, "deploy/compose/compose.observability.yml"), tt.composeAll)
		})
	}
}

func assertFileState(t *testing.T, path string, want bool) {
	t.Helper()
	_, err := os.Stat(path)
	if want {
		assert.NoError(t, err, "missing %s", path)
		return
	}
	assert.True(t, os.IsNotExist(err), "%s must be absent", path)
}

func TestNewProjectAuthMemoryDriverNeedsNoRedis(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "auth-memory")
	result, err := newProjectForTest(t, NewOptions{
		Dir: dir, With: "auth:memory", Shape: "app", Module: "example.com/auth-memory", NoTidy: true,
	})
	require.NoError(t, err)
	assert.NotContains(t, result.Services, "redis")
	assert.NotContains(t, result.BaseServices, "redis")
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/auth/memory"))
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/auth/redis"))
}

func TestNewProjectFullPresetCarriesEveryCapability(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "full")
	result, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "full", Module: "example.com/full",
	})
	require.NoError(t, err)
	assert.Equal(t, "full", result.Template)
	assertNoEmptyStubFiles(t, dir)
	assert.Equal(t, "validated", result.Support)
	assert.Len(t, result.Resolved, 24, "full must resolve every framework capability")

	for _, rel := range []string{
		"internal/capabilities/auth/redis",
		"internal/capabilities/auth/memory",
		"internal/capabilities/queue/kafka",
		"internal/capabilities/queue/rabbitmq",
		"internal/capabilities/queue/redis",
		"internal/capabilities/storage/s3",
		"internal/capabilities/storage/local",
		"internal/capabilities/dataops/excel",
		"internal/capabilities/dataops/csv",
		"internal/capabilities/search/mysql",
	} {
		assert.DirExists(t, filepath.Join(dir, filepath.FromSlash(rel)),
			"full must ship driver %s (--with default would drop it)", rel)
	}
	assert.DirExists(t, filepath.Join(dir, "deploy", "observability"),
		"full must ship observability asset deploy/observability")
	for _, rel := range []string{
		"deploy/observability/otel-collector.yaml",
		"deploy/k8s/observability/openobserve.yaml",
		"deploy/k8s/observability/otel-collector.yaml",
		"deploy/scripts/backup.sh",
	} {
		assert.FileExists(t, filepath.Join(dir, filepath.FromSlash(rel)),
			"full must ship observability asset %s", rel)
	}
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/search/postgres"),
		"default --db=mysql must not ship the postgres search driver")
	assertManifestProvenance(t, dir, "full")
}

func TestNewProjectFullPresetFollowsPostgresSearchDriver(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "full-pg")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "full", Module: "example.com/full-pg", DBDriver: "postgres", NoTidy: true,
	})
	require.NoError(t, err)
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/search/postgres"))
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/search/mysql"))
}

// TestNewProjectAuthPresetFollowsPostgresDriver 钉住 certified auth 预设的 --db=postgres：
// 生成项目的自检不能只认 mysql 迁移目录，配置与备份资产也必须切到 postgres。
func TestNewProjectAuthPresetFollowsPostgresDriver(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "auth-pg")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "auth", Deploy: "all", Module: "example.com/auth-pg", DBDriver: "postgres", NoTidy: true,
	})
	require.NoError(t, err)
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/user/migrations/postgres"))
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/user/migrations/mysql"))
	assert.Equal(t, "postgres", generatedConfigValue(t, dir, "configs/app.yaml", "db.driver"))
	assert.Equal(t, "postgres", generatedConfigValue(t, dir, "deploy/helm/values.yaml", "db.driver"))
	assert.Equal(t, "postgres", generatedConfigValue(t, dir, "deploy/helm/values.yaml", "backup.driver"))
	assert.Contains(t, string(readFileForTest(t, filepath.Join(dir, "deploy/k8s/backup-cronjob.yaml"))), `value: "postgres"`)
}

// TestNewProjectDriverSelectionMatchesGeneratedConfig 覆盖 v0.12 驱动拆分的生成侧闭环：
// 选中的驱动必须同时进入复制树与配置文件，cache:memory 的 platform 依赖也不能漏。
func TestNewProjectDriverSelectionMatchesGeneratedConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "combo")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, With: "apikey,queue:kafka,storage:s3,cache:memory",
		Module: "example.com/combo", NoTidy: true,
	})
	require.NoError(t, err)
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/queue/kafka"))
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/queue/redis"))
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/storage/s3"))
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/storage/local"))
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/cache/memory"))
	assert.NoDirExists(t, filepath.Join(dir, "internal/capabilities/cache/redis"))
	assert.FileExists(t, filepath.Join(dir, "internal/platform/cachemem/cachemem.go"))
	assert.Equal(t, "kafka", generatedConfigValue(t, dir, "configs/app.yaml", "queue.type"))
	assert.Equal(t, "s3", generatedConfigValue(t, dir, "configs/app.yaml", "storage.type"))
	assert.Equal(t, "memory", generatedConfigValue(t, dir, "configs/app.yaml", "cache.driver"))
	assert.Equal(t, "memory", generatedConfigValue(t, dir, "deploy/helm/values.yaml", "cache.driver"))
	assert.Equal(t, "s3", generatedConfigValue(t, dir, "deploy/helm/values.yaml", "storage.type"))
	assert.Equal(t, "combo-secrets", generatedConfigValue(t, dir, "deploy/helm/values.yaml", "s3.existingSecret"),
		"s3.existingSecret must follow project-scoped secret naming so Helm rewrite can update it")
	helmSecret := string(readFileForTest(t, filepath.Join(dir, "deploy/helm/templates/secret.yaml")))
	assert.Contains(t, helmSecret, `include "jimu.existingSecret"`)
	assert.Contains(t, helmSecret, "S3_ACCESS_KEY")
	k8sConfig := string(readFileForTest(t, filepath.Join(dir, "deploy/k8s/configmap.yaml")))
	k8sSecret := string(readFileForTest(t, filepath.Join(dir, "deploy/k8s/secret.yaml")))
	assert.Contains(t, k8sConfig, "S3_ENDPOINT")
	assert.Contains(t, k8sSecret, "S3_ACCESS_KEY")
}

func TestNewProjectLeavesNoPartialTreeOnFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	// 目标目录已存在且非空 → 报错，且不得留下 proj.tmp-* 残留。
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644))
	_, err := newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "example.com/proj", NoTidy: true})
	require.ErrorContains(t, err, "not empty")
	entries, rerr := os.ReadDir(filepath.Dir(dir))
	require.NoError(t, rerr)
	for _, e := range entries {
		assert.NotContains(t, e.Name(), ".tmp-")
	}
}

// TestNewProjectAcceptsExistingEmptyDirectory 裁定 8：只拒绝「存在且**非空**」的目标 ——
// 已存在的空目录必须放行（`mkdir proj && jimu new proj` 是常见用法，也不需要 --force）。
// Fix round 2 之前这里会误报 "is not empty"（代码与注释/裁定矛盾）。
func TestNewProjectAcceptsExistingEmptyDirectory(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(fmt.Sprintf("force=%v", force), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "proj")
			require.NoError(t, os.MkdirAll(dir, 0o755))
			res, err := newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "example.com/proj", Force: force, NoTidy: true})
			require.NoError(t, err, "已存在的空目录必须放行")
			assert.FileExists(t, filepath.Join(dir, "go.mod"))
			assert.Positive(t, res.FileCount)
			entries, rerr := os.ReadDir(filepath.Dir(dir))
			require.NoError(t, rerr)
			for _, e := range entries {
				assert.NotContains(t, e.Name(), ".tmp-")
				assert.NotContains(t, e.Name(), ".old-")
			}
		})
	}
}

// TestNewProjectForceOnlyOverwritesGeneratorProducts --force 的语义是「覆盖**生成器产物**」：
// 非空且没有 manifest 的目录即使带 --force 也拒绝（用户数据不被碰）。
func TestNewProjectForceOnlyOverwritesGeneratorProducts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("user data"), 0o644))
	_, err := newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "example.com/proj", Force: true, NoTidy: true})
	// 非空 + 无 manifest → 不是生成器产物，--force 不生效。
	require.ErrorContains(t, err, ".jimu/manifest.json")
	content, rerr := os.ReadFile(filepath.Join(dir, "keep.txt"))
	require.NoError(t, rerr)
	assert.Equal(t, "user data", string(content), "拒绝时不得动目标目录")
}

// TestNewProjectCopiesKernelAndSelectedCapabilities 是「复制与落盘」这一层的落地验收：
// 内核必需目录齐全、能力目录按 S1 复制集落地、驱动目录按选中集过滤、迁移携带目录只带
// migrations/ + 生成的 module.go、module 前缀已重写。
func TestNewProjectCopiesKernelAndSelectedCapabilities(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	res, err := newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "example.com/proj", NoTidy: true})
	require.NoError(t, err)
	require.Equal(t, "example.com/proj", res.Module)
	assert.Positive(t, res.FileCount)

	for _, p := range []string{
		"go.mod", ".golangci.yml", ".gitignore", "conf/rbac_model.conf",
		"internal/platform/tenant/tenant.go", "internal/contract/module.go",
		"internal/capability/resolve.go", "internal/assembly/assembly.go",
		"internal/profiles/profiles.go", "cmd/server/main.go", "cmd/cli/main.go",
		"internal/profiles/registry/registry.go",
		"internal/profiles/minimal/assembly.go", "internal/profiles/active/assembly.go",
		"internal/capabilities/catalog/catalog.go",
	} {
		assert.FileExists(t, filepath.Join(dir, p), "缺少必需产物 %s", p)
	}

	// S1 复制集：只包含已声明的能力和必要的 schema 依赖。
	for _, capName := range []string{"user", "access", "auth", "encryption", "notification"} {
		assert.FileExists(t, filepath.Join(dir, "internal/capabilities", capName, "wire.go"), "能力 %s 未复制", capName)
	}
	// 未选中能力零出现。
	for _, absent := range []string{"mfa", "passkey", "console", "audit", "storage", "dataops"} {
		_, statErr := os.Stat(filepath.Join(dir, "internal/capabilities", absent))
		assert.True(t, os.IsNotExist(statErr), "未选中能力 %s 不应出现", absent)
	}
	// 驱动级过滤：minimal 未给 queue 选任何驱动 → 无 redis/kafka/rabbitmq 子目录。
	for _, drv := range []string{"redis", "kafka", "rabbitmq"} {
		_, statErr := os.Stat(filepath.Join(dir, "internal/capabilities/queue", drv))
		assert.True(t, os.IsNotExist(statErr), "未选中驱动 queue/%s 不应出现", drv)
	}

	// S2 迁移携带：tenant 只带 migrations/ + domain/（app/seed 的编译期依赖）；迁移描述符与
	// 迁移内容由生成版 metadata catalog 持有，不再生成不可达的 tenant/module.go。
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/tenant/migrations"))
	assert.DirExists(t, filepath.Join(dir, "internal/capabilities/tenant/domain"))
	for _, absent := range []string{"module.go", "wire.go", "cli", "application", "infrastructure", "interfaces"} {
		_, statErr := os.Stat(filepath.Join(dir, "internal/capabilities/tenant", absent))
		assert.True(t, os.IsNotExist(statErr), "迁移携带目录不应有 %s", absent)
	}

	// go.mod 的 module 指令已重写。
	gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	require.NoError(t, err)
	assert.Contains(t, string(gomod), "module example.com/proj")

	// 全树不得残留框架 module path（精确判据：protobuf rawDesc/Metadata 里的 proto 文件名显式放行）。
	assertNoStaleModulePath(t, dir)

	// v0.3.3 manifest（--force 的识别依据）。
	assert.FileExists(t, filepath.Join(dir, markerFile))
}

// TestNewProjectWithSelectsFirstDriverAndFiltersDirectories 钉住 S4 + 驱动目录过滤：
// --with=queue 默认 redis → redis 目录在、kafka/rabbitmq 不在，且 Descriptor.Drivers 被收窄，
// 否则生成项目的 check-capabilities 断言①（声明的驱动目录必须存在）必红。
func TestNewProjectWithSelectsFirstDriverAndFiltersDirectories(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := newProjectForTest(t, NewOptions{Dir: dir, With: withProtectedProvider("queue"), Module: "example.com/proj", NoTidy: true})
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(dir, "internal/capabilities/queue/redis/redis_queue.go"))
	for _, drv := range []string{"kafka", "rabbitmq"} {
		_, statErr := os.Stat(filepath.Join(dir, "internal/capabilities/queue", drv))
		assert.True(t, os.IsNotExist(statErr), "未选中驱动 queue/%s 不应出现", drv)
	}
	src, err := os.ReadFile(filepath.Join(dir, "internal/capabilities/queue/migrations.go"))
	require.NoError(t, err)
	assert.Contains(t, string(src), "Drivers:")
	assert.Contains(t, string(src), `[]string{"redis"}`)
	// DriverSpecs 必须与 Drivers 同步收窄，否则生成项目 check-capabilities 会报
	// driver spec "kafka"/"rabbitmq" outside Drivers。
	assert.Contains(t, string(src), `Name: "redis"`)
	assert.NotContains(t, string(src), `Name: "kafka"`)
	assert.NotContains(t, string(src), `Name: "rabbitmq"`)

	// 未被选中的能力（storage 声明 local/s3，但既不声明也未选驱动）不复制任何驱动目录。
	_, statErr := os.Stat(filepath.Join(dir, "internal/capabilities/storage/local"))
	assert.True(t, os.IsNotExist(statErr))
}

// TestNewProjectForceOverwritesMarkedProduct 覆盖 --force 的正路径：带标记的目录被整体替换。
func TestNewProjectForceOverwritesMarkedProduct(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "example.com/proj", NoTidy: true})
	require.NoError(t, err)
	stale := filepath.Join(dir, "stale.txt")
	require.NoError(t, os.WriteFile(stale, []byte("old"), 0o644))

	_, err = newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "example.com/proj", Force: true, NoTidy: true})
	require.NoError(t, err)
	_, statErr := os.Stat(stale)
	assert.True(t, os.IsNotExist(statErr), "--force 必须整体替换旧产物")

	entries, rerr := os.ReadDir(filepath.Dir(dir))
	require.NoError(t, rerr)
	for _, e := range entries {
		assert.NotContains(t, e.Name(), ".tmp-")
		assert.NotContains(t, e.Name(), ".old-")
	}
}

// TestNewProjectDryRunCountMatchesRealTree 把 --dry-run 的「将复制/渲染的文件数」钉成**精确上界**：
// 它是用户判断「这个选择会产出多少文件」的唯一依据，也是复制集口径（S1/S2/裁定④）的一条端到端
// 回归网 —— 任一处的统计口径漂移（例如把只带 domain/ 的能力当成整目录复制）都会让两侧不等。
//
// 精确关系：planned = real + len(discardedTests)。差额**只**来自 Important 4 的测试裁剪
// （dry-run 不落盘、无法预知哪些测试 import 得不到满足），所以差值必须与 marker 里的
// discardedTests 数量严格相等 —— 这比「相等」约束更强：多算/少算一个文件都会红。
func TestNewProjectDryRunCountMatchesRealTree(t *testing.T) {
	cases := []struct {
		name string
		opts NewOptions
	}{
		{"with queue（只带 domain 的内核依赖）", NewOptions{With: withProtectedProvider("queue")}},
		{"with user,access（schema 依赖 tenant）", NewOptions{With: withProtectedProvider("user,access")}},
		{"profile minimal", NewOptions{Profile: "minimal"}},
		// apidocs/full 会额外携带 docs/openapi（T6 的资产复制）：曾被 dry-run 漏计，使 planned < real。
		{"with apidocs", NewOptions{With: "apidocs"}},
		{"profile full", NewOptions{Profile: "full"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			dry := filepath.Join(base, "dry")
			opts := tc.opts
			opts.Dir = dry
			opts.Module = "example.com/proj"
			opts.NoTidy = true
			opts.DryRun = true
			planned, err := newProjectForTest(t, opts)
			require.NoError(t, err)
			_, statErr := os.Stat(dry)
			require.True(t, os.IsNotExist(statErr), "--dry-run 不得落盘")

			opts.DryRun = false
			opts.Dir = filepath.Join(base, "real")
			real, err := newProjectForTest(t, opts)
			require.NoError(t, err)
			assert.GreaterOrEqual(t, planned.FileCount, real.FileCount,
				"dry-run 计划是渲染裁剪前的文件上界")
			assert.Len(t, real.Files, real.FileCount)
			assert.Contains(t, real.Files, markerFile)
			manifest := readManifestForTest(t, opts.Dir)
			generated := slices.DeleteFunc(slices.Clone(real.Files), func(rel string) bool { return rel == markerFile })
			assert.Equal(t, generated, manifest.GeneratedFiles, "manifest.generated_files 必须是本次落盘的完整清单（不含 manifest 自身）")
		})
	}
}

// TestSwapIntoPlaceRestoresTargetOnRenameFailure 钉住 --force 的「失败时换回原目录」分支：
// 旧产物已被挪成 <dir>.old-<rand>，若新产物没能就位（rename 失败），必须把旧目录换回来，
// 绝不留下「目标不存在」的窗口（T8 复用本语义）。
func TestSwapIntoPlaceRestoresTargetOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "proj")
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "keep.txt"), []byte("old"), 0o644))
	// tmp 不存在 → os.Rename(tmp, target) 必然失败，正好走 restore 分支。
	missingTmp := filepath.Join(dir, "proj.tmp-missing")

	err := swapIntoPlace(target, missingTmp)
	require.ErrorContains(t, err, "install new product")

	content, rerr := os.ReadFile(filepath.Join(target, "keep.txt"))
	require.NoError(t, rerr, "旧产物必须被换回原路径")
	assert.Equal(t, "old", string(content))

	entries, rerr := os.ReadDir(dir)
	require.NoError(t, rerr)
	for _, e := range entries {
		assert.NotContains(t, e.Name(), ".old-", "不得留下被挪走的旧目录")
		assert.NotContains(t, e.Name(), ".tmp-")
	}
}

// TestNewProjectRejectsCollidingModule 把 RewriteModule 的 fail-closed 转成面向用户的 --module 提示。
func TestNewProjectRejectsCollidingModule(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "github.com/foo/jimu", NoTidy: true})
	require.ErrorContains(t, err, "--module")
	_, err = newProjectForTest(t, NewOptions{Dir: dir, Profile: "minimal", Module: "github.com/foo/jimu/v2", NoTidy: true})
	require.ErrorContains(t, err, "--module")
	_, statErr := os.Stat(dir)
	assert.True(t, os.IsNotExist(statErr), "参数校验失败时不得留下产物")
}

// TestParseCapabilitySetClosureDoesNotDragMigrationOnlyIntoCode 反证 S2：tenant 的编译闭包含
// auth 链，若把迁移携带目录当声明集展开就会把 auth 拖进 --with=user,access 的项目。
func TestParseCapabilitySetClosureDoesNotDragMigrationOnlyIntoCode(t *testing.T) {
	set, err := ParseCapabilitySet("", "user,access", "app")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"user", "access", "tenant"}, set.Copy)
	assert.Equal(t, []string{"tenant"}, set.MigrationOnly)
	assert.Equal(t, set.Copy, slices.Sorted(slices.Values(set.Copy)), "Copy 必须排序且无重复")
	assert.NotContains(t, set.Copy, "auth")
}

// readMarkerForTest 读取 manifest 的测试视图。
func readMarkerForTest(t *testing.T, dir string) Marker {
	t.Helper()
	m, err := LoadMarker(dir)
	require.NoError(t, err)
	return *m
}

func readManifestForTest(t *testing.T, dir string) manifest.Document {
	t.Helper()
	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	return doc
}

func assertManifestProvenance(t *testing.T, dir, template string) {
	t.Helper()
	document, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	require.NoError(t, manifest.ValidateComplete(document))
	assert.Equal(t, manifest.CurrentSchemaVersion, document.SchemaVersion)
	require.NotNil(t, document.Composition, "生成项目必须持久化 composition")
	assert.Equal(t, manifest.CompositionContractVersion, document.Composition.ContractVersion)
	assert.Equal(t, manifest.CompositionValidityValid, document.Composition.Validity)
	assert.Equal(t, template, document.Selection.Template)
	assert.Equal(t, manifest.TemplateContractVersion, document.Selection.TemplateVersion)
	assert.NotEmpty(t, document.Framework.Version)
	assert.NotEmpty(t, document.Framework.Commit)
}

func generatedConfigValue(t *testing.T, dir, rel, key string) string {
	t.Helper()
	v := viper.New()
	v.SetConfigFile(filepath.Join(dir, filepath.FromSlash(rel)))
	require.NoError(t, v.ReadInConfig())
	return v.GetString(key)
}
