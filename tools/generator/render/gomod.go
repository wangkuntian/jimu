package render

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
	modmodule "golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// renderGoMod synthesizes the generated project's single-module baseline from
// the root and tools module files. Requirements are merged deterministically,
// local module edges (jimu/jimu-tools) are removed, and TUI-only tool
// requirements are kept only when the generated CLI actually includes the TUI.
func renderGoMod(sourceRoot, destinationRoot string, source, destination string, data map[string]any) error {
	module, _ := data["Module"].(string)
	if module == "" {
		return fmt.Errorf("go.mod template requires Module data")
	}
	includeTUI, _ := data["IncludeTUI"].(bool)

	rootPath, err := safeJoin(sourceRoot, source)
	if err != nil {
		return err
	}
	rootContent, err := os.ReadFile(rootPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", source, err)
	}
	rootFile, err := modfile.Parse(source, rootContent, nil)
	if err != nil {
		return fmt.Errorf("parse %s: %w", source, err)
	}
	toolsPath, err := safeJoin(sourceRoot, "tools/go.mod")
	if err != nil {
		return err
	}
	toolsContent, err := os.ReadFile(toolsPath)
	if err != nil {
		return fmt.Errorf("read tools/go.mod: %w", err)
	}
	toolsFile, err := modfile.Parse("tools/go.mod", toolsContent, nil)
	if err != nil {
		return fmt.Errorf("parse tools/go.mod: %w", err)
	}

	required := map[string]toolRequirement{}
	for _, req := range rootFile.Require {
		if isFrameworkModule(req.Mod.Path) {
			continue
		}
		required[req.Mod.Path] = toolRequirement{version: req.Mod.Version, indirect: req.Indirect}
	}
	toolModules := toolModulePaths(sourceRoot, toolsFile)
	for _, req := range toolsFile.Require {
		if isFrameworkModule(req.Mod.Path) {
			continue
		}
		_, inRoot := required[req.Mod.Path]
		if !includeTUI && !inRoot && !toolModules[req.Mod.Path] {
			continue
		}
		existing, ok := required[req.Mod.Path]
		if !ok {
			required[req.Mod.Path] = toolRequirement{version: req.Mod.Version, indirect: req.Indirect}
			continue
		}
		version := pickModuleVersion(existing.version, req.Mod.Version)
		required[req.Mod.Path] = toolRequirement{
			version:  version,
			indirect: existing.indirect && req.Indirect,
		}
	}

	merged := make([]*modfile.Require, 0, len(required))
	for path, req := range required {
		merged = append(merged, &modfile.Require{
			Mod:      modmodule.Version{Path: path, Version: req.version},
			Indirect: req.indirect,
		})
	}
	slices.SortFunc(merged, func(a, b *modfile.Require) int {
		return strings.Compare(a.Mod.Path, b.Mod.Path)
	})

	if err := rootFile.AddModuleStmt(module); err != nil {
		return fmt.Errorf("set module directive: %w", err)
	}
	rootFile.SetRequire(merged)
	for _, replace := range slices.Clone(rootFile.Replace) {
		if isFrameworkModule(replace.Old.Path) || isLocalModulePath(replace.New.Path) {
			_ = rootFile.DropReplace(replace.Old.Path, replace.Old.Version)
		}
	}
	rootFile.Cleanup()
	formatted, err := rootFile.Format()
	if err != nil {
		return fmt.Errorf("format go.mod: %w", err)
	}
	return writeGeneratedFile(destinationRoot, destination, formatted)
}

type toolRequirement struct {
	version  string
	indirect bool
}

func isFrameworkModule(path string) bool {
	return path == "jimu" || path == "jimu/tools" || strings.HasPrefix(path, "jimu/")
}

func isLocalModulePath(path string) bool {
	return path == "." || path == ".." || strings.HasPrefix(path, "./") || strings.HasPrefix(path, "../") || filepath.IsAbs(path)
}

func pickModuleVersion(a, b string) string {
	if a == b {
		return a
	}
	if cmp := semver.Compare(a, b); cmp != 0 {
		if cmp > 0 {
			return a
		}
		return b
	}
	if b < a {
		return b
	}
	return a
}

// toolModulePaths finds the tools-module modules imported by the tool sources
// copied into generated projects. This keeps checkcapabilities/logcheck deps
// even if the root module stops listing them.
func toolModulePaths(sourceRoot string, toolsFile *modfile.File) map[string]bool {
	paths := map[string]bool{}
	var modulePaths []string
	for _, req := range toolsFile.Require {
		if isFrameworkModule(req.Mod.Path) {
			continue
		}
		modulePaths = append(modulePaths, req.Mod.Path)
	}
	sort.Slice(modulePaths, func(i, j int) bool { return len(modulePaths[i]) > len(modulePaths[j]) })
	for _, dir := range []string{"tools/checkcapabilities", "tools/logcheck", "tools/internal/heavydeps", "tools/internal/profileassets"} {
		root := filepath.Join(sourceRoot, filepath.FromSlash(dir))
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return nil
			}
			for _, spec := range file.Imports {
				importPath, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					continue
				}
				for _, modPath := range modulePaths {
					if importPath == modPath || strings.HasPrefix(importPath, modPath+"/") {
						paths[modPath] = true
						break
					}
				}
			}
			return nil
		})
	}
	return paths
}

func renderGoSum(sourceRoot, destinationRoot, source, destination string) error {
	rootPath, err := safeJoin(sourceRoot, source)
	if err != nil {
		return err
	}
	rootContent, err := os.ReadFile(rootPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", source, err)
	}
	toolsPath, err := safeJoin(sourceRoot, "tools/go.sum")
	if err != nil {
		return err
	}
	toolsContent, err := os.ReadFile(toolsPath)
	if err != nil {
		return fmt.Errorf("read tools/go.sum: %w", err)
	}
	lines := map[string]bool{}
	for _, content := range [][]byte{rootContent, toolsContent} {
		for _, line := range strings.Split(string(content), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				lines[line] = true
			}
		}
	}
	sorted := make([]string, 0, len(lines))
	for line := range lines {
		sorted = append(sorted, line)
	}
	sort.Strings(sorted)
	content := strings.Join(sorted, "\n") + "\n"
	return writeGeneratedFile(destinationRoot, destination, []byte(content))
}

func writeGeneratedFile(destinationRoot, destination string, content []byte) error {
	target, err := safeJoin(destinationRoot, destination)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, content, 0o644); err != nil {
		return err
	}
	return nil
}
