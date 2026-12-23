// Package catalog is the metadata-only view of the formal capability catalog.
// It has no runtime capability imports and is safe to link into CLI/generator binaries.
package catalog

import (
	"jimu/internal/capability"
	"jimu/internal/capmeta"
	contract "jimu/internal/contract/metadata"
)

var entries = func() []contract.Descriptor {
	all := capmeta.CatalogAll()
	for i := range all {
		all[i] = stripConfigConstructors(all[i])
	}
	return all
}()

func stripConfigConstructors(d contract.Descriptor) contract.Descriptor {
	for i := range d.Configs {
		d.Configs[i].New = nil
	}
	return d
}

// MigrationSchemaDeps 是迁移集必须一并带上的 schema 依赖（与 runtime catalog 同源）。
var MigrationSchemaDeps = collectMigrationSchemaDeps(entries)

// ValidateDeclarations 校验全量清单的声明结构 + 软依赖错别字。
func ValidateDeclarations() error { return capability.ValidateDeclarations(entries, Names()) }

// All 返回清单中全部能力的深拷贝。
func All() []contract.Descriptor { return capmeta.CloneDescriptors(entries) }

// Names 返回清单中的能力名，按清单顺序。
func Names() []string {
	out := make([]string, 0, len(entries))
	for _, d := range entries {
		out = append(out, d.Name)
	}
	return out
}

// KnownNames 返回声明校验使用的全量能力名。
func KnownNames() []string { return Names() }

// Degradation 是 capability.Degradation 的别名。
type Degradation = capability.Degradation

// Degraded 返回已解析启用集里被声明但缺失的软依赖。
func Degraded(caps []contract.Descriptor) []Degradation { return capability.Degraded(caps) }

// Resolve 解析全量清单上的启用集。
func Resolve(enabled []string) ([]contract.Descriptor, error) {
	return capability.Resolve(entries, enabled)
}

// MigrationSet 返回迁移集（声明集 ∪ schema 依赖），按 catalog 拓扑序。
func MigrationSet(declared map[string]bool) []contract.Descriptor {
	return filterAll(WithMigrationSchemaDeps(declared))
}

// WithMigrationSchemaDeps 在给定能力名集合上补齐 schema 依赖。
func WithMigrationSchemaDeps(declared map[string]bool) map[string]bool {
	out := make(map[string]bool, len(declared))
	for name := range declared {
		out[name] = true
	}
	for name := range declared {
		for _, dep := range MigrationSchemaDeps[name] {
			out[dep] = true
		}
	}
	return out
}

func filterAll(declared map[string]bool) []contract.Descriptor {
	out := make([]contract.Descriptor, 0, len(declared))
	for _, d := range All() {
		if declared[d.Name] {
			out = append(out, d)
		}
	}
	return out
}

func collectMigrationSchemaDeps(descriptors []contract.Descriptor) map[string][]string {
	out := map[string][]string{}
	for _, descriptor := range descriptors {
		if len(descriptor.MigrationSchemaDeps) == 0 {
			continue
		}
		out[descriptor.Name] = append([]string(nil), descriptor.MigrationSchemaDeps...)
	}
	return out
}
