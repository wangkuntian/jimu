package generator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jimu/tools/generator/workspace"

	"github.com/stretchr/testify/require"
)

// TestGeneratedProjectHasBusinessSeedAndExtension 钉住每个生成项目都带用户自有
// internal/business seed 与 profile 的 Extension 钩子，且 seed 不计入受管文件摘要。
func TestGeneratedProjectHasBusinessSeedAndExtension(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts NewOptions
	}{
		{name: "minimal", opts: NewOptions{Template: "minimal"}},
		{name: "auth", opts: NewOptions{Template: "auth"}},
		{name: "full", opts: NewOptions{Template: "full"}},
		{name: "services-only", opts: NewOptions{Services: "db:mysql,redis"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.Module = "example.com/app"
			opts.NoTidy = true
			dir := generateForTest(t, opts)

			seedPath := filepath.Join(dir, filepath.FromSlash("internal/business/business.go"))
			seed, err := os.ReadFile(seedPath)
			require.NoError(t, err)
			require.Contains(t, string(seed), `type Module struct`)
			require.Contains(t, string(seed), `Mount: contract.MountSelfManaged`)
			require.Contains(t, string(seed), `"example.com/app/internal/assembly"`)
			require.Contains(t, string(seed), `"example.com/app/internal/contract"`)
			require.Contains(t, string(seed), `fmt.Errorf("business: %w", err)`)

			shape := "app"
			if tc.opts.Template != "" {
				shape = tc.opts.Template
			}
			profile := readProjectFile(t, dir, filepath.ToSlash(filepath.Join("internal/profiles", shape, "assembly.go")))
			require.Contains(t, profile, `"example.com/app/internal/business"`)
			require.Contains(t, profile, `Extension: business.Register`)

			doc, err := workspace.LoadProjectManifest(dir)
			require.NoError(t, err)
			require.Contains(t, doc.UserOwned, "internal/business/")
			require.NotContains(t, doc.GeneratedFiles, "internal/business/business.go")
			require.NotContains(t, doc.GeneratedFileSHA256, "internal/business/business.go")
		})
	}
}

// TestCapabilityAddPreservesUserBusinessAndBaseline 钉住 capability add 走 workspace.Update 时
// 不覆盖用户改过的 business seed，也不把 internal/business/ 重新写进受管清单与摘要。
func TestCapabilityAddPreservesUserBusinessAndBaseline(t *testing.T) {
	dir := generateForTest(t, NewOptions{Profile: "minimal"})
	seedRel := "internal/business/business.go"
	original := readProjectFile(t, dir, seedRel)
	edited := original + "\n// user edit preserved\n"
	writeProjectFile(t, dir, seedRel, edited)
	writeProjectFile(t, dir, "internal/business/jwt.go", "package business\n")

	_, err := AddCapability(AddOptions{Dir: dir, Name: "dataops", From: FrameworkRoot()})
	require.NoError(t, err)

	require.Equal(t, edited, readProjectFile(t, dir, seedRel))
	require.Equal(t, "package business\n", readProjectFile(t, dir, "internal/business/jwt.go"))
	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	require.NotContains(t, doc.GeneratedFiles, seedRel)
	require.NotContains(t, doc.GeneratedFileSHA256, seedRel)
}

// TestGeneratedProjectBusinessSeedBuilds 对 minimal 与 services-only 生成项目做聚焦编译，
// 证明 seed 与 profile Extension 钩子在两类形态下都可编译。
func TestGeneratedProjectBusinessSeedBuilds(t *testing.T) {
	requireHeavyMatrix(t)
	for _, tc := range []struct {
		name   string
		module string
		opts   NewOptions
	}{
		{name: "minimal", module: "example.com/minimal", opts: NewOptions{Template: "minimal"}},
		{name: "services-only", module: "example.com/servicesonly", opts: NewOptions{Services: "db:mysql,redis"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tc.name)
			opts := tc.opts
			opts.Dir = dir
			opts.Module = tc.module
			opts.NoTidy = true
			_, err := newProjectForTest(t, opts)
			require.NoError(t, err)
			runGoInProject(t, dir, newTestGoCache(t), "build", "./cmd/server")
		})
	}
}

// TestBusinessExtensionSmoke 在真实生成项目里改写用户自有 internal/business：
// 挂载自定义 JWT 中间件与 /api/v1/business/ping，断言构建通过、Extension 注册的
// 同一模块实例挂载的请求在无框架 auth/apikey 凭据下返回 200（MountSelfManaged 不被
// 受保护中间件包裹），且 handler 能经 ctx.DB()/ctx.Redis() 取到内核句柄并连通。
func TestBusinessExtensionSmoke(t *testing.T) {
	requireHeavyMatrix(t)
	const module = "example.com/businesssmoke"
	dir := generateForTest(t, NewOptions{Template: "auth", Services: "db:mysql,redis", Module: module})

	writeProjectFile(t, dir, "internal/business/business.go", strings.ReplaceAll(businessSmokeSource, "example.com/businesssmoke", module))
	writeProjectFile(t, dir, "internal/business/business_smoke_test.go", strings.ReplaceAll(businessSmokeTestSource, "example.com/businesssmoke", module))

	cache := newTestGoCache(t)
	runGoInProject(t, dir, cache, "build", "./...")
	runGoInProject(t, dir, cache, "test", "./internal/business", "-run", "TestBusinessExtensionRouteSmoke", "-count=1")
}

const businessSmokeSource = `// Package business 是用户自有业务扩展入口。
package business

import (
	"context"
	"fmt"
	"net/http"

	"example.com/businesssmoke/internal/assembly"
	"example.com/businesssmoke/internal/contract"
	redistore "example.com/businesssmoke/internal/platform/redisclient"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type Module struct{ ctx *assembly.Context }

func NewModule(ctx *assembly.Context) *Module { return &Module{ctx: ctx} }

// Registered 是 Register 挂到装配上下文中的实例，便于测试/诊断复用同一对象。
var Registered *Module

func (m *Module) Name() string { return "business" }

func (m *Module) Descriptor() contract.Descriptor {
	return contract.Descriptor{Name: "business", Mount: contract.MountSelfManaged}
}

// RegisterHTTP 挂载业务路由：ping 不需要任何框架认证；secure 只要求本项目自定义 JWT。
func (m *Module) RegisterHTTP(r contract.Router) {
	rg := r.Group("/api/v1")
	rg.GET("/business/ping", func(c *gin.Context) {
		dbOK, redisOK := false, false
		if gdb, ok := m.ctx.DB().(*gorm.DB); ok && gdb != nil {
			var one int
			if err := gdb.Raw("SELECT 1").Scan(&one).Error; err == nil && one == 1 {
				dbOK = true
			}
		}
		if rdb, ok := m.ctx.Redis().(redistore.Client); ok && rdb != nil {
			if err := rdb.Ping(context.Background()).Err(); err == nil {
				redisOK = true
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"status": "ok",
			"db":     dbOK,
			"redis":  redisOK,
		})
	})
	rg.GET("/business/secure", customJWT(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
}

func customJWT() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("X-Business-JWT") != "user-token" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Next()
	}
}

func (m *Module) RegisterJobs(j contract.JobRegistry) {}

func (m *Module) RegisterEvents(e contract.EventBus) {}

func Register(ctx *assembly.Context) error {
	m := NewModule(ctx)
	if err := ctx.Register(m); err != nil {
		return fmt.Errorf("business: %w", err)
	}
	Registered = m
	return nil
}
`

const businessSmokeTestSource = `package business_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/businesssmoke/internal/app"
	"example.com/businesssmoke/internal/assembly"
	"example.com/businesssmoke/internal/business"
	"example.com/businesssmoke/internal/config"
	"example.com/businesssmoke/internal/contract"
	"example.com/businesssmoke/internal/platform/db"
	platformhttp "example.com/businesssmoke/internal/platform/http"
	authprofile "example.com/businesssmoke/internal/profiles/auth"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

func chdirProjectRoot(t *testing.T) {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			t.Chdir(dir)
			return
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above test working directory")
		}
		dir = parent
	}
}

func TestBusinessExtensionRouteSmoke(t *testing.T) {
	chdirProjectRoot(t)

	gdb, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "smoke.db")), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.InitSnowflake(1); err != nil {
		t.Fatalf("init snowflake: %v", err)
	}

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("start miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg, sections, err := config.LoadWithSections()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.HTTP.Mode = config.HTTPModeTest
	cfg.Log.Level = config.LogLevelError
	cfg.Log.Output = filepath.Join(t.TempDir(), "app.log")

	asm := authprofile.Assembly()
	caps, err := assembly.Resolve(asm, nil)
	if err != nil {
		t.Fatalf("resolve assembly: %v", err)
	}
	capCfgs, err := app.LoadCapabilityConfigs(sections, caps, cfg.Environment)
	if err != nil {
		t.Fatalf("load capability configs: %v", err)
	}
	// 先以空能力集构造真实内核容器（不连接外部 MySQL/Redis），再注入 sqlite/miniredis
	// 与 profile 解析出的能力集。
	container, err := app.NewContainer(cfg, sections, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("new container: %v", err)
	}
	enabled := make(map[string]bool, len(caps))
	for _, d := range caps {
		enabled[d.Name] = true
	}
	container.Sections = sections
	container.CapabilityConfigs = capCfgs
	container.Enabled = enabled
	container.Capabilities = caps
	container.DB = gdb
	container.WithRedisForTest(rdb)

	ctx, modules, err := assembly.WireFor(container, sections, capCfgs, asm, caps)
	if err != nil {
		t.Fatalf("wire assembly: %v", err)
	}
	if asm.Extension == nil {
		t.Fatal("profile Assembly.Extension is nil")
	}
	if err := asm.Extension(ctx); err != nil {
		t.Fatalf("extension: %v", err)
	}
	if business.Registered == nil {
		t.Fatal("business.Register did not record the registered module")
	}
	if err := ctx.Register(business.NewModule(ctx)); err == nil || !strings.Contains(err.Error(), "registered twice") {
		t.Fatalf("second business registration should fail as duplicate, got %v", err)
	}

	// app.Bootstrap 不导出 gin 引擎；按同一挂载规则在进程内构建路由：
	// MountProtected 包受保护中间件，MountSelfManaged 直接用裸路由（不要求 auth/apikey）。
	router := platformhttp.SetupRouter(container.Logger, cfg.HTTP, cfg.Server, cfg.Security, cfg.OTEL, nil, container.Reporter)
	var protected []gin.HandlerFunc
	for _, module := range modules {
		if p, ok := module.(contract.ProtectedHTTPMiddlewareProvider); ok {
			chain, err := p.ProtectedHTTPMiddleware()
			if err != nil {
				t.Fatalf("protected middleware for %s: %v", module.Name(), err)
			}
			protected = append(protected, chain...)
		}
	}
	for _, module := range modules {
		desc := contract.Describe(module)
		if desc.Normalized() == contract.MountProtected {
			module.RegisterHTTP(router.Group("", protected...))
			continue
		}
		module.RegisterHTTP(router)
	}
	if desc := business.Registered.Descriptor(); desc.Normalized() != contract.MountSelfManaged {
		t.Fatalf("business module mount = %q, want MountSelfManaged", desc.Normalized())
	}
	// 使用 Extension 注册的同一实例挂载，证明被服务的路由来自钩子注册模块。
	business.Registered.RegisterHTTP(router)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/business/ping", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/business/ping status = %d, want 200 (no framework auth/apikey required), body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Status string ` + "`json:\"status\"`" + `
		DB     bool   ` + "`json:\"db\"`" + `
		Redis  bool   ` + "`json:\"redis\"`" + `
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode ping: %v", err)
	}
	if payload.Status != "ok" || !payload.DB || !payload.Redis {
		t.Fatalf("ping payload = %+v, want status=ok with live db/redis checks", payload)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/business/secure", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("secure without custom JWT status = %d, want 401", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/business/secure", nil)
	req.Header.Set("X-Business-JWT", "user-token")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("secure with custom JWT status = %d, want 200", rec.Code)
	}
}
`
