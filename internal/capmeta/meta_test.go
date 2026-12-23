package capmeta

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"jimu/internal/assembly"
	"jimu/internal/capabilities/catalog"
	contract "jimu/internal/contract"
	"jimu/internal/profiles/full"
	minimalprofile "jimu/internal/profiles/minimal"

	"github.com/gin-gonic/gin"
)

func comparableDescriptors(in []contract.Descriptor) []contract.Descriptor {
	out := CloneDescriptors(in)
	for i := range out {
		out[i].Migrations = nil
		for j := range out[i].Configs {
			out[i].Configs[j].New = nil
		}
	}
	return out
}

func migrationSnapshot(t *testing.T, fsys fs.FS) map[string]string {
	t.Helper()
	out := map[string]string{}
	if fsys == nil {
		return out
	}
	err := fs.WalkDir(fsys, "migrations", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		out[path] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("walk migrations: %v", err)
	}
	return out
}

func TestMetadataMatchesRuntimeDescriptors(t *testing.T) {
	runtimeCatalog := catalog.All()
	metaCatalog := CatalogAll()
	if !reflect.DeepEqual(comparableDescriptors(metaCatalog), comparableDescriptors(runtimeCatalog)) {
		t.Fatalf("catalog metadata drifted from runtime descriptors")
	}
	for i := range runtimeCatalog {
		if got, want := migrationSnapshot(t, metaCatalog[i].Migrations), migrationSnapshot(t, runtimeCatalog[i].Migrations); !reflect.DeepEqual(got, want) {
			t.Fatalf("capability %s migration content drifted", runtimeCatalog[i].Name)
		}
	}

	fullRuntime := full.Assembly()
	inCatalog := map[string]bool{}
	for _, d := range runtimeCatalog {
		inCatalog[d.Name] = true
	}
	var runtimeExtra []contract.Descriptor
	for _, c := range fullRuntime.Capabilities {
		if !inCatalog[c.Descriptor.Name] {
			runtimeExtra = append(runtimeExtra, c.Descriptor)
		}
	}
	metaExtra := NonCatalogAll()
	if !reflect.DeepEqual(comparableDescriptors(metaExtra), comparableDescriptors(runtimeExtra)) {
		t.Fatalf("non-catalog metadata drifted from runtime descriptors")
	}
	for i := range runtimeExtra {
		if got, want := migrationSnapshot(t, metaExtra[i].Migrations), migrationSnapshot(t, runtimeExtra[i].Migrations); !reflect.DeepEqual(got, want) {
			t.Fatalf("non-catalog %s migration content drifted", runtimeExtra[i].Name)
		}
	}
}

func assertProfileCapabilities(t *testing.T, profile string, metadataCaps []ProfileCapability, runtimeCaps []assembly.Capability) {
	t.Helper()
	if len(metadataCaps) != len(runtimeCaps) {
		t.Fatalf("%s capability count = %d, want %d", profile, len(metadataCaps), len(runtimeCaps))
	}
	for i := range runtimeCaps {
		got := metadataCaps[i]
		want := runtimeCaps[i]
		if got.Descriptor.Name != want.Descriptor.Name ||
			!slices.Equal(got.Drivers, want.Drivers) ||
			got.Ungated != want.Ungated {
			t.Fatalf("%s capability %d = %s/%v/%t, want %s/%v/%t",
				profile, i, got.Descriptor.Name, got.Drivers, got.Ungated,
				want.Descriptor.Name, want.Drivers, want.Ungated)
		}
	}
}

func profileRouteCount(t *testing.T, profile Profile) int {
	t.Helper()
	seen := map[string]bool{}
	total := 0
	for _, c := range profile.Capabilities {
		total += RouteCount(c.Descriptor.Name, seen)
		seen[c.Descriptor.Name] = true
	}
	return total
}

func runtimeRouteCount(t *testing.T, asm assembly.Assembly) int {
	t.Helper()
	gin.SetMode(gin.ReleaseMode)
	res, err := assembly.ProbeAssemblyAt(fullRepoRoot(t), asm, nil)
	if err != nil {
		t.Fatalf("probe assembly: %v", err)
	}
	router := gin.New()
	for _, module := range res.Modules {
		module.RegisterHTTP(router)
	}
	return len(router.Routes())
}

func fullRepoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestMetadataRouteCountsMatchRuntimeSingleCapabilities(t *testing.T) {
	root := fullRepoRoot(t)
	fullAsm := full.Assembly()
	fullOrder := make([]string, 0, len(fullAsm.Capabilities))
	for _, item := range fullAsm.Capabilities {
		fullOrder = append(fullOrder, item.Descriptor.Name)
	}
	for _, name := range catalogNames() {
		t.Run(name, func(t *testing.T) {
			res, err := assembly.ProbeAssemblyAt(root, fullAsm, []string{name})
			if err != nil {
				t.Fatalf("probe %s: %v", name, err)
			}
			gin.SetMode(gin.ReleaseMode)
			router := gin.New()
			for _, module := range res.Modules {
				module.RegisterHTTP(router)
			}
			resolved := map[string]bool{}
			for _, capabilityName := range res.Capabilities {
				resolved[capabilityName] = true
			}
			seen := map[string]bool{}
			expected := 0
			for _, capabilityName := range fullOrder {
				if !resolved[capabilityName] {
					continue
				}
				expected += RouteCount(capabilityName, seen)
				seen[capabilityName] = true
			}
			if expected != len(router.Routes()) {
				t.Fatalf("metadata routes = %d, runtime probe = %d (resolved %v)", expected, len(router.Routes()), res.Capabilities)
			}
		})
	}
}

func catalogNames() []string {
	names := make([]string, 0, len(catalog.All()))
	for _, item := range catalog.All() {
		names = append(names, item.Name)
	}
	return names
}

func TestMetadataRouteCountsMatchRuntimeProfiles(t *testing.T) {
	t.Setenv("APP_ENV", "")
	for name, asm := range map[string]assembly.Assembly{
		"full":    full.Assembly(),
		"minimal": minimalprofile.Assembly(),
	} {
		profile, ok := ProfileLookup(name)
		if !ok {
			t.Fatalf("missing metadata profile %q", name)
		}
		if got, want := profileRouteCount(t, profile), runtimeRouteCount(t, asm); got != want {
			t.Fatalf("%s metadata routes = %d, runtime probe = %d", name, got, want)
		}
	}
}

func TestMetadataProfilesMatchRuntime(t *testing.T) {
	fullMeta, ok := ProfileLookup("full")
	if !ok {
		t.Fatal("missing full metadata profile")
	}
	fullRuntime := full.Assembly()
	if fullMeta.Name != fullRuntime.Name {
		t.Fatalf("full name = %q, want %q", fullMeta.Name, fullRuntime.Name)
	}
	assertProfileCapabilities(t, "full", fullMeta.Capabilities, fullRuntime.Capabilities)

	minimalMeta, ok := ProfileLookup("minimal")
	if !ok {
		t.Fatal("missing minimal metadata profile")
	}
	minimalRuntime := minimalprofile.Assembly()
	if minimalMeta.Name != minimalRuntime.Name {
		t.Fatalf("minimal name = %q, want %q", minimalMeta.Name, minimalRuntime.Name)
	}
	assertProfileCapabilities(t, "minimal", minimalMeta.Capabilities, minimalRuntime.Capabilities)
}
