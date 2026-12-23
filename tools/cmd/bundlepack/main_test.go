package main

import (
	"os"
	"path/filepath"
	"testing"

	jimuassets "jimu/tools/internal/templatebundle"

	"github.com/stretchr/testify/require"
)

func TestBundlepackCheckRejectsStaleArchive(t *testing.T) {
	root, ok := jimuassets.RepoRoot()
	require.True(t, ok)
	archive := filepath.Join(t.TempDir(), "bundle.tar.gz")

	require.NoError(t, run([]string{"--root", root, "--output", archive}))
	require.NoError(t, run([]string{"--root", root, "--output", archive, "--check"}))

	data, err := os.ReadFile(archive)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(archive, append(data, 0), 0o644))

	err = run([]string{"--root", root, "--output", archive, "--check"})
	require.ErrorContains(t, err, "stale")
}

func TestBundlepackCheckRejectsMissingArchive(t *testing.T) {
	root, ok := jimuassets.RepoRoot()
	require.True(t, ok)

	err := run([]string{"--root", root, "--output", filepath.Join(t.TempDir(), "missing.tar.gz"), "--check"})
	require.Error(t, err)
}
