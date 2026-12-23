package templatesource

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	jimuassets "jimu/tools/internal/templatebundle"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMaterializeWritesBundle(t *testing.T) {
	bundle := fstest.MapFS{
		"go.mod":         &fstest.MapFile{Data: []byte("module jimu\n"), Mode: 0o644},
		"internal/app":   &fstest.MapFile{Data: []byte("package app\n"), Mode: 0o644},
		"scripts/run.sh": &fstest.MapFile{Data: []byte("#!/bin/sh\n"), Mode: 0o644},
	}

	root, cleanup, err := Materialize(bundle)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cleanup() })

	content, err := os.ReadFile(filepath.Join(root, "go.mod"))
	require.NoError(t, err)
	assert.Equal(t, "module jimu\n", string(content))

	info, err := os.Stat(filepath.Join(root, "scripts", "run.sh"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
}

func TestEmbeddedUsesDevFallbackMetadata(t *testing.T) {
	source, cleanup, err := Embedded(fstest.MapFS{
		"go.mod": &fstest.MapFile{Data: []byte("module jimu\n")},
	}, Info{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = cleanup() })

	assert.NotEmpty(t, source.Framework.Version)
	assert.NotEmpty(t, source.Framework.Commit)
}

func TestMaterializeArchiveMatchesCheckout(t *testing.T) {
	repoRoot, ok := jimuassets.RepoRoot()
	require.True(t, ok)

	data, err := jimuassets.BuildArchive(repoRoot)
	require.NoError(t, err)
	bundle, err := jimuassets.ReadArchive(data)
	require.NoError(t, err)

	root, cleanup, err := Materialize(bundle)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cleanup() })

	archived, err := os.ReadFile(filepath.Join(root, "internal", "capabilities", "user", "module.go"))
	require.NoError(t, err)
	onDisk, err := os.ReadFile(filepath.Join(repoRoot, "internal", "capabilities", "user", "module.go"))
	require.NoError(t, err)
	assert.Equal(t, onDisk, archived)

	archivedToolsMod, err := os.ReadFile(filepath.Join(root, "tools", "go.mod"))
	require.NoError(t, err)
	onDiskToolsMod, err := os.ReadFile(filepath.Join(repoRoot, "tools", "go.mod"))
	require.NoError(t, err)
	assert.Equal(t, onDiskToolsMod, archivedToolsMod)

	script, err := os.Stat(filepath.Join(root, "deploy", "scripts", "init-secrets.sh"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), script.Mode().Perm())
}
