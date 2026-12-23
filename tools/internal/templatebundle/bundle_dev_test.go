//go:build !release

package jimuassets

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDevBuildResolvesCheckout(t *testing.T) {
	root, ok := repositoryRoot()
	require.True(t, ok, "repository root must be discoverable from the tools module")

	// Development builds must resolve the checkout independently of cwd and
	// without requiring a generated archive file to exist.
	t.Chdir(t.TempDir())

	archived, err := fs.ReadFile(TemplateBundle, "go.mod")
	require.NoError(t, err)
	expected, err := os.ReadFile(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	assert.Equal(t, expected, archived)

	_, err = fs.Stat(TemplateBundle, "internal/capabilities/user/module.go")
	require.NoError(t, err)

	bundleToolsMod, err := fs.ReadFile(TemplateBundle, "tools/go.mod")
	require.NoError(t, err)
	diskToolsMod, err := os.ReadFile(filepath.Join(root, "tools", "go.mod"))
	require.NoError(t, err)
	assert.Equal(t, diskToolsMod, bundleToolsMod)

	// Nested module tooling under tools/internal is included.
	_, err = fs.Stat(TemplateBundle, "tools/internal/templatebundle/bundle.go")
	require.NoError(t, err)
}
