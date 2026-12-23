package jimuassets

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTemplateBundleMatchesTrackedFiles(t *testing.T) {
	root, ok := repositoryRoot()
	require.True(t, ok, "repository root must be discoverable from the tools module")

	embedded := map[string]bool{}
	err := fs.WalkDir(TemplateBundle, ".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			embedded[path] = true
		}
		return nil
	})
	require.NoError(t, err)

	assertFileSetsEqual(t, listGitTrackedBundleRoots(t, root), mapKeys(embedded))
}

func TestBundleArchiveRoundTrip(t *testing.T) {
	root, ok := repositoryRoot()
	require.True(t, ok, "repository root must be discoverable from the tools module")

	dir := t.TempDir()
	archive := filepath.Join(dir, "bundle.tar.gz")
	require.NoError(t, Pack(root, archive))

	files := listArchive(t, archive)
	require.Contains(t, files, "internal/capabilities/user/module.go")
	require.Contains(t, files, "tools/checkcapabilities/main.go")
	require.Contains(t, files, "tools/go.mod")
	require.Contains(t, files, "tools/go.sum")
	require.NotContains(t, files, ArchiveRelPath)
	require.Equal(t, listGitTrackedBundleRoots(t, root), files)

	data, err := os.ReadFile(archive)
	require.NoError(t, err)
	bundle, err := ReadArchive(data)
	require.NoError(t, err)

	archived, err := fs.ReadFile(bundle, "internal/capabilities/user/module.go")
	require.NoError(t, err)
	onDisk, err := os.ReadFile(filepath.Join(root, "internal", "capabilities", "user", "module.go"))
	require.NoError(t, err)
	assert.Equal(t, onDisk, archived)
}

func TestBundleArchiveIsDeterministic(t *testing.T) {
	root, ok := repositoryRoot()
	require.True(t, ok)

	first := filepath.Join(t.TempDir(), "first.tar.gz")
	second := filepath.Join(t.TempDir(), "second.tar.gz")
	require.NoError(t, Pack(root, first))
	require.NoError(t, Pack(root, second))

	firstBytes, err := os.ReadFile(first)
	require.NoError(t, err)
	secondBytes, err := os.ReadFile(second)
	require.NoError(t, err)
	assert.Equal(t, firstBytes, secondBytes, "packing twice must produce identical archives")

	inMemory, err := BuildArchive(root)
	require.NoError(t, err)
	assert.Equal(t, firstBytes, inMemory)
}

func TestArchiveRejectsUnsafeEntries(t *testing.T) {
	tests := []struct {
		name    string
		entries []testTarEntry
	}{
		{
			name:    "absolute path",
			entries: []testTarEntry{{name: "/etc/passwd", content: "root"}},
		},
		{
			name:    "parent traversal",
			entries: []testTarEntry{{name: "../escape", content: "bad"}},
		},
		{
			name:    "nested traversal",
			entries: []testTarEntry{{name: "internal/../../escape", content: "bad"}},
		},
		{
			name:    "backslash",
			entries: []testTarEntry{{name: `internal\app.go`, content: "bad"}},
		},
		{
			name:    "symlink",
			entries: []testTarEntry{{name: "link", content: "/etc/passwd", typeflag: tar.TypeSymlink}},
		},
		{
			name:    "duplicate entry",
			entries: []testTarEntry{{name: "internal/app.go", content: "one"}, {name: "internal/app.go", content: "two"}},
		},
		{
			name:    "file directory conflict",
			entries: []testTarEntry{{name: "internal/app", content: "one"}, {name: "internal/app/child.go", content: "two"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadArchive(buildTestArchive(t, tc.entries))
			require.Error(t, err)
		})
	}
}

func TestBundleArchiveAcceptsSafeEntries(t *testing.T) {
	bundle, err := ReadArchive(buildTestArchive(t, []testTarEntry{
		{name: "go.mod", content: "module jimu\n"},
		{name: "internal/app.go", content: "package internal\n"},
	}))
	require.NoError(t, err)

	content, err := fs.ReadFile(bundle, "internal/app.go")
	require.NoError(t, err)
	assert.Equal(t, "package internal\n", string(content))

	entries, err := fs.ReadDir(bundle, "internal")
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "app.go", entries[0].Name())
}

type testTarEntry struct {
	name     string
	content  string
	typeflag byte
}

func buildTestArchive(t *testing.T, entries []testTarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		header := &tar.Header{
			Name:     entry.name,
			Typeflag: typeflag,
			Mode:     0o644,
			Size:     int64(len(entry.content)),
			ModTime:  archiveEntryTime,
		}
		if typeflag == tar.TypeSymlink {
			header.Linkname = entry.content
			header.Size = 0
		}
		require.NoError(t, tw.WriteHeader(header))
		if typeflag == tar.TypeReg {
			_, err := tw.Write([]byte(entry.content))
			require.NoError(t, err)
		}
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

func listArchive(t *testing.T, archive string) []string {
	t.Helper()
	data, err := os.ReadFile(archive)
	require.NoError(t, err)
	bundle, err := ReadArchive(data)
	require.NoError(t, err)
	return listFiles(t, bundle)
}

func listFiles(t *testing.T, bundle fs.FS) []string {
	t.Helper()
	var files []string
	err := fs.WalkDir(bundle, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			files = append(files, path.Clean(name))
		}
		return nil
	})
	require.NoError(t, err)
	sort.Strings(files)
	return files
}

func listGitTrackedBundleRoots(t *testing.T, root string) []string {
	t.Helper()
	args := append([]string{"-C", root, "ls-files", "--cached", "--others", "--exclude-standard", "--"}, BundleRoots...)
	output, err := exec.Command("git", args...).Output()
	require.NoError(t, err)

	seen := map[string]bool{}
	for _, rel := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if rel == "" || BundlePathExcluded(rel) {
			continue
		}
		// 已移动但尚未暂存的文件仍出现在 git index 中；以工作树为准。
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			continue
		}
		seen[rel] = true
	}
	return mapKeys(seen)
}

func mapKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func assertFileSetsEqual(t *testing.T, want, got []string) {
	t.Helper()
	wantSet := map[string]bool{}
	for _, item := range want {
		wantSet[item] = true
	}
	gotSet := map[string]bool{}
	for _, item := range got {
		gotSet[item] = true
	}
	var missing, extra []string
	for item := range wantSet {
		if !gotSet[item] {
			missing = append(missing, item)
		}
	}
	for item := range gotSet {
		if !wantSet[item] {
			extra = append(extra, item)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	assert.Empty(t, missing, "bundle files missing")
	assert.Empty(t, extra, "unexpected bundle files")
}
