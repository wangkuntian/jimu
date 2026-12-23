package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"jimu/tools/generator/manifest"

	"github.com/stretchr/testify/require"
)

func TestCreateWritesManifestAndRejectsNonEmptyTarget(t *testing.T) {
	source := t.TempDir()
	writeFile(t, source, "input.txt", "generated\n")
	writeFile(t, source, "config.yaml", "base:\n  enabled: true\nnew:\n  value: source\n")
	doc := fixtureDocument("generated.txt", "config.yaml")
	target := filepath.Join(t.TempDir(), "project")
	result, err := Create(doc, CreateOptions{Target: target, SourceRoot: source, Module: "example.com/app", NoTidy: true, NoSelfCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.FileCount == 0 {
		t.Fatal("Create() returned no generated files")
	}
	if _, err := LoadProjectManifest(target); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, "user.txt", "keep\n")
	if _, err := Create(doc, CreateOptions{Target: target, SourceRoot: source, Module: "example.com/app", NoTidy: true, NoSelfCheck: true}); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("Create() error = %v, want non-empty target rejection", err)
	}
}

func TestCreateManifestRecordsActualGeneratedFileHashes(t *testing.T) {
	source := t.TempDir()
	writeFile(t, source, "input.txt", "generated\n")
	writeFile(t, source, "config.yaml", "base:\n  enabled: true\n")
	doc := fixtureDocument("generated.txt", "config.yaml")
	target := filepath.Join(t.TempDir(), "project")
	if _, err := Create(doc, CreateOptions{Target: target, SourceRoot: source, Module: "example.com/app", NoTidy: true, NoSelfCheck: true}); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadProjectManifest(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := manifest.ValidateComplete(loaded); err != nil {
		t.Fatal(err)
	}
	if len(loaded.GeneratedFileSHA256) != len(loaded.GeneratedFiles) {
		t.Fatalf("hashes=%d generated files=%d", len(loaded.GeneratedFileSHA256), len(loaded.GeneratedFiles))
	}
	for _, rel := range loaded.GeneratedFiles {
		content, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(content)
		want := "sha256:" + hex.EncodeToString(sum[:])
		if got := loaded.GeneratedFileSHA256[rel]; got != want {
			t.Fatalf("hash for %s = %q, want %q", rel, got, want)
		}
	}
}

func TestCreateForceReplacesExistingProject(t *testing.T) {
	source := t.TempDir()
	writeFile(t, source, "input.txt", "new\n")
	writeFile(t, source, "config.yaml", "base:\n  enabled: true\nnew:\n  value: source\n")
	doc := fixtureDocument("generated.txt", "config.yaml")
	target := filepath.Join(t.TempDir(), "project")
	if _, err := Create(doc, CreateOptions{Target: target, SourceRoot: source, Module: "example.com/app", NoTidy: true, NoSelfCheck: true}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, "old.txt", "old\n")
	if _, err := Create(doc, CreateOptions{Target: target, SourceRoot: source, Module: "example.com/app", Force: true, NoTidy: true, NoSelfCheck: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("old file still exists, stat error = %v", err)
	}
}

func TestCreateRenderFailureLeavesExistingTarget(t *testing.T) {
	source := t.TempDir()
	writeFile(t, source, "bad.go", "package ???\n")
	writeFile(t, source, "config.yaml", "base:\n  enabled: true\n")
	doc := fixtureDocument("bad.go", "config.yaml")
	doc.Copy[0].Source = "bad.go"
	target := filepath.Join(t.TempDir(), "project")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, "user.txt", "keep\n")
	if _, err := Create(doc, CreateOptions{Target: target, SourceRoot: source, Module: "example.com/app", Force: true, NoTidy: true, NoSelfCheck: true}); err == nil {
		t.Fatal("Create() succeeded with invalid generated Go source")
	}
	if got := readFile(t, target, "user.txt"); got != "keep\n" {
		t.Fatalf("existing target changed after render failure: %q", got)
	}
}

func TestCreatePrunesRuntimeUnreachablePackage(t *testing.T) {
	source := t.TempDir()
	writeFile(t, source, "go.mod", "module example.com/app\n\ngo 1.26\n")
	writeFile(t, source, "cmd/server/main.go", "package main\n\nfunc main() {}\n")
	writeFile(t, source, "internal/unreachable/unreachable.go", "package unreachable\n")
	doc := fixtureDocument("generated.txt", "config.yaml")
	doc.Copy = []manifest.CopyAction{
		{Source: "go.mod", Destination: "go.mod"},
		{Source: "cmd/server", Destination: "cmd/server"},
		{Source: "internal/unreachable", Destination: "internal/unreachable"},
	}
	doc.Merges = nil
	doc.Rewrites = nil
	doc.GeneratedFiles = []string{"go.mod", "cmd/server/main.go", "internal/unreachable/unreachable.go"}
	dir := filepath.Join(t.TempDir(), "project")
	_, err := Create(doc, CreateOptions{
		Target: dir, SourceRoot: source, Module: "example.com/app",
		NoTidy: true, NoSelfCheck: true,
		Prune: RuntimePrune{
			Enabled: true, Module: "example.com/app",
			Roots:     []string{"example.com/app/cmd/server"},
			Platforms: []Platform{{GOOS: "linux", GOARCH: "amd64"}},
			Tests:     "selected",
		},
	})
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(dir, "cmd/server/main.go"))
	require.NoFileExists(t, filepath.Join(dir, "internal/unreachable/unreachable.go"))
	loaded, err := LoadProjectManifest(dir)
	require.NoError(t, err)
	require.NotContains(t, loaded.GeneratedFiles, "internal/unreachable/unreachable.go")
	require.NotContains(t, loaded.GeneratedFileSHA256, "internal/unreachable/unreachable.go")
	require.NoError(t, manifest.ValidateComplete(loaded))
}

func TestUpdatePreservesUserFilesEditedConfigAndIsIdempotent(t *testing.T) {
	source := t.TempDir()
	writeFile(t, source, "input.txt", "generated\n")
	writeFile(t, source, "new.txt", "new\n")
	writeFile(t, source, "config.yaml", "base:\n  enabled: true\nnew:\n  value: source\n")
	doc := fixtureDocument("generated.txt", "config.yaml")
	target := filepath.Join(t.TempDir(), "project")
	if _, err := Create(doc, CreateOptions{Target: target, SourceRoot: source, Module: "example.com/app", NoTidy: true, NoSelfCheck: true}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, target, "user.txt", "keep\n")
	writeFile(t, target, "config.yaml", "base:\n  enabled: false\nuser:\n  value: custom\n")
	next := doc
	next.Copy = append(next.Copy, manifest.CopyAction{Source: "new.txt", Destination: "new.txt"})
	next.GeneratedFiles = append(next.GeneratedFiles, "new.txt")
	if _, err := Update(doc, next, UpdateOptions{ProjectRoot: target, SourceRoot: source}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, target, "user.txt"); got != "keep\n" {
		t.Fatalf("user file = %q", got)
	}
	if got := readFile(t, target, "config.yaml"); got != "base:\n  enabled: false\nuser:\n  value: custom\nnew:\n  value: source\n" {
		t.Fatalf("merged config = %q", got)
	}
	loaded, err := LoadProjectManifest(target)
	if err != nil {
		t.Fatal(err)
	}
	hashes, err := manifest.HashFiles(target, loaded.GeneratedFiles)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(hashes, loaded.GeneratedFileSHA256) {
		t.Fatalf("update did not hash final generated content: got=%v want=%v", loaded.GeneratedFileSHA256, hashes)
	}
	first := readFile(t, target, manifestRel)
	result, err := Update(next, next, UpdateOptions{ProjectRoot: target, SourceRoot: source})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Changed) != 0 || len(result.Removed) != 0 {
		t.Fatalf("idempotent update changed=%v removed=%v", result.Changed, result.Removed)
	}
	if second := readFile(t, target, manifestRel); second != first {
		t.Fatal("idempotent update changed manifest bytes")
	}
}

func TestLoadProjectManifestRejectsMissingAndBadDigest(t *testing.T) {
	root := t.TempDir()
	if _, err := LoadProjectManifest(root); err == nil || !strings.Contains(err.Error(), manifestRel) {
		t.Fatalf("missing manifest error = %v", err)
	}
	doc := fixtureDocument("generated.txt", "config.yaml")
	doc.GeneratedFileSHA256 = map[string]string{
		"generated.txt": "sha256:" + strings.Repeat("a", 64),
		"config.yaml":   "sha256:" + strings.Repeat("b", 64),
	}
	if err := manifest.Write(filepath.Join(root, manifestRel), doc); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, manifestRel)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content = []byte(strings.Replace(string(content), "generated.txt", "changed.txt", 1))
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProjectManifest(root); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("bad digest error = %v", err)
	}
}

func TestFilterUserOwnedRespectsPathBoundary(t *testing.T) {
	slash := FilterUserOwned([]string{
		"internal/business/business.go",
		"internal/business/sub/helper.go",
		"internal/business-other/main.go",
		"internal/businesslike.go",
	}, []string{"internal/business/"})
	require.Equal(t, []string{"internal/business-other/main.go", "internal/businesslike.go"}, slash)

	noSlash := FilterUserOwned([]string{
		"internal/business",
		"internal/business/a.go",
		"internal/business-other/a.go",
	}, []string{"internal/business"})
	require.Equal(t, []string{"internal/business-other/a.go"}, noSlash)
}

func fixtureDocument(generated, config string) manifest.Document {
	return manifest.Document{
		SchemaVersion: manifest.CurrentSchemaVersion,
		Framework:     manifest.Framework{Module: "jimu", Version: "v0.5.0-dev", Commit: strings.Repeat("a", 40)},
		Selection:     manifest.Selection{Shape: "app"},
		Composition: &manifest.Composition{
			ContractVersion: manifest.CompositionContractVersion,
			Requested:       []string{},
			Resolved:        []string{},
			AutoAdded:       []string{},
			Drivers:         map[string][]string{},
			Validity:        manifest.CompositionValidityValid,
			Support:         manifest.CompositionSupportExperimental,
		},
		Generation: &manifest.Generation{
			Tests:         manifest.GenerationTestsAll,
			ToolsMode:     manifest.GenerationToolsAll,
			ToolsResolved: []string{},
			Deploy:        []string{},
			CLI:           manifest.GenerationCLIFull,
			CLIUI:         manifest.GenerationCLIUIDirect,
		},
		Copy:           []manifest.CopyAction{{Source: "input.txt", Destination: generated}},
		Merges:         []manifest.MergeAction{{Source: config, Destination: config, Strategy: "sections"}},
		Rewrites:       []manifest.RewriteAction{{Kind: "module", From: "jimu", To: "example.com/app"}},
		GeneratedFiles: []string{generated, config},
	}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
