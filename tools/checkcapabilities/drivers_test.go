package main

import (
	"path/filepath"
	"testing"

	"jimu/internal/profiles/registry"

	"github.com/stretchr/testify/require"
)

// TestCompareDriverSets 集合逐值比较（不比顺序）：imported 多出的是 "not declared"，
// declared 多出的是 "not imported"。
func TestCompareDriverSets(t *testing.T) {
	require.NoError(t, compareDriverSets(
		map[string]bool{"a": true, "b": true}, map[string]bool{"a": true, "b": true}))
	require.ErrorContains(t, compareDriverSets(
		map[string]bool{"a": true}, map[string]bool{"a": true, "b": true}), "not declared")
	require.ErrorContains(t, compareDriverSets(
		map[string]bool{"a": true, "b": true}, map[string]bool{"a": true}), "not imported")
}

// TestDriverImportViolation 断言⑤的判定口径：形态包 import 能力根包合法，import 已声明
// 驱动合法，import 其它 capabilities 子包（典型：漏声明的驱动）违规；非形态 import 方与
// 非 capabilities 依赖不在本断言作用域内（前者归断言④）。
func TestDriverImportViolation(t *testing.T) {
	declared := map[string]bool{"jimu/internal/capabilities/queue/redis": true}

	// 合法：能力根包（取 Descriptor/Wire）。
	require.False(t, driverImportViolation("jimu/internal/profiles/full", "jimu/internal/capabilities/queue", declared))
	// 合法：已声明的驱动包。
	require.False(t, driverImportViolation("jimu/internal/profiles/full", "jimu/internal/capabilities/queue/redis", declared))
	// 违规：capabilities 子包但没有任何能力声明它是驱动（漏声明的经典形态）。
	require.True(t, driverImportViolation("jimu/internal/profiles/full", "jimu/internal/capabilities/dataops/importer", declared))
	// 违规：驱动包存在于其它形态声明，但本 available 集不含它。
	require.True(t, driverImportViolation("jimu/internal/profiles/full", "jimu/internal/capabilities/queue/kafka", declared))
	// 不在作用域：import 方不是形态包（归断言④）或依赖不是 capabilities 子包。
	require.False(t, driverImportViolation("jimu/internal/capabilities/dataops", "jimu/internal/capabilities/queue/kafka", nil))
	require.False(t, driverImportViolation("jimu/internal/profiles/full", "github.com/gin-gonic/gin", nil))
}

// TestIsCapabilityRootPackage 根包判定 = 前缀之后不含 "/"。
func TestIsCapabilityRootPackage(t *testing.T) {
	require.True(t, isCapabilityRootPackage("jimu/internal/capabilities/queue"))
	require.True(t, isCapabilityRootPackage("jimu/internal/capabilities/catalog"))
	require.False(t, isCapabilityRootPackage("jimu/internal/capabilities/queue/redis"))
	require.False(t, isCapabilityRootPackage("jimu/internal/capabilities"))
	require.False(t, isCapabilityRootPackage("jimu/internal/profiles/full"))
}

// TestCheckProfileDriverImportsAcceptsDeclaredDrivers 真仓 GREEN：internal/profiles/* 生产
// 代码的 capabilities import 只有能力根包与已声明驱动包。
func TestCheckProfileDriverImportsAcceptsDeclaredDrivers(t *testing.T) {
	require.NoError(t, checkProfileDriverImports(repoRoot(t), availableDrivers(registry.All())))
}

// TestCheckProfileDriverImportsRejectsUndeclaredDriverImport 真仓 RED 路径：available 集
// 故意漏掉形态实际 import 的驱动（dataops/csv，full 会选中）时，必须在文案里
// 点出「哪个形态包 → import 了哪个包 → 未声明为驱动」。
func TestCheckProfileDriverImportsRejectsUndeclaredDriverImport(t *testing.T) {
	available := availableDrivers(registry.All())
	delete(available, "jimu/internal/capabilities/dataops/csv")

	err := checkProfileDriverImports(repoRoot(t), available)
	require.Error(t, err)
	require.Contains(t, err.Error(), "jimu/internal/profiles/")
	require.Contains(t, err.Error(), "jimu/internal/capabilities/dataops/csv")
	require.Contains(t, err.Error(), "no capability declares as a driver")
}

// TestActiveSelectionMustImportExactlyOneProfile 选点包恰好 import 一个形态包（且是
// registry 认识的形态）；选点包 import registry 会把所有保留形态拉回二进制，必须拦下。
func TestActiveSelectionMustImportExactlyOneProfile(t *testing.T) {
	require.NoError(t, checkActiveImports([]string{"jimu/internal/assembly", "jimu/internal/profiles/full"}))
	require.ErrorContains(t, checkActiveImports([]string{"jimu/internal/profiles/full", "jimu/internal/profiles/minimal"}), "exactly one")
	require.ErrorContains(t, checkActiveImports([]string{"jimu/internal/assembly"}), "exactly one")
	require.ErrorContains(t, checkActiveImports([]string{"jimu/internal/profiles/ghost"}), "unknown profile")
	require.ErrorContains(t, checkActiveImports([]string{"jimu/internal/profiles/registry"}), "registry")
	// 聚合包 jimu/internal/profiles 没有尾斜杠，不命中形态包的前缀判定：必须显式拦下。
	require.ErrorContains(t, checkActiveImports([]string{"jimu/internal/profiles"}), "aggregate package")
	require.ErrorContains(t, checkActiveImports([]string{"jimu/internal/profiles", "jimu/internal/profiles/full"}), "aggregate package")
}

// TestEntryPackageMustNotImportRegistryOrOtherProfiles 唯一入口只 import assembly 与选点包
// （+ 标准库）；形态包与 registry 都由选点包间接决定，入口不得直接引入。
func TestEntryPackageMustNotImportRegistryOrOtherProfiles(t *testing.T) {
	require.NoError(t, checkEntryImports([]string{"fmt", "os", "jimu/internal/assembly", "jimu/internal/profiles/active"}))
	require.ErrorContains(t, checkEntryImports([]string{"jimu/internal/profiles/minimal"}), "must not import")
	require.ErrorContains(t, checkEntryImports([]string{"jimu/internal/profiles/registry"}), "registry")
	// 空 import 列表是载入失败的特征（唯一入口不可能什么都不 import），必须报错而非恒真通过。
	require.ErrorContains(t, checkEntryImports(nil), "no imports")
	require.ErrorContains(t, checkEntryImports([]string{}), "no imports")
}

// TestProfileClosureLoadsTheUniqueEntry 形态闭包的根是唯一入口 ./cmd/server：
// 闭包里必须出现 cmd/server 包与该形态包（未生效的选点会让闭包缺少该形态）。
func TestProfileClosureLoadsTheUniqueEntry(t *testing.T) {
	for _, name := range registry.Names() {
		closure, err := profileClosure(repoRoot(t), name)
		require.NoError(t, err, "profile %s", name)
		require.Contains(t, closure, "jimu/cmd/server", "profile %s 的闭包根应是唯一入口", name)
		// 正向断言：该形态包必须被选中（未生效的 overlay 会让闭包里出现 full 或没有该形态）。
		require.Contains(t, closure, "jimu/internal/profiles/"+name, "profile %s 的闭包必须包含该形态包", name)
	}

	_, err := profileClosure(repoRoot(t), "ghost")
	require.ErrorContains(t, err, `unknown profile "ghost"`)
}

// repoRoot 返回仓库根（本文件位于 tools/checkcapabilities/）。
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	return root
}

// TestCapabilityCorePackagesStopsAtKernelBoundary 能力核心闭包不把内核装配层
// （assembly/app）带入的基础服务客户端 SDK 记到能力头上，但仍检查核心自身可达的包。
func TestCapabilityCorePackagesStopsAtKernelBoundary(t *testing.T) {
	core := modulePath + "/internal/capabilities/queue"
	closure := map[string][]string{
		core:                                 {modulePath + "/internal/assembly", "jimu/internal/platform/kafkaclient"},
		modulePath + "/internal/assembly":    {modulePath + "/internal/app"},
		modulePath + "/internal/app":         {"github.com/segmentio/kafka-go"},
		"jimu/internal/platform/kafkaclient": {"github.com/segmentio/kafka-go"},
		"github.com/segmentio/kafka-go":      {},
	}
	got := capabilityCorePackages(closure, core)
	require.Contains(t, got, "github.com/segmentio/kafka-go", "核心自身可达的重型依赖必须保留")
	require.Contains(t, got, modulePath+"/internal/assembly", "边界包本身应保留")
}
