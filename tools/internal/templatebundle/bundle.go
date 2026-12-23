// Package jimuassets owns the versioned template bundle embedded in the release CLI.
package jimuassets

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// ArchiveRelPath is the generated archive embedded by release-tag builds.
	// It lives inside the tools module so go:embed never crosses module boundaries.
	ArchiveRelPath = "tools/internal/templatebundle/assets/template-bundle.tar.gz"

	manifestName = "template-bundle.json"
)

// BundleRoots are the tracked paths that make up the template bundle.
var BundleRoots = []string{
	"go.mod",
	"go.sum",
	"tools/go.mod",
	"tools/go.sum",
	".golangci.yml",
	".gitignore",
	"internal",
	"cmd/server",
	"conf",
	"configs",
	"deploy",
	"proto",
	"docs/openapi",
	"tools/generator/render/templates",
	"tools/cmd/cli/main.go",
	"tools/internal",
	"tools/profileoverlay",
	"tools/profileassets",
	"tools/checkcapabilities",
	"tools/composereport",
	"tools/logcheck",
}

// Build metadata is injected by the release workflow through -ldflags.
var (
	BundleVersion   = "dev"
	BundleCommit    = "dev"
	BundleDirty     = "true"
	ContractVersion = "v0.1"
)

// archiveEntryTime is the fixed timestamp for every archive entry so repeated
// packs of the same inputs are byte-for-byte identical.
var archiveEntryTime = time.Unix(0, 0).UTC()

// devBundle reads the checkout directly for development and test builds.
func devBundle() fs.FS {
	root, ok := repositoryRoot()
	if !ok {
		return emptyFS{}
	}
	return bundleFS{base: os.DirFS(root)}
}

// RepoRoot resolves the jimu root module checkout from the source location of
// the current binary or the working directory.
func RepoRoot() (string, bool) {
	return repositoryRoot()
}

func repositoryRoot() (string, bool) {
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) {
		if root, ok := findFrameworkRoot(filepath.Dir(file)); ok {
			return root, true
		}
	}
	if dir, err := os.Getwd(); err == nil {
		return findFrameworkRoot(dir)
	}
	return "", false
}

func findFrameworkRoot(dir string) (string, bool) {
	for {
		if module := modulePath(filepath.Join(dir, "go.mod")); module == "jimu" {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func modulePath(gomod string) string {
	file, err := os.Open(gomod)
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

// BuildArchive deterministically packs BundleRoots from root into a tar.gz.
func BuildArchive(root string) ([]byte, error) {
	return buildArchive(root, "")
}

func buildArchive(root, skipAbs string) ([]byte, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve template bundle root: %w", err)
	}
	files, err := collectBundleFiles(absRoot, skipAbs)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, fmt.Errorf("create template bundle compressor: %w", err)
	}
	gz.ModTime = time.Time{}
	gz.OS = 255

	tw := tar.NewWriter(gz)
	for _, rel := range files {
		content, err := os.ReadFile(filepath.Join(absRoot, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("read template bundle file %s: %w", rel, err)
		}
		header := &tar.Header{
			Typeflag: tar.TypeReg,
			Name:     rel,
			Mode:     0o644,
			Size:     int64(len(content)),
			ModTime:  archiveEntryTime,
			Format:   tar.FormatUSTAR,
		}
		if err := tw.WriteHeader(header); err != nil {
			return nil, fmt.Errorf("write template bundle header %s: %w", rel, err)
		}
		if _, err := tw.Write(content); err != nil {
			return nil, fmt.Errorf("write template bundle file %s: %w", rel, err)
		}
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("finish template bundle archive: %w", err)
	}
	if err := gz.Close(); err != nil {
		return nil, fmt.Errorf("finish template bundle compression: %w", err)
	}
	return buf.Bytes(), nil
}

// Pack writes the deterministic template bundle archive to out.
func Pack(root, out string) error {
	absOut, err := filepath.Abs(out)
	if err != nil {
		return fmt.Errorf("resolve template bundle archive path: %w", err)
	}
	data, err := buildArchive(root, absOut)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return fmt.Errorf("create template bundle archive directory: %w", err)
	}
	if err := os.WriteFile(absOut, data, 0o644); err != nil {
		return fmt.Errorf("write template bundle archive: %w", err)
	}
	return nil
}

func collectBundleFiles(root, skipAbs string) ([]string, error) {
	seen := map[string]bool{}
	for _, bundleRoot := range BundleRoots {
		relRoot := path.Clean(bundleRoot)
		if relRoot == "." || relRoot == "" || strings.HasPrefix(relRoot, "../") {
			return nil, fmt.Errorf("invalid template bundle root %q", bundleRoot)
		}
		fullRoot := filepath.Join(root, filepath.FromSlash(relRoot))
		info, err := os.Lstat(fullRoot)
		if err != nil {
			return nil, fmt.Errorf("inspect template bundle root %s: %w", relRoot, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("template bundle contains symlink %q", relRoot)
		}
		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("template bundle contains non-regular file %q", relRoot)
			}
			if BundlePathExcluded(relRoot) || fullRoot == skipAbs {
				continue
			}
			seen[relRoot] = true
			continue
		}
		err = filepath.WalkDir(fullRoot, func(current string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(root, current)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("template bundle contains symlink %q", rel)
			}
			if entry.IsDir() {
				if BundlePathExcluded(rel) {
					return fs.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() {
				return fmt.Errorf("template bundle contains non-regular file %q", rel)
			}
			if BundlePathExcluded(rel) || current == skipAbs {
				return nil
			}
			seen[rel] = true
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk template bundle root %s: %w", relRoot, err)
		}
	}
	files := make([]string, 0, len(seen))
	for rel := range seen {
		files = append(files, rel)
	}
	sort.Strings(files)
	return files, nil
}

var excludedBundleComponents = map[string]bool{
	".git":             true,
	".idea":            true,
	".vscode":          true,
	".claude":          true,
	".agents":          true,
	".superpowers":     true,
	".codebase-memory": true,
	".benchmarks":      true,
	".overlay":         true,
	".cache":           true,
	"bin":              true,
	"logs":             true,
	"secrets":          true,
	"backups":          true,
	"node_modules":     true,
}

func BundlePathExcluded(rel string) bool {
	if rel == "" || rel == "." {
		return false
	}
	if rel == ArchiveRelPath {
		return true
	}
	if isBundleTransient(rel) {
		return true
	}
	base := path.Base(rel)
	if base == manifestName ||
		strings.HasSuffix(base, ".out") ||
		strings.HasSuffix(base, ".test") ||
		strings.HasPrefix(base, "coverage.") {
		return true
	}
	for _, part := range strings.Split(rel, "/") {
		if excludedBundleComponents[part] {
			return true
		}
	}
	return false
}

func isBundleTransient(rel string) bool {
	base := path.Base(rel)
	return base == ".DS_Store" ||
		strings.Contains(rel, "/.idea/") || strings.Contains(rel, "/.vscode/") ||
		strings.HasSuffix(base, ".tmp-") || strings.Contains(base, ".tmp-")
}

// ReadArchive loads a tar.gz template bundle into a read-only fs.FS.
// It rejects absolute paths, traversal, symlinks, duplicates, and non-canonical names.
func ReadArchive(data []byte) (fs.FS, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("open template bundle archive: %w", err)
	}
	defer func() { _ = gz.Close() }()

	bundle := &archiveFS{
		files: map[string][]byte{},
		dirs:  map[string]struct{}{".": {}},
	}
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read template bundle archive: %w", err)
		}
		name, err := safeArchivePath(header.Name)
		if err != nil {
			return nil, err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := bundle.addDir(name); err != nil {
				return nil, err
			}
		case tar.TypeReg:
			content, err := io.ReadAll(tr)
			if err != nil {
				return nil, fmt.Errorf("read template bundle archive file %s: %w", name, err)
			}
			if err := bundle.addFile(name, content); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("template bundle archive entry %q has unsupported type", header.Name)
		}
	}
	return bundle, nil
}

func safeArchivePath(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("template bundle archive contains empty path")
	}
	if strings.ContainsRune(name, 0) || strings.Contains(name, "\\") {
		return "", fmt.Errorf("unsafe template bundle archive path %q", name)
	}
	if strings.HasPrefix(name, "/") || path.IsAbs(name) {
		return "", fmt.Errorf("absolute template bundle archive path %q", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", fmt.Errorf("template bundle archive path traversal %q", name)
		}
	}
	clean := path.Clean(name)
	if clean == "." || clean == "" || path.IsAbs(clean) || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("unsafe template bundle archive path %q", name)
	}
	if clean != name && clean != strings.TrimSuffix(name, "/") {
		return "", fmt.Errorf("non-canonical template bundle archive path %q", name)
	}
	return clean, nil
}

type archiveFS struct {
	files map[string][]byte
	dirs  map[string]struct{}
}

func (a *archiveFS) addDir(name string) error {
	if _, ok := a.files[name]; ok {
		return fmt.Errorf("template bundle archive path %q is both file and directory", name)
	}
	for current := name; current != "." && current != "/"; current = path.Dir(current) {
		if _, ok := a.files[current]; ok {
			return fmt.Errorf("template bundle archive path %q is both file and directory", current)
		}
		a.dirs[current] = struct{}{}
	}
	return nil
}

func (a *archiveFS) addFile(name string, content []byte) error {
	if _, ok := a.dirs[name]; ok {
		return fmt.Errorf("template bundle archive path %q is both file and directory", name)
	}
	if _, ok := a.files[name]; ok {
		return fmt.Errorf("duplicate template bundle archive entry %q", name)
	}
	for parent := path.Dir(name); parent != "." && parent != "/"; parent = path.Dir(parent) {
		if _, ok := a.files[parent]; ok {
			return fmt.Errorf("template bundle archive path %q is both file and directory", parent)
		}
		a.dirs[parent] = struct{}{}
	}
	a.files[name] = content
	return nil
}

func (a *archiveFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		return &archiveDir{fsys: a, name: "."}, nil
	}
	if data, ok := a.files[name]; ok {
		return &archiveFile{name: name, data: data}, nil
	}
	if _, ok := a.dirs[name]; ok {
		return &archiveDir{fsys: a, name: name}, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

func (a *archiveFS) ReadFile(name string) ([]byte, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrInvalid}
	}
	data, ok := a.files[name]
	if !ok {
		if _, isDir := a.dirs[name]; isDir {
			return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrInvalid}
		}
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	return append([]byte(nil), data...), nil
}

func (a *archiveFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	if name != "." {
		if _, isFile := a.files[name]; isFile {
			return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
		}
		if _, ok := a.dirs[name]; !ok {
			return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
		}
	}
	return a.entries(name), nil
}

func (a *archiveFS) entries(name string) []fs.DirEntry {
	prefix := ""
	if name != "." {
		prefix = name + "/"
	}
	seen := map[string]bool{}
	var entries []fs.DirEntry
	add := func(child string, isDir bool, size int64) {
		if child == "" || seen[child] {
			return
		}
		seen[child] = true
		entries = append(entries, archiveDirEntry{name: child, isDir: isDir, size: size})
	}
	for rel, data := range a.files {
		if !strings.HasPrefix(rel, prefix) {
			continue
		}
		rest := strings.TrimPrefix(rel, prefix)
		if rest == "" {
			continue
		}
		if idx := strings.IndexByte(rest, '/'); idx >= 0 {
			add(rest[:idx], true, 0)
		} else {
			add(rest, false, int64(len(data)))
		}
	}
	for dir := range a.dirs {
		if dir == "." || dir == name || !strings.HasPrefix(dir, prefix) {
			continue
		}
		rest := strings.TrimPrefix(dir, prefix)
		if rest == "" || strings.Contains(rest, "/") {
			continue
		}
		add(rest, true, 0)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries
}

type archiveFile struct {
	name   string
	data   []byte
	offset int
}

func (f *archiveFile) Stat() (fs.FileInfo, error) {
	return archiveFileInfo{name: path.Base(f.name), size: int64(len(f.data))}, nil
}

func (f *archiveFile) Read(p []byte) (int, error) {
	if f.offset >= len(f.data) {
		return 0, io.EOF
	}
	n := copy(p, f.data[f.offset:])
	f.offset += n
	return n, nil
}

func (f *archiveFile) Close() error { return nil }

type archiveDir struct {
	fsys   *archiveFS
	name   string
	offset int
}

func (d *archiveDir) Stat() (fs.FileInfo, error) {
	return archiveFileInfo{name: path.Base(d.name), isDir: true}, nil
}

func (d *archiveDir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: errors.New("is a directory")}
}

func (d *archiveDir) Close() error { return nil }

func (d *archiveDir) ReadDir(n int) ([]fs.DirEntry, error) {
	entries := d.fsys.entries(d.name)
	if n <= 0 {
		d.offset = len(entries)
		return entries, nil
	}
	if d.offset >= len(entries) {
		return nil, io.EOF
	}
	end := d.offset + n
	if end > len(entries) {
		end = len(entries)
	}
	result := entries[d.offset:end]
	d.offset = end
	return result, nil
}

type archiveDirEntry struct {
	name  string
	isDir bool
	size  int64
}

func (e archiveDirEntry) Name() string { return e.name }
func (e archiveDirEntry) IsDir() bool  { return e.isDir }
func (e archiveDirEntry) Type() fs.FileMode {
	if e.isDir {
		return fs.ModeDir
	}
	return 0
}
func (e archiveDirEntry) Info() (fs.FileInfo, error) {
	return archiveFileInfo(e), nil
}

type archiveFileInfo struct {
	name  string
	isDir bool
	size  int64
}

func (i archiveFileInfo) Name() string { return i.name }
func (i archiveFileInfo) Size() int64  { return i.size }
func (i archiveFileInfo) Mode() fs.FileMode {
	if i.isDir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}
func (i archiveFileInfo) ModTime() time.Time { return archiveEntryTime }
func (i archiveFileInfo) IsDir() bool        { return i.isDir }
func (i archiveFileInfo) Sys() any           { return nil }

// bundleFS restricts the checkout filesystem to BundleRoots (minus volatile
// build artifacts) so development builds see the same files as the archive.
type bundleFS struct {
	base fs.FS
}

func (b bundleFS) Open(name string) (fs.File, error) {
	name = clean(name)
	if !bundleEntryAllowed(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return b.base.Open(name)
}

func (b bundleFS) ReadDir(name string) ([]fs.DirEntry, error) {
	name = clean(name)
	if !bundleEntryAllowed(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	entries, err := fs.ReadDir(b.base, name)
	if err != nil {
		return nil, err
	}
	visible := make([]fs.DirEntry, 0, len(entries))
	for _, entry := range entries {
		child := entry.Name()
		if name != "." {
			child = name + "/" + child
		}
		if bundleEntryAllowed(child) {
			visible = append(visible, entry)
		}
	}
	return visible, nil
}

func (b bundleFS) ReadFile(name string) ([]byte, error) {
	name = clean(name)
	if !bundleEntryAllowed(name) {
		return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
	}
	return fs.ReadFile(b.base, name)
}

func clean(name string) string {
	name = strings.TrimPrefix(name, "./")
	if name == "" {
		return "."
	}
	return name
}

func bundleEntryAllowed(name string) bool {
	if name == "." {
		return true
	}
	if !bundlePathVisible(name) {
		return false
	}
	return !BundlePathExcluded(name)
}

func bundlePathVisible(name string) bool {
	if name == "." {
		return true
	}
	for _, root := range BundleRoots {
		if name == root || strings.HasPrefix(name, root+"/") || strings.HasPrefix(root, name+"/") {
			return true
		}
	}
	return false
}

type emptyFS struct{}

func (emptyFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}
