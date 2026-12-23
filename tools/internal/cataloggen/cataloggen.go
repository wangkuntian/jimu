// Package cataloggen renders the generated project's trimmed metadata catalog.
// It turns framework metadata into Go source so generated CLI binaries do not
// import capability runtime packages merely to obtain descriptors/migrations.
package cataloggen

import (
	"fmt"
	"go/format"
	"slices"
	"sort"
	"strconv"
	"strings"

	capmeta "jimu/internal/capmeta"
	contract "jimu/internal/contract/metadata"
)

type Entry struct {
	Name  string
	Alias string
}

func quote(s string) string { return strconv.Quote(s) }

func strs(values []string) string {
	if len(values) == 0 {
		return "nil"
	}
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = quote(value)
	}
	return "[]string{" + strings.Join(out, ", ") + "}"
}

func mount(value contract.MountPoint) string {
	switch value {
	case contract.MountPublic:
		return "contract.MountPublic"
	case contract.MountProtected:
		return "contract.MountProtected"
	case contract.MountSelfManaged:
		return "contract.MountSelfManaged"
	case contract.MountNone:
		return "contract.MountNone"
	default:
		return "contract.MountPoint(" + quote(string(value)) + ")"
	}
}

func middlewareMode(value contract.ProtectedHTTPMiddlewareMode) string {
	switch value {
	case contract.ProtectedHTTPMiddlewarePrimary:
		return "contract.ProtectedHTTPMiddlewarePrimary"
	case contract.ProtectedHTTPMiddlewareFallback:
		return "contract.ProtectedHTTPMiddlewareFallback"
	case contract.ProtectedHTTPMiddlewareNone:
		return "contract.ProtectedHTTPMiddlewareNone"
	default:
		return "contract.ProtectedHTTPMiddlewareMode(" + quote(string(value)) + ")"
	}
}

func baseService(value contract.BaseService) string {
	switch value {
	case contract.BaseServiceDatabase:
		return "contract.BaseServiceDatabase"
	case contract.BaseServiceRedis:
		return "contract.BaseServiceRedis"
	case contract.BaseServiceKafka:
		return "contract.BaseServiceKafka"
	case contract.BaseServiceRabbitMQ:
		return "contract.BaseServiceRabbitMQ"
	case contract.BaseServiceS3:
		return "contract.BaseServiceS3"
	default:
		return "contract.BaseService(" + quote(string(value)) + ")"
	}
}

func baseServices(values []contract.BaseService) string {
	if len(values) == 0 {
		return "nil"
	}
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = baseService(value)
	}
	return "[]contract.BaseService{" + strings.Join(out, ", ") + "}"
}

// DescriptorLiteral renders a metadata descriptor literal for generated catalog entries.
func DescriptorLiteral(descriptor contract.Descriptor, migrationExpr string) string {
	var b strings.Builder
	b.WriteString("contract.Descriptor{\n")
	fmt.Fprintf(&b, "Name: %s,\n", quote(descriptor.Name))
	if len(descriptor.Requires) > 0 {
		fmt.Fprintf(&b, "Requires: %s,\n", strs(descriptor.Requires))
	}
	if descriptor.Mount != "" {
		fmt.Fprintf(&b, "Mount: %s,\n", mount(descriptor.Mount))
	}
	if len(descriptor.SoftRequires) > 0 {
		fmt.Fprintf(&b, "SoftRequires: %s,\n", strs(descriptor.SoftRequires))
	}
	if len(descriptor.Drivers) > 0 {
		fmt.Fprintf(&b, "Drivers: %s,\n", strs(descriptor.Drivers))
	}
	if len(descriptor.Conflicts) > 0 {
		fmt.Fprintf(&b, "Conflicts: %s,\n", strs(descriptor.Conflicts))
	}
	if len(descriptor.Provides) > 0 {
		b.WriteString("Provides: []contract.ProvidedPort{\n")
		for _, item := range descriptor.Provides {
			fmt.Fprintf(&b, "{Name: %s},\n", quote(item.Name))
		}
		b.WriteString("},\n")
	}
	if len(descriptor.Consumes) > 0 {
		b.WriteString("Consumes: []contract.ConsumedPort{\n")
		for _, item := range descriptor.Consumes {
			fmt.Fprintf(&b, "{Name: %s, Required: %t},\n", quote(item.Name), item.Required)
		}
		b.WriteString("},\n")
	}
	if len(descriptor.DriverSpecs) > 0 {
		b.WriteString("DriverSpecs: []contract.DriverSpec{\n")
		for _, item := range descriptor.DriverSpecs {
			fmt.Fprintf(&b, "{Name: %s, BaseServices: %s},\n", quote(item.Name), baseServices(item.BaseServices))
		}
		b.WriteString("},\n")
	}
	if len(descriptor.Permissions) > 0 {
		b.WriteString("Permissions: []contract.Permission{\n")
		for _, item := range descriptor.Permissions {
			fmt.Fprintf(&b, "{Name: %s, Resource: %s, Action: %s},\n", quote(item.Name), quote(item.Resource), quote(item.Action))
		}
		b.WriteString("},\n")
	}
	if len(descriptor.Owns) > 0 {
		fmt.Fprintf(&b, "Owns: %s,\n", strs(descriptor.Owns))
	}
	if descriptor.Migrations != nil {
		fmt.Fprintf(&b, "Migrations: %s,\n", migrationExpr)
	}
	if len(descriptor.MigrationSchemaDeps) > 0 {
		fmt.Fprintf(&b, "MigrationSchemaDeps: %s,\n", strs(descriptor.MigrationSchemaDeps))
	}
	if len(descriptor.BaseServices) > 0 {
		fmt.Fprintf(&b, "BaseServices: %s,\n", baseServices(descriptor.BaseServices))
	}
	if descriptor.ProtectedHTTPMiddleware != "" {
		fmt.Fprintf(&b, "ProtectedHTTPMiddleware: %s,\n", middlewareMode(descriptor.ProtectedHTTPMiddleware))
	}
	if len(descriptor.Configs) > 0 {
		b.WriteString("Configs: []contract.ConfigSpec{\n")
		for _, item := range descriptor.Configs {
			fmt.Fprintf(&b, "{Section: %s},\n", quote(item.Section))
		}
		b.WriteString("},\n")
	}
	if len(descriptor.Assets) > 0 {
		fmt.Fprintf(&b, "Assets: %s,\n", strs(descriptor.Assets))
	}
	b.WriteString("}")
	return b.String()
}

// MigrationCapabilities returns entry names that declare migrations.
func MigrationCapabilities(entries []Entry) []string {
	out := make([]string, 0)
	for _, entry := range entries {
		if descriptor, ok := capmeta.DescriptorByName(entry.Name); ok && descriptor.Migrations != nil {
			out = append(out, entry.Name)
		}
	}
	return out
}

// RenderEntriesFile renders entries.go with metadata descriptors.
func RenderEntriesFile(entries []Entry, drivers map[string][]string) ([]byte, error) {
	type renderedEntry struct {
		entry       Entry
		descriptor  contract.Descriptor
		importAlias string
	}
	rendered := make([]renderedEntry, 0, len(entries))
	imports := map[string]string{}
	for _, entry := range entries {
		descriptor, ok := capmeta.DescriptorByName(entry.Name)
		if !ok {
			return nil, fmt.Errorf("catalog entries: unknown capability %q", entry.Name)
		}
		if chosen := append([]string(nil), drivers[entry.Name]...); len(chosen) > 0 {
			slices.Sort(chosen)
			descriptor.Drivers = chosen
			filtered := descriptor.DriverSpecs[:0]
			for _, spec := range descriptor.DriverSpecs {
				for _, driver := range chosen {
					if spec.Name == driver {
						filtered = append(filtered, spec)
						break
					}
				}
			}
			descriptor.DriverSpecs = filtered
		}
		item := renderedEntry{entry: entry, descriptor: descriptor}
		if descriptor.Migrations != nil {
			item.importAlias = entry.Name + "migrations"
			imports[item.importAlias] = "jimu/internal/capabilities/" + entry.Name + "/migrations"
		}
		rendered = append(rendered, item)
	}

	var b strings.Builder
	b.WriteString("// Code generated by jimu new; DO NOT EDIT.\n")
	b.WriteString("package catalog\n\n")
	b.WriteString("import (\n")
	b.WriteString("\tcontract \"jimu/internal/contract/metadata\"\n")
	aliases := make([]string, 0, len(imports))
	for alias := range imports {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	for _, alias := range aliases {
		fmt.Fprintf(&b, "\t%s %s\n", alias, quote(imports[alias]))
	}
	b.WriteString(")\n\n")
	b.WriteString("type catalogEntry struct {\n\tDescriptor contract.Descriptor\n}\n\n")
	for _, item := range rendered {
		migrationExpr := ""
		if item.importAlias != "" {
			migrationExpr = fmt.Sprintf("newPrefixedFS(%s.FS, \"migrations\")", item.importAlias)
		}
		fmt.Fprintf(&b, "var %s = catalogEntry{Descriptor: %s}\n\n", item.entry.Alias, DescriptorLiteral(item.descriptor, migrationExpr))
	}
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return nil, fmt.Errorf("format catalog entries: %w", err)
	}
	return src, nil
}
