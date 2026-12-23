// Command metadata-gen regenerates internal/capmeta/data_gen.go from the
// framework's runtime capability/profile declarations.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"

	"jimu/internal/capabilities/catalog"
	"jimu/internal/contract"
	"jimu/internal/profiles/full"
	"jimu/internal/profiles/minimal"
)

func quote(s string) string { return strconv.Quote(s) }

func strs(values []string) string {
	if len(values) == 0 {
		return "nil"
	}
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = quote(value)
	}
	return "[]string{" + strings.Join(parts, ", ") + "}"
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
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = baseService(value)
	}
	return "[]contract.BaseService{" + strings.Join(parts, ", ") + "}"
}

func descriptorLiteral(d contract.Descriptor) string {
	var b strings.Builder
	b.WriteString("contract.Descriptor{\n")
	fmt.Fprintf(&b, "Name: %s,\n", quote(d.Name))
	if len(d.Requires) > 0 {
		fmt.Fprintf(&b, "Requires: %s,\n", strs(d.Requires))
	}
	if d.Mount != "" {
		fmt.Fprintf(&b, "Mount: %s,\n", mount(d.Mount))
	}
	if len(d.SoftRequires) > 0 {
		fmt.Fprintf(&b, "SoftRequires: %s,\n", strs(d.SoftRequires))
	}
	if len(d.Drivers) > 0 {
		fmt.Fprintf(&b, "Drivers: %s,\n", strs(d.Drivers))
	}
	if len(d.Conflicts) > 0 {
		fmt.Fprintf(&b, "Conflicts: %s,\n", strs(d.Conflicts))
	}
	if len(d.Provides) > 0 {
		b.WriteString("Provides: []contract.ProvidedPort{\n")
		for _, item := range d.Provides {
			fmt.Fprintf(&b, "{Name: %s},\n", quote(item.Name))
		}
		b.WriteString("},\n")
	}
	if len(d.Consumes) > 0 {
		b.WriteString("Consumes: []contract.ConsumedPort{\n")
		for _, item := range d.Consumes {
			fmt.Fprintf(&b, "{Name: %s, Required: %t},\n", quote(item.Name), item.Required)
		}
		b.WriteString("},\n")
	}
	if len(d.DriverSpecs) > 0 {
		b.WriteString("DriverSpecs: []contract.DriverSpec{\n")
		for _, item := range d.DriverSpecs {
			fmt.Fprintf(&b, "{Name: %s, BaseServices: %s},\n", quote(item.Name), baseServices(item.BaseServices))
		}
		b.WriteString("},\n")
	}
	if len(d.Permissions) > 0 {
		b.WriteString("Permissions: []contract.Permission{\n")
		for _, item := range d.Permissions {
			fmt.Fprintf(&b, "{Name: %s, Resource: %s, Action: %s},\n", quote(item.Name), quote(item.Resource), quote(item.Action))
		}
		b.WriteString("},\n")
	}
	if len(d.Owns) > 0 {
		fmt.Fprintf(&b, "Owns: %s,\n", strs(d.Owns))
	}
	if d.Migrations != nil {
		fmt.Fprintf(&b, "Migrations: NewFS(migrationData[%s]),\n", quote(d.Name))
	}
	if len(d.MigrationSchemaDeps) > 0 {
		fmt.Fprintf(&b, "MigrationSchemaDeps: %s,\n", strs(d.MigrationSchemaDeps))
	}
	if len(d.BaseServices) > 0 {
		fmt.Fprintf(&b, "BaseServices: %s,\n", baseServices(d.BaseServices))
	}
	if d.ProtectedHTTPMiddleware != "" {
		fmt.Fprintf(&b, "ProtectedHTTPMiddleware: %s,\n", middlewareMode(d.ProtectedHTTPMiddleware))
	}
	if len(d.Configs) > 0 {
		b.WriteString("Configs: []contract.ConfigSpec{\n")
		for _, item := range d.Configs {
			fmt.Fprintf(&b, "{Section: %s},\n", quote(item.Section))
		}
		b.WriteString("},\n")
	}
	if len(d.Assets) > 0 {
		fmt.Fprintf(&b, "Assets: %s,\n", strs(d.Assets))
	}
	b.WriteString("}")
	return b.String()
}

func migrationMap(d contract.Descriptor) map[string]string {
	out := map[string]string{}
	if d.Migrations == nil {
		return out
	}
	_ = fs.WalkDir(d.Migrations, "migrations", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(d.Migrations, path)
		if err != nil {
			return err
		}
		out[path] = string(data)
		return nil
	})
	return out
}

var routeCounts = map[string]int{
	"access":       14,
	"apidocs":      1,
	"apikey":       4,
	"audit":        5,
	"auth":         10,
	"breach":       0,
	"cache":        0,
	"captcha":      1,
	"console":      12,
	"dataops":      4,
	"encryption":   0,
	"grpc":         0,
	"mfa":          6,
	"notification": 0,
	"oauth":        2,
	"outbox":       0,
	"passkey":      7,
	"queue":        10,
	"search":       0,
	"storage":      0,
	"tenant":       11,
	"uploadsec":    2,
	"user":         7,
	"ws":           0,
}

var routeRequires = map[string][]string{
	"uploadsec": {"storage"},
}

type profileCapability struct {
	name    string
	drivers []string
	ungated bool
}

func generate() ([]byte, error) {
	cat := catalog.All()
	fullAsm := full.Assembly()
	minAsm := minimal.Assembly()
	catNames := map[string]bool{}
	for _, descriptor := range cat {
		catNames[descriptor.Name] = true
	}
	var extra []contract.Descriptor
	for _, item := range fullAsm.Capabilities {
		if !catNames[item.Descriptor.Name] {
			extra = append(extra, item.Descriptor)
		}
	}
	all := append(append([]contract.Descriptor{}, cat...), extra...)

	var b bytes.Buffer
	b.WriteString("// Code generated by tools/cmd/metadata-gen; DO NOT EDIT.\n")
	b.WriteString("package capmeta\n\n")
	b.WriteString("import contract \"jimu/internal/contract/metadata\"\n\n")
	b.WriteString("var migrationData = map[string]map[string]string{\n")
	for _, descriptor := range all {
		files := migrationMap(descriptor)
		if len(files) == 0 {
			continue
		}
		keys := make([]string, 0, len(files))
		for key := range files {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		fmt.Fprintf(&b, "%s: {\n", quote(descriptor.Name))
		for _, key := range keys {
			fmt.Fprintf(&b, "%s: %s,\n", quote(key), quote(files[key]))
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var catalogDescriptors = []contract.Descriptor{\n")
	for _, descriptor := range cat {
		b.WriteString(descriptorLiteral(descriptor))
		b.WriteString(",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var nonCatalogDescriptors = []contract.Descriptor{\n")
	for _, descriptor := range extra {
		b.WriteString(descriptorLiteral(descriptor))
		b.WriteString(",\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("var profileSpecs = map[string]profileSpec{\n")
	writeProfile := func(name string, caps []profileCapability, base []contract.BaseService) {
		fmt.Fprintf(&b, "%s: {Name: %s, ", quote(name), quote(name))
		if len(base) > 0 {
			fmt.Fprintf(&b, "BaseServices: %s, ", baseServices(base))
		}
		b.WriteString("Capabilities: []profileCapabilitySpec{\n")
		for _, item := range caps {
			fmt.Fprintf(&b, "{Name: %s, Drivers: %s, Ungated: %t},\n", quote(item.name), strs(item.drivers), item.ungated)
		}
		b.WriteString("},\n},\n")
	}
	var fullCaps, minimalCaps []profileCapability
	for _, item := range fullAsm.Capabilities {
		fullCaps = append(fullCaps, profileCapability{item.Descriptor.Name, item.Drivers, item.Ungated})
	}
	for _, item := range minAsm.Capabilities {
		minimalCaps = append(minimalCaps, profileCapability{item.Descriptor.Name, item.Drivers, item.Ungated})
	}
	writeProfile("full", fullCaps, fullAsm.BaseServices)
	writeProfile("minimal", minimalCaps, minAsm.BaseServices)
	b.WriteString("}\n\n")
	b.WriteString("var routeCounts = map[string]int{\n")
	routeNames := make([]string, 0, len(routeCounts))
	for name := range routeCounts {
		routeNames = append(routeNames, name)
	}
	sort.Strings(routeNames)
	for _, name := range routeNames {
		fmt.Fprintf(&b, "%s: %d,\n", quote(name), routeCounts[name])
	}
	b.WriteString("}\n\n")
	b.WriteString("var routeRequires = map[string][]string{\n")
	requireNames := make([]string, 0, len(routeRequires))
	for name := range routeRequires {
		requireNames = append(requireNames, name)
	}
	sort.Strings(requireNames)
	for _, name := range requireNames {
		fmt.Fprintf(&b, "%s: %s,\n", quote(name), strs(routeRequires[name]))
	}
	b.WriteString("}\n")
	src, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format generated metadata: %w", err)
	}
	return src, nil
}

func main() {
	out := flag.String("out", "../internal/capmeta/data_gen.go", "output file")
	check := flag.Bool("check", false, "verify output is up to date without writing")
	flag.Parse()

	generated, err := generate()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *check {
		current, err := os.ReadFile(*out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "read %s: %v\n", *out, err)
			os.Exit(1)
		}
		if !bytes.Equal(current, generated) {
			fmt.Fprintf(os.Stderr, "%s is stale; run `make metadata-sync`\n", *out)
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(*out, generated, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
