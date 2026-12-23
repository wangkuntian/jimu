package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
)

// legacyDocument mirrors the read-only v2/v3/v4 wire shape, whose capability
// facts used runtime_services instead of base_services and whose selection and
// composition predate the services/base_services fields.
type legacyDocument struct {
	SchemaVersion       int                `json:"schema_version"`
	Framework           Framework          `json:"framework"`
	Selection           legacySelection    `json:"selection"`
	Composition         *legacyComposition `json:"composition,omitempty"`
	Generation          *Generation        `json:"generation,omitempty"`
	Capabilities        []legacyCapability `json:"capabilities"`
	Copy                []CopyAction       `json:"copy"`
	Templates           []TemplateAction   `json:"templates"`
	Merges              []MergeAction      `json:"merges"`
	Rewrites            []RewriteAction    `json:"rewrites"`
	Assets              []AssetAction      `json:"assets"`
	Prune               []PruneRule        `json:"prune"`
	Report              ReportSpec         `json:"report"`
	GeneratedFiles      []string           `json:"generated_files"`
	GeneratedFileSHA256 map[string]string  `json:"generated_file_sha256"`
	Digest              string             `json:"digest"`
}

type legacySelection struct {
	Shape           string              `json:"shape"`
	Template        string              `json:"template"`
	TemplateVersion string              `json:"template_version"`
	Profile         string              `json:"profile"`
	Support         string              `json:"support"`
	Capabilities    []string            `json:"capabilities"`
	Drivers         map[string][]string `json:"drivers"`
}

type legacyComposition struct {
	ContractVersion string              `json:"contract_version"`
	Requested       []string            `json:"requested"`
	Resolved        []string            `json:"resolved"`
	AutoAdded       []string            `json:"auto_added"`
	Drivers         map[string][]string `json:"drivers"`
	Validity        string              `json:"validity"`
	Support         string              `json:"support"`
}

type legacyCapability struct {
	Name                    string       `json:"name"`
	Requires                []string     `json:"requires"`
	SoftRequires            []string     `json:"soft_requires"`
	MigrationOnly           bool         `json:"migration_only"`
	DomainOnly              bool         `json:"domain_only"`
	Owns                    []string     `json:"owns"`
	Configs                 []string     `json:"configs"`
	Permissions             []Permission `json:"permissions"`
	Mount                   string       `json:"mount"`
	Migrations              []string     `json:"migrations"`
	Drivers                 []string     `json:"drivers"`
	Assets                  []string     `json:"assets"`
	ProtectedHTTPMiddleware string       `json:"protected_http_middleware"`
	MigrationSchemaDeps     []string     `json:"migration_schema_deps"`
	RuntimeServices         []string     `json:"runtime_services"`
}

func decodeStrict[T any](b []byte) (T, error) {
	var value T
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, fmt.Errorf("decode manifest: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return value, fmt.Errorf("decode manifest: multiple JSON values")
		}
		return value, fmt.Errorf("decode manifest: %w", err)
	}
	return value, nil
}

// Load 从磁盘读取并严格校验 manifest。文件必须包含与内容匹配的 digest。
func Load(path string) (Document, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Document{}, fmt.Errorf("read manifest %s: %w", path, err)
	}
	var probe struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		return Document{}, fmt.Errorf("decode manifest: %w", err)
	}
	if probe.SchemaVersion == 0 {
		return Document{}, fmt.Errorf("schema_version is required")
	}
	switch probe.SchemaVersion {
	case CurrentSchemaVersion:
		doc, err := decodeStrict[Document](b)
		if err != nil {
			return Document{}, err
		}
		if err := validatePersistedFields(b, CurrentSchemaVersion); err != nil {
			return Document{}, err
		}
		if err := ValidateComplete(doc); err != nil {
			return Document{}, err
		}
		if err := validateDigest(doc); err != nil {
			return Document{}, err
		}
		return doc, nil
	case SchemaVersionV4, SchemaVersionV3, LegacySchemaVersion:
		version := probe.SchemaVersion
		legacy, err := decodeStrict[legacyDocument](b)
		if err != nil {
			return Document{}, err
		}
		if err := validatePersistedFields(b, version); err != nil {
			return Document{}, err
		}
		raw := legacy.document()
		if err := validateCompleteFor(raw, version); err != nil {
			return Document{}, err
		}
		if err := validateLegacyDigest(legacy, version); err != nil {
			return Document{}, err
		}
		upgraded, err := upgradeLegacy(raw)
		if err != nil {
			return Document{}, err
		}
		if version == SchemaVersionV4 {
			return inferV4PostgresDialect(projectRootForManifest(path), upgraded)
		}
		return upgraded, nil
	default:
		return Document{}, fmt.Errorf("unsupported schema version %d", probe.SchemaVersion)
	}
}

func projectRootForManifest(manifestPath string) string {
	dir := filepath.Dir(manifestPath)
	if filepath.Base(dir) == ".jimu" {
		return filepath.Dir(dir)
	}
	return dir
}

// inferV4PostgresDialect 从 v4 项目的受管生成文件推断 postgres 方言。
// v4 manifest 不记录显式 db 服务，只有有效基础服务包含 db 且项目里确有受管
// internal/platform/db/postgres.go 时才补 selection.services=["db:postgres"]；
// 无 DB 项目即使残留 driver 文件也保持空，避免误开 DB 服务。
func inferV4PostgresDialect(projectRoot string, doc Document) (Document, error) {
	if doc.Composition == nil || !slices.Contains(doc.Composition.BaseServices, "db") {
		return doc, nil
	}
	const postgresFile = "internal/platform/db/postgres.go"
	if !slices.Contains(doc.GeneratedFiles, postgresFile) {
		return doc, nil
	}
	info, err := os.Stat(filepath.Join(projectRoot, filepath.FromSlash(postgresFile)))
	if err != nil || info.IsDir() {
		return doc, nil
	}
	doc.Selection.Services = []string{"db:postgres"}
	// v5 support match keys include the effective db dialect. The previous
	// generator stamped template/support identity without knowing the dialect,
	// so a v4 postgres project no longer matches its mysql-based official entry.
	doc.Selection.Template = ""
	doc.Selection.TemplateVersion = ""
	doc.Selection.Support = "experimental"
	if doc.Composition != nil {
		doc.Composition.Support = CompositionSupportExperimental
	}
	doc.Digest = ""
	digest, err := Digest(doc)
	if err != nil {
		return Document{}, err
	}
	doc.Digest = digest
	return doc, nil
}

func validateDigest(doc Document) error {
	if doc.Digest == "" {
		return fmt.Errorf("manifest digest is required")
	}
	expected, err := Digest(doc)
	if err != nil {
		return err
	}
	if doc.Digest != expected {
		return fmt.Errorf("manifest digest mismatch: got %q, want %q", doc.Digest, expected)
	}
	return nil
}

func validateLegacyDigest(doc legacyDocument, version int) error {
	if doc.Digest == "" {
		return fmt.Errorf("manifest digest is required")
	}
	expected, err := digestLegacyDocument(doc, version)
	if err != nil {
		return err
	}
	if doc.Digest != expected {
		return fmt.Errorf("manifest digest mismatch: got %q, want %q", doc.Digest, expected)
	}
	return nil
}

func digestLegacyDocument(doc legacyDocument, version int) (string, error) {
	if err := validateLegacyFor(doc.document(), version); err != nil {
		return "", err
	}
	doc.SchemaVersion = version
	doc.Digest = ""
	b, err := marshalLegacyCanonical(doc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func validateLegacyFor(doc Document, version int) error {
	return validateFor(doc, version)
}

func (doc legacyDocument) document() Document {
	out := Document{
		SchemaVersion:       doc.SchemaVersion,
		Framework:           doc.Framework,
		Selection:           Selection{Shape: doc.Selection.Shape, Template: doc.Selection.Template, TemplateVersion: doc.Selection.TemplateVersion, Profile: doc.Selection.Profile, Support: doc.Selection.Support, Capabilities: slices.Clone(doc.Selection.Capabilities), Drivers: cloneDriverMap(doc.Selection.Drivers)},
		Generation:          doc.Generation,
		Copy:                doc.Copy,
		Templates:           doc.Templates,
		Merges:              doc.Merges,
		Rewrites:            doc.Rewrites,
		Assets:              doc.Assets,
		Prune:               doc.Prune,
		Report:              doc.Report,
		GeneratedFiles:      doc.GeneratedFiles,
		GeneratedFileSHA256: doc.GeneratedFileSHA256,
		Digest:              doc.Digest,
	}
	if doc.Composition != nil {
		out.Composition = &Composition{
			ContractVersion: doc.Composition.ContractVersion,
			Requested:       slices.Clone(doc.Composition.Requested),
			Resolved:        slices.Clone(doc.Composition.Resolved),
			AutoAdded:       slices.Clone(doc.Composition.AutoAdded),
			Drivers:         cloneDriverMap(doc.Composition.Drivers),
			Validity:        doc.Composition.Validity,
			Support:         doc.Composition.Support,
		}
	}
	out.Capabilities = make([]Capability, 0, len(doc.Capabilities))
	for _, capability := range doc.Capabilities {
		out.Capabilities = append(out.Capabilities, Capability{
			Name:                    capability.Name,
			Requires:                capability.Requires,
			SoftRequires:            capability.SoftRequires,
			MigrationOnly:           capability.MigrationOnly,
			DomainOnly:              capability.DomainOnly,
			Owns:                    capability.Owns,
			Configs:                 capability.Configs,
			Permissions:             capability.Permissions,
			Mount:                   capability.Mount,
			Migrations:              capability.Migrations,
			Drivers:                 capability.Drivers,
			Assets:                  capability.Assets,
			ProtectedHTTPMiddleware: capability.ProtectedHTTPMiddleware,
			MigrationSchemaDeps:     capability.MigrationSchemaDeps,
			BaseServices:            slices.Clone(capability.RuntimeServices),
		})
	}
	return out
}

func legacyDocumentFrom(doc Document) legacyDocument {
	out := legacyDocument{
		SchemaVersion:       doc.SchemaVersion,
		Framework:           doc.Framework,
		Selection:           legacySelection{Shape: doc.Selection.Shape, Template: doc.Selection.Template, TemplateVersion: doc.Selection.TemplateVersion, Profile: doc.Selection.Profile, Support: doc.Selection.Support, Capabilities: doc.Selection.Capabilities, Drivers: doc.Selection.Drivers},
		Generation:          doc.Generation,
		Copy:                doc.Copy,
		Templates:           doc.Templates,
		Merges:              doc.Merges,
		Rewrites:            doc.Rewrites,
		Assets:              doc.Assets,
		Prune:               doc.Prune,
		Report:              doc.Report,
		GeneratedFiles:      doc.GeneratedFiles,
		GeneratedFileSHA256: doc.GeneratedFileSHA256,
		Digest:              doc.Digest,
	}
	if doc.Composition != nil {
		out.Composition = &legacyComposition{
			ContractVersion: doc.Composition.ContractVersion,
			Requested:       doc.Composition.Requested,
			Resolved:        doc.Composition.Resolved,
			AutoAdded:       doc.Composition.AutoAdded,
			Drivers:         doc.Composition.Drivers,
			Validity:        doc.Composition.Validity,
			Support:         doc.Composition.Support,
		}
	}
	out.Capabilities = make([]legacyCapability, 0, len(doc.Capabilities))
	for _, capability := range doc.Capabilities {
		out.Capabilities = append(out.Capabilities, legacyCapability{
			Name:                    capability.Name,
			Requires:                capability.Requires,
			SoftRequires:            capability.SoftRequires,
			MigrationOnly:           capability.MigrationOnly,
			DomainOnly:              capability.DomainOnly,
			Owns:                    capability.Owns,
			Configs:                 capability.Configs,
			Permissions:             capability.Permissions,
			Mount:                   capability.Mount,
			Migrations:              capability.Migrations,
			Drivers:                 capability.Drivers,
			Assets:                  capability.Assets,
			ProtectedHTTPMiddleware: capability.ProtectedHTTPMiddleware,
			MigrationSchemaDeps:     capability.MigrationSchemaDeps,
			RuntimeServices:         capability.BaseServices,
		})
	}
	return out
}

func validatePersistedFields(content []byte, schemaVersion int) error {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(content, &root); err != nil {
		return fmt.Errorf("decode manifest fields: %w", err)
	}
	if schemaVersion == LegacySchemaVersion {
		if _, ok := root["composition"]; ok {
			return fmt.Errorf("composition is not valid in schema v2")
		}
	}
	if schemaVersion == SchemaVersionV3 {
		if _, ok := root["generation"]; ok {
			return fmt.Errorf("generation is not valid in schema v3")
		}
	}
	if err := requireJSONField(root, "generated_file_sha256"); err != nil {
		return err
	}
	var framework map[string]json.RawMessage
	if err := json.Unmarshal(root["framework"], &framework); err != nil {
		return fmt.Errorf("decode framework fields: %w", err)
	}
	if err := requireJSONField(framework, "dirty"); err != nil {
		return fmt.Errorf("framework.%w", err)
	}
	var selection map[string]json.RawMessage
	if err := json.Unmarshal(root["selection"], &selection); err != nil {
		return fmt.Errorf("decode selection fields: %w", err)
	}
	if err := requireJSONField(selection, "template_version"); err != nil {
		return fmt.Errorf("selection.%w", err)
	}
	if schemaVersion >= SchemaVersionV3 {
		if err := requireJSONField(root, "composition"); err != nil {
			return err
		}
		var composition map[string]json.RawMessage
		if err := json.Unmarshal(root["composition"], &composition); err != nil {
			return fmt.Errorf("decode composition fields: %w", err)
		}
		fields := []string{"contract_version", "requested", "resolved", "auto_added", "drivers", "validity", "support"}
		if schemaVersion >= CurrentSchemaVersion {
			fields = append(fields, "base_services")
		}
		for _, field := range fields {
			if err := requireJSONField(composition, field); err != nil {
				return fmt.Errorf("composition.%w", err)
			}
		}
	}
	if schemaVersion >= SchemaVersionV4 {
		if err := requireJSONField(root, "generation"); err != nil {
			return err
		}
		var generation map[string]json.RawMessage
		if err := json.Unmarshal(root["generation"], &generation); err != nil {
			return fmt.Errorf("decode generation fields: %w", err)
		}
		for _, field := range []string{"runtime_closure", "tests", "tools_mode", "tools_resolved", "deploy", "cli", "cli_ui"} {
			if err := requireJSONField(generation, field); err != nil {
				return fmt.Errorf("generation.%w", err)
			}
		}
	}
	if schemaVersion >= CurrentSchemaVersion {
		if err := requireJSONField(selection, "services"); err != nil {
			return fmt.Errorf("selection.%w", err)
		}
	}
	return nil
}

func requireJSONField(fields map[string]json.RawMessage, name string) error {
	value, ok := fields[name]
	if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
		return fmt.Errorf("%s is required", name)
	}
	return nil
}

// CanonicalJSON 返回不含尾部换行的确定性 JSON。map 键由 encoding/json 按字典序编码，
// 生成文件列表和 map 中的切片在这里统一排序。
func CanonicalJSON(doc Document) ([]byte, error) {
	if err := Validate(doc); err != nil {
		return nil, err
	}
	return marshalCanonical(doc)
}

func marshalCanonical(doc Document) ([]byte, error) {
	normalized := normalize(doc)
	b, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("encode canonical manifest: %w", err)
	}
	return b, nil
}

// Digest 计算不包含自身 digest 字段的 canonical JSON SHA-256。
func Digest(doc Document) (string, error) {
	doc.Digest = ""
	b, err := CanonicalJSON(doc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func marshalLegacyCanonical(doc legacyDocument) ([]byte, error) {
	normalized := normalizeLegacy(doc)
	b, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("encode canonical manifest: %w", err)
	}
	return b, nil
}

func legacyDocumentToV5(doc legacyDocument) (Document, error) {
	raw := doc.document()
	if doc.SchemaVersion == SchemaVersionV4 {
		return upgradeFromLegacy(raw)
	}
	return upgradeLegacy(raw)
}

// decodeV4ToV5 converts a decoded schema v4 manifest into the current schema.
func decodeV4ToV5(doc legacyDocument) (Document, error) {
	return legacyDocumentToV5(doc)
}

func upgradeLegacy(doc Document) (Document, error) {
	if doc.SchemaVersion == LegacySchemaVersion {
		if doc.Composition == nil {
			doc.Composition = &Composition{
				ContractVersion: LegacyCompositionContractVersion,
				Requested:       sortedClone(doc.Selection.Capabilities),
				Resolved:        sortedClone(doc.Selection.Capabilities),
				AutoAdded:       []string{},
				Drivers:         cloneDriverMap(doc.Selection.Drivers),
				Validity:        CompositionValidityValid,
				Support:         compositionSupportFromLegacy(doc.Selection.Support),
			}
		}
	}
	if doc.Generation == nil {
		generation := GenerationDefaults(doc)
		doc.Generation = &generation
	}
	return upgradeFromLegacy(doc)
}

func upgradeFromLegacy(doc Document) (Document, error) {
	doc.SchemaVersion = CurrentSchemaVersion
	doc.Digest = ""
	converted, err := convertToV5(doc)
	if err != nil {
		return Document{}, err
	}
	digest, err := Digest(converted)
	if err != nil {
		return Document{}, err
	}
	converted.Digest = digest
	return converted, nil
}

// convertToV5 maps legacy capability runtime_services and composition facts
// into the schema v5 base-service model.
func convertToV5(doc Document) (Document, error) {
	doc.SchemaVersion = CurrentSchemaVersion
	doc.UserOwned = []string{}
	doc.Selection.Services = []string{}
	if doc.Composition != nil {
		doc.Composition.ContractVersion = CompositionContractVersion
	}
	storageDrivers := map[string]bool{}
	for _, driver := range doc.Selection.Drivers["storage"] {
		storageDrivers[driver] = true
	}
	if doc.Composition != nil {
		for _, driver := range doc.Composition.Drivers["storage"] {
			storageDrivers[driver] = true
		}
	}
	for i := range doc.Capabilities {
		seen := map[string]bool{}
		services := make([]string, 0, len(doc.Capabilities[i].BaseServices))
		add := func(service string) {
			if service == "" || seen[service] {
				return
			}
			seen[service] = true
			services = append(services, service)
		}
		for _, value := range doc.Capabilities[i].BaseServices {
			switch value {
			case "mysql", "db":
				add("db")
			default:
				add(value)
			}
		}
		if doc.Capabilities[i].Name == "storage" && (storageDrivers["s3"] || storageDrivers["minio"] || storageDrivers["oss"]) {
			add("s3")
		}
		slices.Sort(services)
		doc.Capabilities[i].BaseServices = services
	}
	if doc.Composition != nil {
		base := map[string]bool{}
		for _, spec := range doc.Selection.Services {
			base[baseServiceKind(spec)] = true
		}
		for _, capability := range doc.Capabilities {
			for _, service := range capability.BaseServices {
				base[service] = true
			}
		}
		names := make([]string, 0, len(base))
		for name := range base {
			if name != "" {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		doc.Composition.BaseServices = names
	}
	return doc, nil
}

func baseServiceKind(spec string) string {
	switch spec {
	case "db", "db:mysql", "db:postgres":
		return "db"
	case "redis", "kafka", "rabbitmq", "s3":
		return spec
	default:
		return ""
	}
}

// GenerationDefaults returns the generation policy implied by a v2/v3
// manifest. It is deliberately conservative: no compose, no TUI, and the
// tools/tests that older projects actually carried.
func GenerationDefaults(doc Document) Generation {
	generation := Generation{
		RuntimeClosure: false,
		Runtime:        GenerationRuntimeStandard,
		Tests:          GenerationTestsAll,
		ToolsMode:      GenerationToolsAll,
		ToolsResolved:  []string{"checkcapabilities", "heavydeps", "logcheck", "profileassets"},
		Deploy:         []string{},
		CLI:            GenerationCLIMinimal,
		CLIUI:          GenerationCLIUIDirect,
	}
	if doc.Selection.Template == "minimal" || doc.Selection.Profile == "minimal" {
		return generation
	}
	generation.Deploy = []string{DeployHelm, DeployK8s}
	if hasBaseService(doc, "db") {
		generation.CLI = GenerationCLIFull
	}
	if doc.Selection.Template == "full" || doc.Selection.Profile == "full" {
		generation.Deploy = []string{DeployHelm, DeployK8s, DeployObservability}
		generation.CLI = GenerationCLIFull
	}
	return generation
}

func hasBaseService(doc Document, service string) bool {
	for _, capability := range doc.Capabilities {
		for _, value := range capability.BaseServices {
			if value == service || (service == "db" && value == "mysql") {
				return true
			}
		}
	}
	return false
}

func compositionSupportFromLegacy(support string) string {
	switch support {
	case "official":
		return CompositionSupportCertified
	case "experimental", "internal":
		return CompositionSupportExperimental
	default:
		return CompositionSupportExperimental
	}
}

// Write 计算 digest 后将 manifest 写入目标路径。
func Write(path string, doc Document) error {
	if err := ValidateComplete(doc); err != nil {
		return err
	}
	doc.Digest = ""
	digest, err := Digest(doc)
	if err != nil {
		return err
	}
	doc.Digest = digest
	b, err := CanonicalJSON(doc)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create manifest directory: %w", err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return fmt.Errorf("write manifest %s: %w", path, err)
	}
	return nil
}

func normalize(doc Document) Document {
	doc.UserOwned = nonNilClone(doc.UserOwned)
	doc.Selection.Capabilities = nonNilClone(doc.Selection.Capabilities)
	doc.Selection.Drivers = cloneSortedDriverMap(doc.Selection.Drivers)
	doc.Selection.Services = sortedClone(doc.Selection.Services)
	if doc.Generation != nil {
		generation := *doc.Generation
		generation.ToolsResolved = sortedClone(generation.ToolsResolved)
		generation.Deploy = sortedClone(generation.Deploy)
		doc.Generation = &generation
	}
	if doc.Composition != nil {
		composition := *doc.Composition
		composition.Requested = sortedClone(composition.Requested)
		composition.Resolved = sortedClone(composition.Resolved)
		composition.AutoAdded = sortedClone(composition.AutoAdded)
		composition.Drivers = cloneSortedDriverMap(composition.Drivers)
		composition.BaseServices = sortedClone(composition.BaseServices)
		doc.Composition = &composition
	}
	doc.Capabilities = nonNilClone(doc.Capabilities)
	for i := range doc.Capabilities {
		doc.Capabilities[i].Requires = sortedClone(doc.Capabilities[i].Requires)
		doc.Capabilities[i].SoftRequires = sortedClone(doc.Capabilities[i].SoftRequires)
		doc.Capabilities[i].Owns = sortedClone(doc.Capabilities[i].Owns)
		doc.Capabilities[i].Configs = sortedClone(doc.Capabilities[i].Configs)
		doc.Capabilities[i].Permissions = nonNilClone(doc.Capabilities[i].Permissions)
		doc.Capabilities[i].Migrations = sortedClone(doc.Capabilities[i].Migrations)
		doc.Capabilities[i].Drivers = sortedClone(doc.Capabilities[i].Drivers)
		doc.Capabilities[i].Assets = sortedClone(doc.Capabilities[i].Assets)
		doc.Capabilities[i].BaseServices = sortedClone(doc.Capabilities[i].BaseServices)
		doc.Capabilities[i].Permissions = nonNilClone(doc.Capabilities[i].Permissions)
	}
	doc.Copy = nonNilClone(doc.Copy)
	for i := range doc.Copy {
		doc.Copy[i].Include = sortedClone(doc.Copy[i].Include)
		doc.Copy[i].Exclude = sortedClone(doc.Copy[i].Exclude)
	}
	doc.Templates = nonNilClone(doc.Templates)
	for i := range doc.Templates {
		if doc.Templates[i].Data == nil {
			doc.Templates[i].Data = map[string]any{}
		}
	}
	doc.Merges = nonNilClone(doc.Merges)
	for i := range doc.Merges {
		doc.Merges[i].Sections = sortedClone(doc.Merges[i].Sections)
	}
	doc.Rewrites = nonNilClone(doc.Rewrites)
	for i := range doc.Rewrites {
		doc.Rewrites[i].Files = sortedClone(doc.Rewrites[i].Files)
	}
	doc.Assets = nonNilClone(doc.Assets)
	for i := range doc.Assets {
		doc.Assets[i].Include = sortedClone(doc.Assets[i].Include)
		doc.Assets[i].Exclude = sortedClone(doc.Assets[i].Exclude)
	}
	doc.Prune = nonNilClone(doc.Prune)
	doc.GeneratedFiles = sortedClone(doc.GeneratedFiles)
	if doc.GeneratedFileSHA256 == nil {
		doc.GeneratedFileSHA256 = map[string]string{}
	}
	doc.Report.Capabilities = nonNilClone(doc.Report.Capabilities)
	doc.Report.Migrations = sortedClone(doc.Report.Migrations)
	doc.Report.Tables = sortedClone(doc.Report.Tables)
	doc.Report.HeavyDeps = sortedClone(doc.Report.HeavyDeps)
	return doc
}

// normalizeLegacy mirrors the canonicalization used by historically written
// v2/v3/v4 manifests. It intentionally does not sort runtime_services.
func normalizeLegacy(doc legacyDocument) legacyDocument {
	doc.Selection.Capabilities = nonNilClone(doc.Selection.Capabilities)
	doc.Selection.Drivers = cloneSortedDriverMap(doc.Selection.Drivers)
	if doc.Generation != nil {
		generation := *doc.Generation
		generation.ToolsResolved = sortedClone(generation.ToolsResolved)
		generation.Deploy = sortedClone(generation.Deploy)
		doc.Generation = &generation
	}
	if doc.Composition != nil {
		composition := *doc.Composition
		composition.Requested = sortedClone(composition.Requested)
		composition.Resolved = sortedClone(composition.Resolved)
		composition.AutoAdded = sortedClone(composition.AutoAdded)
		composition.Drivers = cloneSortedDriverMap(composition.Drivers)
		doc.Composition = &composition
	}
	doc.Capabilities = nonNilClone(doc.Capabilities)
	for i := range doc.Capabilities {
		doc.Capabilities[i].Requires = sortedClone(doc.Capabilities[i].Requires)
		doc.Capabilities[i].SoftRequires = sortedClone(doc.Capabilities[i].SoftRequires)
		doc.Capabilities[i].Owns = sortedClone(doc.Capabilities[i].Owns)
		doc.Capabilities[i].Configs = sortedClone(doc.Capabilities[i].Configs)
		doc.Capabilities[i].Permissions = nonNilClone(doc.Capabilities[i].Permissions)
		doc.Capabilities[i].Migrations = sortedClone(doc.Capabilities[i].Migrations)
		doc.Capabilities[i].Drivers = sortedClone(doc.Capabilities[i].Drivers)
		doc.Capabilities[i].Assets = sortedClone(doc.Capabilities[i].Assets)
		doc.Capabilities[i].RuntimeServices = nonNilClone(doc.Capabilities[i].RuntimeServices)
	}
	doc.Copy = nonNilClone(doc.Copy)
	for i := range doc.Copy {
		doc.Copy[i].Include = sortedClone(doc.Copy[i].Include)
		doc.Copy[i].Exclude = sortedClone(doc.Copy[i].Exclude)
	}
	doc.Templates = nonNilClone(doc.Templates)
	for i := range doc.Templates {
		if doc.Templates[i].Data == nil {
			doc.Templates[i].Data = map[string]any{}
		}
	}
	doc.Merges = nonNilClone(doc.Merges)
	for i := range doc.Merges {
		doc.Merges[i].Sections = sortedClone(doc.Merges[i].Sections)
	}
	doc.Rewrites = nonNilClone(doc.Rewrites)
	for i := range doc.Rewrites {
		doc.Rewrites[i].Files = sortedClone(doc.Rewrites[i].Files)
	}
	doc.Assets = nonNilClone(doc.Assets)
	for i := range doc.Assets {
		doc.Assets[i].Include = sortedClone(doc.Assets[i].Include)
		doc.Assets[i].Exclude = sortedClone(doc.Assets[i].Exclude)
	}
	doc.Prune = nonNilClone(doc.Prune)
	doc.GeneratedFiles = sortedClone(doc.GeneratedFiles)
	if doc.GeneratedFileSHA256 == nil {
		doc.GeneratedFileSHA256 = map[string]string{}
	}
	doc.Report.Capabilities = nonNilClone(doc.Report.Capabilities)
	doc.Report.Migrations = sortedClone(doc.Report.Migrations)
	doc.Report.Tables = sortedClone(doc.Report.Tables)
	doc.Report.HeavyDeps = sortedClone(doc.Report.HeavyDeps)
	return doc
}

func cloneDriverMap(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for name, values := range in {
		out[name] = nonNilClone(values)
	}
	return out
}

func cloneSortedDriverMap(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for name, values := range in {
		out[name] = slices.Sorted(slices.Values(values))
	}
	return out
}

func nonNilClone[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return slices.Clone(values)
}

func sortedClone(values []string) []string {
	if values == nil {
		return []string{}
	}
	out := slices.Clone(values)
	sort.Strings(out)
	return out
}
