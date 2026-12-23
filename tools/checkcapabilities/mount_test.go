package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCapabilityFixture(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module jimu\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "internal", "capabilities", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestMountGateRejectsRegisterHTTPWithNone(t *testing.T) {
	root := writeCapabilityFixture(t, "route-less", map[string]string{
		"capability.go": `package routeless

import "jimu/internal/contract"

var Descriptor = contract.Descriptor{Name: "route-less", Mount: contract.MountNone}

func (m *Module) RegisterHTTP(r contract.Router) {}
`,
	})
	err := checkMountNone(root, []string{"route-less"})
	if err == nil || !strings.Contains(err.Error(), "MountNone") || !strings.Contains(err.Error(), "RegisterHTTP") {
		t.Fatalf("error = %v, want MountNone/RegisterHTTP violation", err)
	}
}

func TestMountGateRejectsRegisterHTTPWithNoneInAnotherFile(t *testing.T) {
	root := writeCapabilityFixture(t, "route-less", map[string]string{
		"capability.go": `package routeless

import "jimu/internal/contract"

var Descriptor = contract.Descriptor{Name: "route-less", Mount: contract.MountNone}
`,
		"module.go": `package routeless

import "jimu/internal/contract"

func (m Module) RegisterHTTP(r contract.Router) {}
`,
	})
	err := checkMountNone(root, []string{"route-less"})
	if err == nil || !strings.Contains(err.Error(), "MountNone") {
		t.Fatalf("error = %v, want MountNone violation", err)
	}
}

func TestMountGateAllowsNoneWithoutRegisterHTTPAndProtectedWithRegisterHTTP(t *testing.T) {
	tests := map[string]map[string]string{
		"route-less": {
			"capability.go": `package capability

import "jimu/internal/contract"

var Descriptor = contract.Descriptor{Name: "route-less", Mount: contract.MountNone}
`,
		},
		"protected": {
			"capability.go": `package capability

import "jimu/internal/contract"

var Descriptor = contract.Descriptor{Name: "protected", Mount: contract.MountProtected}

func (m *Module) RegisterHTTP(r contract.Router) {}
`,
		},
	}
	for name, files := range tests {
		t.Run(name, func(t *testing.T) {
			root := writeCapabilityFixture(t, name, files)
			if err := checkMountNone(root, []string{name}); err != nil {
				t.Fatalf("checkMountNone() = %v, want nil", err)
			}
		})
	}
}
