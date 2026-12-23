package manifest

// Schema versions understood by the generator. New manifests always use the
// current version; the legacy version is read-only and exists for upgrades.
const (
	LegacySchemaVersion = 2
	// SchemaVersionV3 and SchemaVersionV4 are read-only historical schemas.
	SchemaVersionV3 = 3
	SchemaVersionV4 = 4
	// PreviousSchemaVersion is retained for callers that name schema v3 directly.
	PreviousSchemaVersion = SchemaVersionV3
	CurrentSchemaVersion  = 5
)

// Generation modes persisted in v4 manifests.
const (
	GenerationTestsSelected = "selected"
	GenerationTestsAll      = "all"
	GenerationTestsNone     = "none"

	GenerationToolsAuto = "auto"
	GenerationToolsAll  = "all"
	GenerationToolsNone = "none"

	GenerationCLIMinimal = "minimal"
	GenerationCLIFull    = "full"

	GenerationCLIUIDirect = "direct"
	GenerationCLIUIBoth   = "both"

	GenerationRuntimeLean     = "lean"
	GenerationRuntimeStandard = "standard"

	DeployCompose       = "compose"
	DeployK8s           = "k8s"
	DeployHelm          = "helm"
	DeployObservability = "observability"
)

// TemplateContractVersion is the official template contract implemented by this generator.
const TemplateContractVersion = "v0.1"

// CompositionContractVersion is the capability composition contract persisted
// in schema v5 manifests.
const CompositionContractVersion = "v0.2"

// LegacyCompositionContractVersion is the contract persisted by schema v3/v4
// manifests; it is mapped to the current contract when read.
const LegacyCompositionContractVersion = "v0.1"

// Composition validity and support values mirror internal/contract's
// composition dimensions without making the manifest package depend on it.
const (
	CompositionValidityValid   = "valid"
	CompositionValidityInvalid = "invalid"

	CompositionSupportCertified    = "certified"
	CompositionSupportValidated    = "validated"
	CompositionSupportExperimental = "experimental"
)

// Document 是生成器使用的完整 JSON manifest。
type Document struct {
	SchemaVersion       int               `json:"schema_version"`
	UserOwned           []string          `json:"user_owned,omitempty"`
	Framework           Framework         `json:"framework"`
	Selection           Selection         `json:"selection"`
	Composition         *Composition      `json:"composition,omitempty"`
	Generation          *Generation       `json:"generation,omitempty"`
	Capabilities        []Capability      `json:"capabilities"`
	Copy                []CopyAction      `json:"copy"`
	Templates           []TemplateAction  `json:"templates"`
	Merges              []MergeAction     `json:"merges"`
	Rewrites            []RewriteAction   `json:"rewrites"`
	Assets              []AssetAction     `json:"assets"`
	Prune               []PruneRule       `json:"prune"`
	Report              ReportSpec        `json:"report"`
	GeneratedFiles      []string          `json:"generated_files"`
	GeneratedFileSHA256 map[string]string `json:"generated_file_sha256"`
	Digest              string            `json:"digest"`
}

// Generation is the persisted generation policy for v4 manifests.
type Generation struct {
	RuntimeClosure bool `json:"runtime_closure"`
	// Runtime selects the generated kernel runtime: standard keeps the
	// scheduler, outbound HTTP client, error reporter and Prometheus metrics;
	// lean omits all four. Empty means standard (schema v4 compatibility).
	Runtime       string   `json:"runtime,omitempty"`
	Tests         string   `json:"tests"`
	ToolsMode     string   `json:"tools_mode"`
	ToolsResolved []string `json:"tools_resolved"`
	Deploy        []string `json:"deploy"`
	CLI           string   `json:"cli"`
	CLIUI         string   `json:"cli_ui"`
}

type Framework struct {
	Module  string `json:"module"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Dirty   bool   `json:"dirty"`
}

type Selection struct {
	Shape           string              `json:"shape"`
	Template        string              `json:"template"`
	TemplateVersion string              `json:"template_version"`
	Profile         string              `json:"profile"`
	Support         string              `json:"support"`
	Capabilities    []string            `json:"capabilities"`
	Drivers         map[string][]string `json:"drivers"`
	Services        []string            `json:"services"`
}

// Composition is the persisted result of capability resolution. It is the
// fact source for upgrades and diagnostics; schema v2 manifests are upgraded
// in memory when loaded and carry a synthesized composition.
type Composition struct {
	ContractVersion string              `json:"contract_version"`
	Requested       []string            `json:"requested"`
	Resolved        []string            `json:"resolved"`
	AutoAdded       []string            `json:"auto_added"`
	Drivers         map[string][]string `json:"drivers"`
	BaseServices    []string            `json:"base_services"`
	Validity        string              `json:"validity"`
	Support         string              `json:"support"`
}

type Capability struct {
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
	BaseServices            []string     `json:"base_services"`
}

type CopyAction struct {
	Source      string   `json:"source"`
	Destination string   `json:"destination"`
	Optional    bool     `json:"optional"`
	Include     []string `json:"include"`
	Exclude     []string `json:"exclude"`
}

type Permission struct {
	Name     string `json:"name"`
	Resource string `json:"resource"`
	Action   string `json:"action"`
}

type TemplateAction struct {
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Kind        string `json:"kind"`
	// Data is a JSON object passed to the template. Templates use both scalar
	// values and structured collections, so the manifest keeps the payload
	// deliberately template-oriented instead of restricting it to strings.
	Data any `json:"data"`
}

type MergeAction struct {
	Source      string   `json:"source"`
	Destination string   `json:"destination"`
	Strategy    string   `json:"strategy"`
	Sections    []string `json:"sections"`
	DropKeys    []string `json:"drop_keys,omitempty"`
}

type RewriteAction struct {
	Kind  string   `json:"kind"`
	From  string   `json:"from"`
	To    string   `json:"to"`
	Files []string `json:"files"`
}

type AssetAction struct {
	Source      string   `json:"source"`
	Destination string   `json:"destination"`
	Include     []string `json:"include"`
	Exclude     []string `json:"exclude"`
}

type PruneRule struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type ReportSpec struct {
	Name         string   `json:"name"`
	Capabilities []string `json:"capabilities"`
	Routes       int      `json:"routes"`
	Migrations   []string `json:"migrations"`
	Tables       []string `json:"tables"`
	HeavyDeps    []string `json:"heavy_deps"`
}
