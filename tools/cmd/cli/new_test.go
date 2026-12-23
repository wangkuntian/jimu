package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewCmdPresetWithIsAdditive 钉住 --preset 与 --with 可叠加。
func TestNewCmdPresetWithIsAdditive(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--preset=auth", "--with=mfa", "--dry-run"})
	require.NoError(t, c.Execute())
	assert.Contains(t, planLine(t, out.String(), "capabilities"), "mfa")
	assert.Contains(t, out.String(), "support      experimental")
}

// TestNewCmdWiresEveryFlag 钉住 CLI 到 generator.NewOptions 的字段映射：少接一个 flag
// 就是「参数静默失效」，--dry-run 路径能在不落盘的前提下暴露它。
func TestNewCmdWiresEveryFlag(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", dir, "--profile=minimal", "--module=example.com/proj", "--dry-run"})
	require.NoError(t, c.Execute())

	_, statErr := os.Stat(dir)
	assert.True(t, os.IsNotExist(statErr), "--dry-run 绝不落盘")
	assert.Contains(t, out.String(), "example.com/proj")
	assert.Contains(t, out.String(), "minimal")
}

// TestNewCmdDryRunDistinguishesAssemblyFromCopySet ④：`--dry-run` 的两个能力集口径不同且必须各自
// 标注 —— 装配集（写进 marker/assembly 的声明集）与复制集（额外含编译闭包/迁移携带/内核编译期
// domain 依赖的目录）。曾经只打一行 `capabilities` 且打的是复制集，读者会把它当装配集。
// `--with=user,access,auth` 的装配集不含 schema 依赖 tenant，复制集会额外携带它。
func TestNewCmdDryRunDistinguishesAssemblyFromCopySet(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--with=user,access,auth", "--module=example.com/proj", "--dry-run"})
	require.NoError(t, c.Execute())

	plan := out.String()
	assembly := planLine(t, plan, "capabilities")
	copySet := planLine(t, plan, "copy set")
	assert.Contains(t, assembly, "(装配集)")
	assert.Contains(t, copySet, "(复制集")
	// tenant 只作迁移携带，不进装配集。
	assert.NotContains(t, assembly, "outbox")
	assert.NotContains(t, assembly, "queue")
	assert.NotContains(t, copySet, "outbox")
	assert.NotContains(t, copySet, "queue")
	assert.Contains(t, copySet, "tenant")
	assert.NotEqual(t, assembly, copySet, "两个能力集不相等，必须分两行打")
}

// planLine 取 `--dry-run` 输出里以 "  <label> " 开头的那一行（label 后必须有空格，避免
// `capabilities` 误匹配到别的前缀）。
func planLine(t *testing.T, plan, label string) string {
	t.Helper()
	for _, line := range strings.Split(plan, "\n") {
		if strings.HasPrefix(line, "  "+label+" ") {
			return line
		}
	}
	t.Fatalf("dry-run 输出里没有 %q 行：\n%s", label, plan)
	return ""
}

func TestNewCmdDefaultsToMinimalPreset(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--dry-run"})
	require.NoError(t, c.Execute())
	assert.Contains(t, out.String(), "profile      minimal")
	assert.Contains(t, out.String(), "support      certified")
}

func TestNewCmdAcceptsTestsAndToolsFlags(t *testing.T) {
	c := newCommandForTest(&bytes.Buffer{})
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--profile=minimal", "--tests=none", "--tools=none", "--dry-run"})
	require.NoError(t, c.Execute())
}

func TestNewCmdAcceptsCLIUIModes(t *testing.T) {
	for _, mode := range []string{"both", "direct"} {
		t.Run(mode, func(t *testing.T) {
			c := newCommandForTest(&bytes.Buffer{})
			c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--cli=" + mode, "--dry-run"})
			require.NoError(t, c.Execute())
		})
	}
}

func TestNewCmdRejectsUnknownCLIUIMode(t *testing.T) {
	c := newCommandForTest(&bytes.Buffer{})
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--cli=web", "--dry-run"})
	require.ErrorContains(t, c.Execute(), "--cli")
}

func TestNewCmdRejectsUnknownTestsMode(t *testing.T) {
	c := newCommandForTest(&bytes.Buffer{})
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--profile=minimal", "--tests=sometimes", "--dry-run"})
	require.ErrorContains(t, c.Execute(), "--tests")
}

func TestNewCmdAcceptsMinimalProfile(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--profile=minimal", "--dry-run"})
	require.NoError(t, c.Execute())
	assert.Contains(t, out.String(), "profile      minimal")
}

func TestNewCmdAcceptsAuthPreset(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--profile=auth", "--dry-run"})
	require.NoError(t, c.Execute())
	assert.Contains(t, out.String(), "profile      auth")
	assert.Contains(t, out.String(), "support      certified")
}

func TestNewCmdRejectsUnknownProfile(t *testing.T) {
	c := newCommandForTest(&bytes.Buffer{})
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--profile=ghost", "--dry-run"})
	require.ErrorContains(t, c.Execute(), "unknown profile")
}

func TestNewCmdAcceptsFullProfile(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--profile=full", "--dry-run"})
	require.NoError(t, c.Execute())
	assert.Contains(t, out.String(), "profile      full")
	assert.Contains(t, out.String(), "support      validated")
}

func TestNewCmdMarksWithAsExperimental(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--with=apidocs", "--dry-run"})
	require.NoError(t, c.Execute())
	assert.Contains(t, out.String(), "support      experimental")
}

// TestNewCmdDryRunShowsComposition 钉住 P0-2 的 dry-run 输出字段：
// requested/resolved/auto-added/drivers/services/migrations/status 都必须可见。
// 等价于官方 auth 预设的 --with 组合按最终集合匹配为 certified。
func TestNewCmdDryRunShowsComposition(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--with=access,auth", "--dry-run"})
	require.NoError(t, c.Execute())

	plan := out.String()
	assert.Contains(t, planLine(t, plan, "requested"), "access")
	assert.Contains(t, planLine(t, plan, "resolved"), "user")
	assert.Contains(t, planLine(t, plan, "resolved"), "access")
	assert.Contains(t, planLine(t, plan, "auto-added"), "user")
	assert.Contains(t, planLine(t, plan, "services"), "none")
	assert.Contains(t, planLine(t, plan, "base services"), "db")
	assert.Contains(t, planLine(t, plan, "base services"), "redis")
	assert.Contains(t, planLine(t, plan, "db"), "mysql")
	assert.Contains(t, planLine(t, plan, "migrations"), "tenant")
	assert.Contains(t, planLine(t, plan, "status"), "valid/certified")
}

// TestNewCmdServicesFlagAndDBArgAlias pins the explicit-services dry-run view
// and the deprecated --db alias mapping/conflict.
func TestNewCmdServicesFlagAndDBArgAlias(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--services=s3,redis,db:postgres,redis", "--dry-run"})
	require.NoError(t, c.Execute())
	plan := out.String()
	assert.Contains(t, planLine(t, plan, "services"), "db:postgres, redis, s3")
	assert.Contains(t, planLine(t, plan, "base services"), "db, redis, s3")
	assert.Contains(t, planLine(t, plan, "db"), "postgres")

	var aliasOut bytes.Buffer
	alias := newCommandForTest(&aliasOut)
	alias.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--db=postgresql", "--dry-run"})
	require.NoError(t, alias.Execute())
	assert.Contains(t, planLine(t, aliasOut.String(), "services"), "db:postgres")
	assert.Contains(t, planLine(t, aliasOut.String(), "db"), "postgres")

	conflict := newCommandForTest(&bytes.Buffer{})
	conflict.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--services=db:mysql", "--db=postgres", "--dry-run"})
	require.ErrorContains(t, conflict.Execute(), "db")

	unknown := newCommandForTest(&bytes.Buffer{})
	unknown.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--services=mysql", "--dry-run"})
	require.ErrorContains(t, unknown.Execute(), "unknown service")
}

// TestNewCmdInvalidCompositionDoesNotWriteTarget 是 fail-closed 护栏：非法组合
// 必须在 workspace.Create 之前失败，目标目录连空壳都不能出现。
func TestNewCmdInvalidCompositionDoesNotWriteTarget(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	c := newCommandForTest(&bytes.Buffer{})
	c.SetArgs([]string{"new", dir, "--with=ghost"})
	err := c.Execute()
	require.ErrorContains(t, err, "unknown capability")
	_, statErr := os.Stat(dir)
	assert.True(t, os.IsNotExist(statErr), "非法组合不得写目标目录")
}

func TestNewCmdAllowsProfileAliasWith(t *testing.T) {
	for _, args := range [][]string{
		{"--profile=minimal", "--with=apidocs"},
		{"--profile=auth", "--with=user"},
	} {
		c := newCommandForTest(&bytes.Buffer{})
		c.SetArgs(append([]string{"new", filepath.Join(t.TempDir(), "proj"), "--dry-run"}, args...))
		require.NoError(t, c.Execute())
	}
}

func TestNewCmdRejectsRemovedTemplateFlag(t *testing.T) {
	c := newCommandForTest(&bytes.Buffer{})
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--template=minimal", "--dry-run"})
	require.ErrorContains(t, c.Execute(), "unknown flag: --template")
}

func TestNewCmdAcceptsShapeWithPreset(t *testing.T) {
	var out bytes.Buffer
	c := newCommandForTest(&out)
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--preset=minimal", "--shape=app", "--dry-run"})
	require.NoError(t, c.Execute())
	assert.Contains(t, out.String(), "shape        app")
}

func TestNewCmdPresetAndProfileMustAgree(t *testing.T) {
	c := newCommandForTest(&bytes.Buffer{})
	c.SetArgs([]string{"new", filepath.Join(t.TempDir(), "proj"), "--preset=auth", "--profile=full", "--dry-run"})
	require.ErrorContains(t, c.Execute(), "must not disagree")
}

// newCommandForTest 复制一份只含 new 子命令的根命令，避免测试间共享 cobra flag 状态。
func newCommandForTest(out *bytes.Buffer) *cobra.Command {
	root := &cobra.Command{Use: "jimu", SilenceUsage: true, SilenceErrors: true}
	root.SetOut(out)
	root.SetErr(out)
	// 用构造函数拿一份全新的命令：共享 newCmd 会让 pflag 报 "flag redefined"
	// 且一个用例设过的 --with 会泄漏到下一个用例。
	cmd := newScaffoldCmd()
	cmd.SetOut(out)
	cmd.SetErr(out)
	root.AddCommand(cmd)
	return root
}
