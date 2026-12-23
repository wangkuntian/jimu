package manifest

import (
	"encoding/hex"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Validate 检查 manifest 的 schema、路径和动作目标不变量。
func Validate(doc Document) error {
	return validateFor(doc, CurrentSchemaVersion)
}

func validateFor(doc Document, schemaVersion int) error {
	if doc.SchemaVersion == 0 {
		return fmt.Errorf("schema_version is required")
	}
	if doc.SchemaVersion != schemaVersion {
		return fmt.Errorf("unsupported schema version %d (want %d)", doc.SchemaVersion, schemaVersion)
	}
	if schemaVersion == LegacySchemaVersion {
		if doc.Composition != nil {
			return fmt.Errorf("composition is not valid in schema v2")
		}
	}
	if schemaVersion >= SchemaVersionV3 && doc.Composition == nil {
		return fmt.Errorf("composition is required")
	}
	if schemaVersion == SchemaVersionV3 && doc.Generation != nil {
		return fmt.Errorf("generation is not valid in schema v3")
	}
	if schemaVersion >= SchemaVersionV4 && doc.Generation == nil {
		return fmt.Errorf("generation is required")
	}
	if strings.TrimSpace(doc.Framework.Module) == "" {
		return fmt.Errorf("framework.module is required")
	}
	if strings.TrimSpace(doc.Selection.Shape) == "" {
		return fmt.Errorf("selection.shape is required")
	}
	switch doc.Selection.Support {
	case "", "official", "validated", "experimental", "internal":
	default:
		return fmt.Errorf("selection.support has unknown value %q", doc.Selection.Support)
	}
	if err := validateNames("selection.capabilities", doc.Selection.Capabilities); err != nil {
		return err
	}
	if schemaVersion >= CurrentSchemaVersion {
		if err := validateSelectionServices(doc.Selection.Services); err != nil {
			return err
		}
		if err := validateUserOwned(doc.UserOwned); err != nil {
			return err
		}
	}
	if err := validateCapabilities(doc.Capabilities, schemaVersion); err != nil {
		return err
	}
	if schemaVersion >= SchemaVersionV3 {
		if err := validateComposition(*doc.Composition, schemaVersion); err != nil {
			return err
		}
		if !sameStringSet(doc.Composition.Resolved, doc.Selection.Capabilities) {
			return fmt.Errorf("composition.resolved does not match selection.capabilities")
		}
	}
	if schemaVersion >= SchemaVersionV4 {
		if err := validateGeneration(*doc.Generation); err != nil {
			return err
		}
	}
	if schemaVersion >= CurrentSchemaVersion {
		if err := validateBaseServices(doc); err != nil {
			return err
		}
	}

	usedDestinations := map[string]string{}
	for i, action := range doc.Copy {
		if err := validateActionPath(fmt.Sprintf("copy[%d].source", i), action.Source); err != nil {
			return err
		}
		if err := validateActionPath(fmt.Sprintf("copy[%d].destination", i), action.Destination); err != nil {
			return err
		}
		for j, include := range action.Include {
			if err := validateActionPath(fmt.Sprintf("copy[%d].include[%d]", i, j), include); err != nil {
				return err
			}
		}
		for j, exclude := range action.Exclude {
			if exclude == "*_test.go" {
				continue
			}
			if err := validateActionPath(fmt.Sprintf("copy[%d].exclude[%d]", i, j), exclude); err != nil {
				return err
			}
		}
		if err := reserveDestination(usedDestinations, action.Destination, "copy"); err != nil {
			return err
		}
	}
	for i, action := range doc.Templates {
		if err := validateActionPath(fmt.Sprintf("templates[%d].source", i), action.Source); err != nil {
			return err
		}
		if err := validateActionPath(fmt.Sprintf("templates[%d].destination", i), action.Destination); err != nil {
			return err
		}
		if err := reserveDestination(usedDestinations, action.Destination, "templates"); err != nil {
			return err
		}
	}
	for i, action := range doc.Merges {
		if err := validateActionPath(fmt.Sprintf("merges[%d].source", i), action.Source); err != nil {
			return err
		}
		if err := validateActionPath(fmt.Sprintf("merges[%d].destination", i), action.Destination); err != nil {
			return err
		}
	}
	for i, action := range doc.Rewrites {
		if strings.TrimSpace(action.Kind) == "" {
			return fmt.Errorf("rewrites[%d].kind is required", i)
		}
		if strings.TrimSpace(action.From) == "" {
			return fmt.Errorf("rewrites[%d].from is required", i)
		}
		if action.Kind != "file-patch" && strings.TrimSpace(action.To) == "" {
			return fmt.Errorf("rewrites[%d].to is required", i)
		}
		for j, file := range action.Files {
			if err := validateActionPath(fmt.Sprintf("rewrites[%d].files[%d]", i, j), file); err != nil {
				return err
			}
		}
	}
	for i, action := range doc.Assets {
		if err := validateActionPath(fmt.Sprintf("assets[%d].source", i), action.Source); err != nil {
			return err
		}
		if err := validateActionPath(fmt.Sprintf("assets[%d].destination", i), action.Destination); err != nil {
			return err
		}
		if err := reserveDestination(usedDestinations, action.Destination, "assets"); err != nil {
			return err
		}
		for j, pattern := range append(append([]string{}, action.Include...), action.Exclude...) {
			if err := validateActionPath(fmt.Sprintf("assets[%d].patterns[%d]", i, j), pattern); err != nil {
				return err
			}
		}
	}
	for i, rule := range doc.Prune {
		if strings.TrimSpace(rule.Kind) == "" {
			return fmt.Errorf("prune[%d].kind is required", i)
		}
		if err := validateActionPath(fmt.Sprintf("prune[%d].path", i), rule.Path); err != nil {
			return err
		}
	}
	if err := validateUniquePaths("generated_files", doc.GeneratedFiles); err != nil {
		return err
	}
	for i, file := range doc.GeneratedFiles {
		if err := validateActionPath(fmt.Sprintf("generated_files[%d]", i), file); err != nil {
			return err
		}
	}
	generated := make(map[string]bool, len(doc.GeneratedFiles))
	for _, file := range doc.GeneratedFiles {
		generated[file] = true
	}
	hashPaths := make([]string, 0, len(doc.GeneratedFileSHA256))
	for file := range doc.GeneratedFileSHA256 {
		hashPaths = append(hashPaths, file)
	}
	sort.Strings(hashPaths)
	for _, file := range hashPaths {
		if err := validateActionPath("generated_file_sha256", file); err != nil {
			return err
		}
		if !generated[file] {
			return fmt.Errorf("generated_file_sha256 path %q is not listed in generated_files", file)
		}
		if err := validateSHA256("generated_file_sha256["+file+"]", doc.GeneratedFileSHA256[file]); err != nil {
			return err
		}
	}
	if doc.Digest != "" {
		if err := validateSHA256("digest", doc.Digest); err != nil {
			return err
		}
	}
	return nil
}

// ValidateComplete verifies the provenance fields required in a persisted manifest.
func ValidateComplete(doc Document) error {
	return validateCompleteFor(doc, CurrentSchemaVersion)
}

func validateCompleteFor(doc Document, schemaVersion int) error {
	if err := validateFor(doc, schemaVersion); err != nil {
		return err
	}
	if strings.TrimSpace(doc.Framework.Version) == "" {
		return fmt.Errorf("framework.version is required")
	}
	if strings.TrimSpace(doc.Framework.Commit) == "" {
		return fmt.Errorf("framework.commit is required")
	}
	if doc.Selection.Template != "" && strings.TrimSpace(doc.Selection.TemplateVersion) == "" {
		return fmt.Errorf("selection.template_version is required for template %q", doc.Selection.Template)
	}
	if doc.Selection.Template == "" && doc.Selection.TemplateVersion != "" {
		return fmt.Errorf("selection.template_version requires selection.template")
	}
	for _, file := range doc.GeneratedFiles {
		if _, ok := doc.GeneratedFileSHA256[file]; !ok {
			return fmt.Errorf("missing generated file hash for %q", file)
		}
	}
	return nil
}

func validateGeneration(g Generation) error {
	if g.Runtime != "" && g.Runtime != GenerationRuntimeLean && g.Runtime != GenerationRuntimeStandard {
		return fmt.Errorf("generation.runtime must be lean or standard")
	}
	if err := requireEnum("generation.tests", g.Tests, GenerationTestsSelected, GenerationTestsAll, GenerationTestsNone); err != nil {
		return err
	}
	if err := requireEnum("generation.tools_mode", g.ToolsMode, GenerationToolsAuto, GenerationToolsAll, GenerationToolsNone); err != nil {
		return err
	}
	if err := requireEnum("generation.cli", g.CLI, GenerationCLIMinimal, GenerationCLIFull); err != nil {
		return err
	}
	if err := requireEnum("generation.cli_ui", g.CLIUI, GenerationCLIUIDirect, GenerationCLIUIBoth); err != nil {
		return err
	}
	if err := validateSortedUnique("generation.tools_resolved", g.ToolsResolved); err != nil {
		return err
	}
	for _, tool := range g.ToolsResolved {
		switch tool {
		case "logcheck", "checkcapabilities", "profileassets", "heavydeps":
		default:
			return fmt.Errorf("generation.tools_resolved has unknown tool %q", tool)
		}
	}
	if err := validateSortedUnique("generation.deploy", g.Deploy); err != nil {
		return err
	}
	for _, component := range g.Deploy {
		switch component {
		case DeployCompose, DeployK8s, DeployHelm, DeployObservability:
		case "none":
			return fmt.Errorf("generation.deploy must use an empty list instead of %q", component)
		default:
			return fmt.Errorf("generation.deploy has unknown component %q", component)
		}
	}
	return nil
}

func requireEnum(field, value string, allowed ...string) error {
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return fmt.Errorf("%s has unknown value %q", field, value)
}

func validateSortedUnique(field string, values []string) error {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(values))
	for i, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s contains an empty value", field)
		}
		if seen[value] {
			return fmt.Errorf("%s contains duplicate %q", field, value)
		}
		seen[value] = true
		if i > 0 && values[i-1] > value {
			return fmt.Errorf("%s must be sorted", field)
		}
	}
	return nil
}

func validateComposition(composition Composition, schemaVersion int) error {
	wantContract := LegacyCompositionContractVersion
	if schemaVersion >= CurrentSchemaVersion {
		wantContract = CompositionContractVersion
	}
	if composition.ContractVersion != wantContract {
		return fmt.Errorf("composition.contract_version %q is unsupported; want %q", composition.ContractVersion, wantContract)
	}
	for _, field := range []struct {
		name   string
		values []string
	}{
		{"requested", composition.Requested},
		{"resolved", composition.Resolved},
		{"auto_added", composition.AutoAdded},
	} {
		if err := validateNames("composition."+field.name, field.values); err != nil {
			return err
		}
	}
	resolved := make(map[string]bool, len(composition.Resolved))
	for _, name := range composition.Resolved {
		resolved[name] = true
	}
	requested := make(map[string]bool, len(composition.Requested))
	for _, name := range composition.Requested {
		requested[name] = true
		if !resolved[name] {
			return fmt.Errorf("composition.requested references %q which is not resolved", name)
		}
	}
	for _, name := range composition.AutoAdded {
		if !resolved[name] {
			return fmt.Errorf("composition.auto_added references %q which is not resolved", name)
		}
		if requested[name] {
			return fmt.Errorf("composition.auto_added references requested capability %q", name)
		}
	}
	for name := range composition.Drivers {
		if !resolved[name] {
			return fmt.Errorf("composition.drivers references capability %q which is not resolved", name)
		}
	}
	switch composition.Validity {
	case CompositionValidityValid, CompositionValidityInvalid:
	default:
		return fmt.Errorf("composition.validity has unknown value %q", composition.Validity)
	}
	switch composition.Support {
	case CompositionSupportCertified, CompositionSupportValidated, CompositionSupportExperimental:
	default:
		return fmt.Errorf("composition.support has unknown value %q", composition.Support)
	}
	driverNames := make([]string, 0, len(composition.Drivers))
	for name := range composition.Drivers {
		driverNames = append(driverNames, name)
	}
	sort.Strings(driverNames)
	for _, name := range driverNames {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("composition.drivers contains an empty capability name")
		}
		if err := validateNames("composition.drivers."+name, composition.Drivers[name]); err != nil {
			return err
		}
	}
	return nil
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	values := make(map[string]bool, len(left))
	for _, value := range left {
		values[value] = true
	}
	for _, value := range right {
		if !values[value] {
			return false
		}
	}
	return true
}

func validateCapabilities(capabilities []Capability, schemaVersion int) error {
	seen := map[string]bool{}
	for i, capability := range capabilities {
		if strings.TrimSpace(capability.Name) == "" {
			return fmt.Errorf("capabilities[%d].name is required", i)
		}
		if seen[capability.Name] {
			return fmt.Errorf("duplicate capability %q", capability.Name)
		}
		seen[capability.Name] = true
		for field, names := range map[string][]string{
			"requires":              capability.Requires,
			"soft_requires":         capability.SoftRequires,
			"drivers":               capability.Drivers,
			"migration_schema_deps": capability.MigrationSchemaDeps,
		} {
			if err := validateNames(fmt.Sprintf("capabilities[%d].%s", i, field), names); err != nil {
				return err
			}
		}
		if schemaVersion >= CurrentSchemaVersion {
			if err := validateSortedUnique(fmt.Sprintf("capabilities[%d].base_services", i), capability.BaseServices); err != nil {
				return err
			}
			for _, service := range capability.BaseServices {
				if !allowedBaseService(service) {
					return fmt.Errorf("capabilities[%d].base_services has unknown base service %q", i, service)
				}
			}
		} else if err := validateNames(fmt.Sprintf("capabilities[%d].base_services", i), capability.BaseServices); err != nil {
			return err
		}
		switch capability.ProtectedHTTPMiddleware {
		case "", "primary", "fallback":
		default:
			return fmt.Errorf("capabilities[%d].protected middleware has unknown mode %q", i, capability.ProtectedHTTPMiddleware)
		}
		for _, dependency := range capability.MigrationSchemaDeps {
			if dependency == capability.Name {
				return fmt.Errorf("capabilities[%d].migration_schema_deps references itself", i)
			}
		}
		for field, paths := range map[string][]string{
			"configs": capability.Configs, "migrations": capability.Migrations, "assets": capability.Assets,
		} {
			for j, value := range paths {
				if err := validateActionPath(fmt.Sprintf("capabilities[%d].%s[%d]", i, field, j), value); err != nil {
					return err
				}
			}
		}
		for j, permission := range capability.Permissions {
			if strings.TrimSpace(permission.Name) == "" && strings.TrimSpace(permission.Resource) == "" {
				return fmt.Errorf("capabilities[%d].permissions[%d] must have name or resource", i, j)
			}
		}
	}
	return nil
}

func validateSelectionServices(values []string) error {
	if err := validateSortedUnique("selection.services", values); err != nil {
		return err
	}
	for _, spec := range values {
		switch spec {
		case "db:mysql", "db:postgres", "redis", "kafka", "rabbitmq", "s3":
		default:
			return fmt.Errorf("selection.services has unknown service spec %q", spec)
		}
	}
	return nil
}

func validateUserOwned(values []string) error {
	for i, value := range values {
		field := fmt.Sprintf("user_owned[%d]", i)
		if err := validateActionPath(field, value); err != nil {
			return err
		}
		trimmed := strings.TrimSuffix(value, "/")
		if trimmed == "" || trimmed == "." || path.Clean(trimmed) != trimmed {
			return fmt.Errorf("%s must be a clean path prefix, got %q", field, value)
		}
	}
	return nil
}

// IsUserOwned reports whether rel falls under one of the user-owned path
// prefixes. Paths and prefixes are cleaned before the boundary-aware prefix
// check, so "internal/business-other/x.go" never matches "internal/business/".
func IsUserOwned(rel string, prefixes []string) bool {
	if rel == "" || len(prefixes) == 0 {
		return false
	}
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return false
	}
	for _, prefix := range prefixes {
		cleanedPrefix := path.Clean(strings.TrimSpace(prefix))
		if cleanedPrefix == "." || cleanedPrefix == ".." || strings.HasPrefix(cleanedPrefix, "../") || path.IsAbs(cleanedPrefix) {
			continue
		}
		if cleaned == cleanedPrefix || strings.HasPrefix(cleaned, cleanedPrefix+"/") {
			return true
		}
	}
	return false
}

func allowedBaseService(service string) bool {
	switch service {
	case "db", "redis", "kafka", "rabbitmq", "s3":
		return true
	default:
		return false
	}
}

func validateBaseServices(doc Document) error {
	if err := validateSortedUnique("composition.base_services", doc.Composition.BaseServices); err != nil {
		return err
	}
	for _, service := range doc.Composition.BaseServices {
		if !allowedBaseService(service) {
			return fmt.Errorf("composition.base_services has unknown base service %q", service)
		}
	}
	derived := map[string]bool{}
	for _, spec := range doc.Selection.Services {
		kind := baseServiceKind(spec)
		if kind == "" {
			return fmt.Errorf("selection.services has unknown service spec %q", spec)
		}
		derived[kind] = true
	}
	for _, capability := range doc.Capabilities {
		for _, service := range capability.BaseServices {
			derived[service] = true
		}
	}
	actual := make(map[string]bool, len(doc.Composition.BaseServices))
	for _, service := range doc.Composition.BaseServices {
		actual[service] = true
	}
	for service := range derived {
		if !actual[service] {
			return fmt.Errorf("composition.base_services is missing required base service %q", service)
		}
	}
	for service := range actual {
		if !derived[service] {
			return fmt.Errorf("composition.base_services contains unexpected base service %q", service)
		}
	}
	return nil
}

func validateNames(field string, values []string) error {
	seen := map[string]bool{}
	for i, value := range values {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s[%d] must not be empty", field, i)
		}
		if seen[value] {
			return fmt.Errorf("duplicate value %q in %s", value, field)
		}
		seen[value] = true
	}
	return nil
}

func validateUniquePaths(field string, values []string) error {
	seen := map[string]bool{}
	for _, value := range values {
		if seen[value] {
			return fmt.Errorf("duplicate path %q in %s", value, field)
		}
		seen[value] = true
	}
	return nil
}

func validateActionPath(field, value string) error {
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}
	if strings.IndexByte(value, 0) >= 0 {
		return fmt.Errorf("%s contains NUL", field)
	}
	if filepath.IsAbs(value) || path.IsAbs(value) || strings.HasPrefix(value, "\\") || isWindowsAbs(value) {
		return fmt.Errorf("%s must be relative, got absolute path %q", field, value)
	}
	if strings.Contains(value, "\\") {
		return fmt.Errorf("%s must use slash-separated relative paths", field)
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == ".." {
			return fmt.Errorf("%s contains forbidden .. path segment", field)
		}
	}
	if path.Clean(value) == "." {
		return fmt.Errorf("%s must not be the current directory", field)
	}
	return nil
}

func validateSHA256(field, value string) error {
	if !strings.HasPrefix(value, "sha256:") {
		return fmt.Errorf("invalid %s %q: want sha256:<64 hex characters>", field, value)
	}
	hexPart := strings.TrimPrefix(value, "sha256:")
	if len(hexPart) != 64 {
		return fmt.Errorf("invalid %s %q: want sha256:<64 hex characters>", field, value)
	}
	if _, err := hex.DecodeString(hexPart); err != nil {
		return fmt.Errorf("invalid %s %q: %w", field, value, err)
	}
	return nil
}

func isWindowsAbs(value string) bool {
	return len(value) >= 3 && ((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) && value[1] == ':' && (value[2] == '/' || value[2] == '\\')
}

func reserveDestination(used map[string]string, destination, kind string) error {
	if previous, ok := used[destination]; ok {
		return fmt.Errorf("duplicate destination %q in %s and %s", destination, previous, kind)
	}
	used[destination] = kind
	return nil
}
