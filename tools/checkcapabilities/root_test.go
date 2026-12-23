package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeModule(t *testing.T, dir, module string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+module+"\n\ngo 1.27\n"), 0o644))
}

// findRepoRoot 必须支持生成项目（模块名非 jimu），并从 tools 子目录回到项目根。
func TestFindRepoRootGeneratedProjectNonJimu(t *testing.T) {
	root := t.TempDir()
	writeModule(t, root, "example.com/generated")
	sub := filepath.Join(root, "tools", "checkcapabilities")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	got, err := findRepoRoot(sub)
	require.NoError(t, err)
	assert.Equal(t, root, got)
}

// 独立 tools 子模块必须跳过，回到父模块根。
func TestFindRepoRootSkipsNestedToolsModule(t *testing.T) {
	root := t.TempDir()
	writeModule(t, root, "example.com/framework")
	writeModule(t, filepath.Join(root, "tools"), "example.com/framework/tools")
	got, err := findRepoRoot(filepath.Join(root, "tools", "checkcapabilities"))
	require.NoError(t, err)
	assert.Equal(t, root, got)
}
