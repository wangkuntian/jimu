package capmeta

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"time"
)

// MapFS is a tiny read-only fs.FS backed by an in-memory path→content map.
// It exists so generated metadata can embed migrations without importing the
// runtime capability packages or duplicating the migrations directory layout.
type MapFS map[string]string

type mapFileInfo struct {
	name  string
	size  int64
	isDir bool
}

func (i mapFileInfo) Name() string { return i.name }
func (i mapFileInfo) Size() int64  { return i.size }
func (i mapFileInfo) Mode() fs.FileMode {
	if i.isDir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}
func (i mapFileInfo) ModTime() time.Time { return time.Time{} }
func (i mapFileInfo) IsDir() bool        { return i.isDir }
func (i mapFileInfo) Sys() any           { return nil }

type mapDirEntry struct {
	name  string
	isDir bool
}

func (e mapDirEntry) Name() string { return e.name }
func (e mapDirEntry) IsDir() bool  { return e.isDir }
func (e mapDirEntry) Type() fs.FileMode {
	if e.isDir {
		return fs.ModeDir
	}
	return 0
}
func (e mapDirEntry) Info() (fs.FileInfo, error) {
	return mapFileInfo{name: e.name, isDir: e.isDir}, nil
}

func cleanPath(name string) (string, error) {
	if name == "" {
		return "", &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	name = path.Clean(name)
	if name == "." {
		return ".", nil
	}
	if strings.HasPrefix(name, "/") || name == ".." || strings.HasPrefix(name, "../") {
		return "", &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	return name, nil
}

func (m MapFS) hasDir(name string) bool {
	if name == "." {
		return true
	}
	prefix := name + "/"
	for file := range m {
		if strings.HasPrefix(file, prefix) {
			return true
		}
	}
	return false
}

func (m MapFS) entries(name string) ([]fs.DirEntry, error) {
	clean, err := cleanPath(name)
	if err != nil {
		return nil, err
	}
	if !m.hasDir(clean) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	prefix := ""
	if clean != "." {
		prefix = clean + "/"
	}
	seen := map[string]bool{}
	var out []fs.DirEntry
	for file := range m {
		if prefix != "" && !strings.HasPrefix(file, prefix) {
			continue
		}
		rest := strings.TrimPrefix(file, prefix)
		if rest == "" {
			continue
		}
		head, _, hasSlash := strings.Cut(rest, "/")
		if seen[head] {
			continue
		}
		seen[head] = true
		isDir := hasSlash || m.hasDir(path.Join(clean, head))
		out = append(out, mapDirEntry{name: head, isDir: isDir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

// Open implements fs.FS.
func (m MapFS) Open(name string) (fs.File, error) {
	clean, err := cleanPath(name)
	if err != nil {
		return nil, err
	}
	if data, ok := m[clean]; ok {
		return &mapFile{info: mapFileInfo{name: path.Base(clean), size: int64(len(data))}, reader: strings.NewReader(data)}, nil
	}
	if m.hasDir(clean) {
		entries, _ := m.entries(clean)
		return &mapDirFile{info: mapFileInfo{name: path.Base(clean), isDir: true}, entries: entries}, nil
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// ReadDir implements fs.ReadDirFS.
func (m MapFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.entries(name) }

// Stat implements fs.StatFS.
func (m MapFS) Stat(name string) (fs.FileInfo, error) {
	clean, err := cleanPath(name)
	if err != nil {
		return nil, err
	}
	if data, ok := m[clean]; ok {
		return mapFileInfo{name: path.Base(clean), size: int64(len(data))}, nil
	}
	if m.hasDir(clean) {
		return mapFileInfo{name: path.Base(clean), isDir: true}, nil
	}
	return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
}

// ReadFile implements fs.ReadFileFS.
func (m MapFS) ReadFile(name string) ([]byte, error) {
	clean, err := cleanPath(name)
	if err != nil {
		return nil, err
	}
	if data, ok := m[clean]; ok {
		return []byte(data), nil
	}
	return nil, &fs.PathError{Op: "read", Path: name, Err: fs.ErrNotExist}
}

var (
	_ fs.FS         = MapFS{}
	_ fs.ReadDirFS  = MapFS{}
	_ fs.StatFS     = MapFS{}
	_ fs.ReadFileFS = MapFS{}
)

type mapFile struct {
	info   mapFileInfo
	reader *strings.Reader
}

func (f *mapFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *mapFile) Read(p []byte) (int, error) {
	if f.reader == nil {
		return 0, &fs.PathError{Op: "read", Path: f.info.name, Err: errors.New("is a directory")}
	}
	return f.reader.Read(p)
}
func (f *mapFile) Close() error { return nil }

type mapDirFile struct {
	info    mapFileInfo
	entries []fs.DirEntry
	offset  int
}

func (f *mapDirFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (f *mapDirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: f.info.name, Err: errors.New("is a directory")}
}
func (f *mapDirFile) Close() error { return nil }
func (f *mapDirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		rest := slices.Clone(f.entries[f.offset:])
		f.offset = len(f.entries)
		return rest, nil
	}
	if f.offset >= len(f.entries) {
		return nil, io.EOF
	}
	end := min(f.offset+n, len(f.entries))
	rest := slices.Clone(f.entries[f.offset:end])
	f.offset = end
	return rest, nil
}

var _ fs.ReadDirFile = (*mapDirFile)(nil)
