//go:build release

package jimuassets

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReleaseBuildEmbedsArchive(t *testing.T) {
	root, ok := repositoryRoot()
	require.True(t, ok, "repository root must be discoverable from the tools module")

	files := listFiles(t, TemplateBundle)
	require.Contains(t, files, "internal/capabilities/user/module.go")
	require.Contains(t, files, "tools/checkcapabilities/main.go")
	require.Contains(t, files, "tools/go.mod")
	require.Contains(t, files, "tools/go.sum")
	assertFileSetsEqual(t, listGitTrackedBundleRoots(t, root), files)
}
