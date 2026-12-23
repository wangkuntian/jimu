package assembly_test

import (
	"io"
	"os"
	"testing"

	"jimu/internal/assembly"
	"jimu/internal/profiles/full"
	"jimu/internal/shared/testutil"

	"github.com/stretchr/testify/require"
)

// TestProbeAssemblyEmitsNoDegradationWarnings 试运行不应把驱动降级告警打到真实输出：
// probe 容器使用静默 logger，cache:redis 缺客户端时仍按既有逻辑降级为 memory，
// 但不得污染 CLI 的 probe/dry-run 输出。
func TestProbeAssemblyEmitsNoDegradationWarnings(t *testing.T) {
	root := testutil.RepoRoot(t)
	t.Chdir(t.TempDir())

	old := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w
	defer func() { os.Stdout = old }()

	_, probeErr := assembly.ProbeAssemblyAt(root, full.Assembly(), nil)

	require.NoError(t, w.Close())
	out, readErr := io.ReadAll(r)
	require.NoError(t, readErr)
	require.NoError(t, r.Close())
	require.NoError(t, probeErr)

	require.NotContains(t, string(out), "falling back to memory")
	require.NotContains(t, string(out), "no redis client")
}
