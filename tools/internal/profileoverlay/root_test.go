package profileoverlay

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeGoMod(t *testing.T, dir, module string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+module+"\n\ngo 1.27\n"), 0o644))
}

// TestFindRepoRootFromNonJimuModule 生成项目模块名由 --module 决定，不能被写死成 jimu；
// 从项目内任意子目录/工具子目录都应回到项目根。
func TestFindRepoRootFromNonJimuModule(t *testing.T) {
	root := t.TempDir()
	writeGoMod(t, root, "example.com/userapp")
	sub := filepath.Join(root, "tools", "checkcapabilities")
	require.NoError(t, os.MkdirAll(sub, 0o755))

	got, err := FindRepoRoot(sub)
	require.NoError(t, err)
	assert.Equal(t, root, got)

	got, err = FindRepoRoot(filepath.Join(root, "internal", "profiles", "active"))
	require.NoError(t, err)
	assert.Equal(t, root, got)
}

// TestFindRepoRootSkipsNestedToolsModule 框架仓的 tools 是独立子模块：从 tools 内部运行
// 工具（go -C tools run ...）必须回到父模块根，而不是停在 tools/go.mod。
func TestFindRepoRootSkipsNestedToolsModule(t *testing.T) {
	root := t.TempDir()
	writeGoMod(t, root, "example.com/framework")
	writeGoMod(t, filepath.Join(root, "tools"), "example.com/framework/tools")
	sub := filepath.Join(root, "tools", "profileoverlay")
	require.NoError(t, os.MkdirAll(sub, 0o755))

	got, err := FindRepoRoot(sub)
	require.NoError(t, err)
	assert.Equal(t, root, got)

	// 框架自身 jimu/tools 也是同一规则。
	jimuRoot := t.TempDir()
	writeGoMod(t, jimuRoot, "jimu")
	writeGoMod(t, filepath.Join(jimuRoot, "tools"), "jimu/tools")
	got, err = FindRepoRoot(filepath.Join(jimuRoot, "tools", "generator"))
	require.NoError(t, err)
	assert.Equal(t, jimuRoot, got)
}

func TestFindRepoRootMissingGoModFailsClosed(t *testing.T) {
	_, err := FindRepoRoot(t.TempDir())
	require.ErrorContains(t, err, "找不到模块根")
}
