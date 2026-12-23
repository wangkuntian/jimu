package generator

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jimu/tools/generator/manifest"
	"jimu/tools/generator/workspace"

	"github.com/stretchr/testify/require"
)

// TestServiceOnlyProjectUsesRealDBAndRedis 钉住 0 能力 + 显式基础服务的生成路径：
// db:mysql/redis 必须编入真实内核件与配置/Compose，而不是 0 能力空实现。
func TestServiceOnlyProjectUsesRealDBAndRedis(t *testing.T) {
	dir := generateForTest(t, NewOptions{Services: "db:mysql,redis", Deploy: "compose"})

	for _, rel := range []string{
		"internal/app/container_db.go",
		"internal/app/container_redis.go",
		"internal/app/bootstrap_redis.go",
	} {
		require.FileExists(t, filepath.Join(dir, filepath.FromSlash(rel)), "missing %s", rel)
	}
	for _, rel := range []string{
		"internal/app/container_nodb.go",
		"internal/app/container_redis_empty.go",
		"internal/app/bootstrap_redis_empty.go",
		"internal/profiles/seed_nodb.go",
		"internal/platform/db/postgres.go",
	} {
		require.NoFileExists(t, filepath.Join(dir, filepath.FromSlash(rel)), "unexpected %s", rel)
	}
	assertNoEmptyStubFiles(t, dir)

	config := readProjectFile(t, dir, "configs/app.yaml")
	for _, section := range []string{"db:", "id:", "redis:", "ratelimit:"} {
		require.Contains(t, config, "\n"+section)
	}
	compose := readProjectFile(t, dir, "deploy/compose/docker-compose.yml")
	require.Contains(t, compose, "mariadb")
	require.Contains(t, compose, "redis")
	require.FileExists(t, filepath.Join(dir, filepath.FromSlash("deploy/backup/Dockerfile")))
	require.NotContains(t, readProjectFile(t, dir, "go.mod"), "aws-sdk")

	assembly := readProjectFile(t, dir, "internal/profiles/app/assembly.go")
	require.Contains(t, assembly, `contract.BaseService("db")`)
	require.Contains(t, assembly, `contract.BaseService("redis")`)

	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	require.Equal(t, manifest.CurrentSchemaVersion, doc.SchemaVersion)
	require.Equal(t, []string{"db:mysql", "redis"}, doc.Selection.Services)
	require.Equal(t, []string{"db", "redis"}, doc.Composition.BaseServices)
}

func TestServiceOnlyDBOnlyComposeOmitsRedisDependency(t *testing.T) {
	dir := generateForTest(t, NewOptions{Services: "db:mysql", Deploy: "compose"})
	compose := readProjectFile(t, dir, "deploy/compose/docker-compose.yml")
	require.Contains(t, compose, "jimu-init:")
	require.Contains(t, compose, "mariadb:")
	require.NotContains(t, compose, "redis")
	require.NotContains(t, compose, "REDIS_ADDR")
}

func assertNoEmptyStubFiles(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.Name()
		switch {
		case strings.HasSuffix(name, "_empty.go"),
			name == "tracing_empty.go",
			name == "container_nodb.go",
			name == "container_mysql_store_nodb.go",
			name == "container_otel_nodb.go",
			name == "seed_nodb.go",
			name == "ratelimit_lean.go",
			strings.HasSuffix(path, "/internal/profiles/seed.go"),
			strings.HasSuffix(path, "/internal/platform/http/middleware/ratelimit_hook.go"):
			t.Errorf("generated project must not contain stub file %s", path)
		}
		return nil
	})
	require.NoError(t, err)
}

func TestServiceOnlyProjectsSelectRealKernelFiles(t *testing.T) {
	cases := []struct {
		service        string
		realFiles      []string
		configSection  string
		composeService string
	}{
		{
			service:        "redis",
			realFiles:      []string{"internal/app/container_redis.go", "internal/app/bootstrap_redis.go", "internal/platform/redisclient"},
			configSection:  "redis:",
			composeService: "redis",
		},
		{
			service:        "kafka",
			realFiles:      []string{"internal/app/container_kafka.go", "internal/app/bootstrap_kafka.go", "internal/platform/kafkaclient"},
			configSection:  "kafka:",
			composeService: "kafka:",
		},
		{
			service:        "rabbitmq",
			realFiles:      []string{"internal/app/container_rabbitmq.go", "internal/app/bootstrap_rabbitmq.go", "internal/platform/rabbitmqclient"},
			configSection:  "rabbitmq:",
			composeService: "rabbitmq:",
		},
		{
			service:        "s3",
			realFiles:      []string{"internal/app/container_s3.go", "internal/app/bootstrap_s3.go", "internal/platform/s3client"},
			configSection:  "s3:",
			composeService: "s3:",
		},
	}
	for _, tc := range cases {
		t.Run(tc.service, func(t *testing.T) {
			dir := generateForTest(t, NewOptions{Services: tc.service, Deploy: "compose"})
			for _, rel := range tc.realFiles {
				_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
				require.NoError(t, err, "missing %s", rel)
			}
			assertNoEmptyStubFiles(t, dir)
			require.Contains(t, readProjectFile(t, dir, "configs/app.yaml"), "\n"+tc.configSection)
			require.Contains(t, readProjectFile(t, dir, "deploy/compose/docker-compose.yml"), tc.composeService)
			// 非 DB 基础服务不引入数据库/备份资产。
			require.NoFileExists(t, filepath.Join(dir, filepath.FromSlash("internal/app/container_db.go")))
			require.NoFileExists(t, filepath.Join(dir, filepath.FromSlash("deploy/backup/Dockerfile")))
		})
	}

	t.Run("db:postgres", func(t *testing.T) {
		dir := generateForTest(t, NewOptions{Services: "db:postgres", Deploy: "compose"})
		require.FileExists(t, filepath.Join(dir, filepath.FromSlash("internal/app/container_db.go")))
		require.FileExists(t, filepath.Join(dir, filepath.FromSlash("internal/platform/db/postgres.go")))
		require.FileExists(t, filepath.Join(dir, filepath.FromSlash("deploy/backup/Dockerfile")))
		config := readProjectFile(t, dir, "configs/app.yaml")
		require.Contains(t, config, "\n  driver: \"postgres\"")
		require.Contains(t, readProjectFile(t, dir, "deploy/compose/docker-compose.yml"), "mariadb")
		// postgres 方言不编入 Redis 真实实现。
		require.NoFileExists(t, filepath.Join(dir, filepath.FromSlash("internal/app/container_redis.go")))
	})
}

// TestServiceOnlyProjectsCompile 真实生成并编译代表性组合（含 0 能力服务与能力+服务）。
// 与其它构建矩阵一样受 requireHeavyMatrix 门控，避免默认测试拖慢 CI。
func TestServiceOnlyProjectsCompile(t *testing.T) {
	requireHeavyMatrix(t)
	cases := []struct {
		name string
		opts NewOptions
	}{
		{name: "db-mysql-redis", opts: NewOptions{Services: "db:mysql,redis", Deploy: "compose"}},
		{name: "db-postgres", opts: NewOptions{Services: "db:postgres", Deploy: "k8s,helm"}},
		{name: "redis", opts: NewOptions{Services: "redis"}},
		{name: "kafka", opts: NewOptions{Services: "kafka", Deploy: "k8s,helm"}},
		{name: "rabbitmq", opts: NewOptions{Services: "rabbitmq", Deploy: "k8s,helm"}},
		{name: "s3", opts: NewOptions{Services: "s3", Deploy: "compose"}},
		{name: "capability-and-service", opts: NewOptions{With: "cache:memory,storage:local", Services: "db:mysql,kafka"}},
	}
	cache := newTestGoCache(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "proj")
			opts := tc.opts
			opts.Dir = dir
			opts.Module = "example.com/proj"
			opts.NoTidy = true
			_, err := newProjectForTest(t, opts)
			require.NoError(t, err)
			assertProjectBuilds(t, dir, cache)
		})
	}
}
