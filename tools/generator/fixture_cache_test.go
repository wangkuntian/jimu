package generator

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type cachedFixtureFile struct {
	rel  string
	mode fs.FileMode
	data []byte
}

type cachedFixtureSnapshot struct {
	files []cachedFixtureFile
}

type cachedProject struct {
	snapshot *cachedFixtureSnapshot
	result   Result
}

var (
	fixtureCacheMu sync.Mutex
	fixtureCache   = map[string]*cachedProject{}
)

// generateFixtureForTest 生成一个测试项目目录；相同选项在进程内复用快照，但每个测试
// 拿到独立拷贝，互不污染。
func generateFixtureForTest(t *testing.T, opts NewOptions) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "proj")
	opts.Dir = dir
	if opts.Module == "" {
		opts.Module = "example.com/proj"
	}
	opts.NoTidy = true
	_, err := newProjectForTest(t, opts)
	require.NoError(t, err)
	return dir
}

func TestGenerateForTestRestoresFreshFixture(t *testing.T) {
	first := generateForTest(t, NewOptions{Template: "minimal"})
	require.NoError(t, os.WriteFile(filepath.Join(first, "untracked.txt"), []byte("mutation"), 0o644))

	second := generateForTest(t, NewOptions{Template: "minimal"})
	require.NoFileExists(t, filepath.Join(second, "untracked.txt"))
	require.FileExists(t, filepath.Join(second, ".jimu", "manifest.json"))
}

// newCachedProjectForTest 与 NewProject 同语义，但缓存可复用的生成结果。
// 生成要跑 go mod tidy 和多平台 go list 闭包；upgrade/add/check 测试大量重复生成
// 相同选项，快照缓存可显著缩短测试时间。带副作用或非普通选项跳过缓存。
func newCachedProjectForTest(t *testing.T, opts NewOptions) (*Result, error) {
	t.Helper()
	if !fixtureCacheable(opts) {
		return NewProject(opts)
	}
	keyOpts := opts
	keyOpts.Dir = ""
	key := fmt.Sprintf("%#v", keyOpts)

	fixtureCacheMu.Lock()
	cached := fixtureCache[key]
	fixtureCacheMu.Unlock()
	if cached != nil {
		if err := restoreTree(cached.snapshot, opts.Dir); err != nil {
			return nil, err
		}
		result := cached.result
		result.Dir = opts.Dir
		result.Requested = append([]string(nil), result.Requested...)
		result.Resolved = append([]string(nil), result.Resolved...)
		result.AutoAdded = append([]string(nil), result.AutoAdded...)
		result.Services = append([]string(nil), result.Services...)
		result.BaseServices = append([]string(nil), result.BaseServices...)
		result.Migrations = append([]string(nil), result.Migrations...)
		result.Capabilities = append([]string(nil), result.Capabilities...)
		result.CopySet = append([]string(nil), result.CopySet...)
		result.Drivers = append([]string(nil), result.Drivers...)
		result.Assets = append([]string(nil), result.Assets...)
		result.Files = append([]string(nil), result.Files...)
		result.Changed = append([]string(nil), result.Changed...)
		return &result, nil
	}

	result, err := NewProject(opts)
	if err != nil {
		return result, err
	}
	snapshot, err := snapshotTree(opts.Dir)
	if err != nil {
		return nil, err
	}
	cached = &cachedProject{snapshot: snapshot, result: *result}
	fixtureCacheMu.Lock()
	if existing := fixtureCache[key]; existing == nil {
		fixtureCache[key] = cached
	}
	fixtureCacheMu.Unlock()
	return result, nil
}

func fixtureCacheable(opts NewOptions) bool {
	if opts.Module == "" || opts.Dir == "" {
		return false
	}
	if opts.Force || opts.DryRun || opts.Framework != nil || opts.Generation != nil || opts.SourceRoot != "" {
		return false
	}
	if _, err := os.Lstat(opts.Dir); err == nil {
		return false
	}
	return true
}

func snapshotTree(root string) (*cachedFixtureSnapshot, error) {
	snapshot := &cachedFixtureSnapshot{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("fixture contains unsupported non-regular file %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		snapshot.files = append(snapshot.files, cachedFixtureFile{
			rel:  rel,
			mode: info.Mode().Perm(),
			data: data,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return snapshot, nil
}

func restoreTree(snapshot *cachedFixtureSnapshot, root string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	for _, file := range snapshot.files {
		target := filepath.Join(root, file.rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, file.data, file.mode); err != nil {
			return err
		}
		if err := os.Chmod(target, file.mode); err != nil {
			return err
		}
	}
	return nil
}
