// Package frameworkmanifest 将 Jimu 框架内部的能力事实导出成生成器 manifest。
// 这是生成器中唯一允许直接读取能力、profile、contract 和资产注册表的适配层。
package frameworkmanifest

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"jimu/internal/buildinfo"
	"jimu/internal/capability"
	capmeta "jimu/internal/capmeta"
	catalog "jimu/internal/catalogmeta"
	contract "jimu/internal/contract/metadata"
	profilemeta "jimu/internal/profiles/meta"
	"jimu/tools/generator/manifest"
)

type Request struct {
	Root string
	// Template is the legacy preset selector name kept for internal callers.
	Template string
	// Preset is the official preset name (--preset; --profile is a hidden alias).
	Preset  string
	Profile string
	With    string
	Shape   string
	Module  string
	// Services and DB carry explicit base service selections (Task 4 wires flags).
	Services string
	DB       string
	// DBDriver 选择编译进项目的数据库驱动（mysql 默认，postgres 可选）。
	DBDriver  string
	Framework *manifest.Framework
	Tests     string
	Tools     string
	Deploy    string
	CLIUI     string
	Runtime   string
	// Drivers 保留既有项目的驱动选择；未列出的能力由默认驱动规则补齐。
	Drivers    map[string][]string
	Generation *manifest.Generation
}

type selection struct {
	shape        string
	preset       string
	template     string
	profile      string
	support      string
	dbDriver     string
	dbDialect    string
	services     []string
	baseServices map[contract.BaseService]bool
	requested    []string
	autoAdded    []string
	declared     []string
	known        []string
	copy         []string
	roots        []string
	migration    []string
	domain       []string
	drivers      map[string][]string
	ungated      map[string]bool
	assemblies   []profilemeta.Capability
	generation   manifest.Generation
}

// Resolution 是 `jimu new --dry-run` 与后续 manifest composition（P0-3）共用的解析摘要。
type Resolution struct {
	Requested    []string            `json:"requested"`
	Resolved     []string            `json:"resolved"`
	AutoAdded    []string            `json:"auto_added"`
	Drivers      map[string][]string `json:"drivers"`
	Services     []string            `json:"services"`
	BaseServices []string            `json:"base_services"`
	DBDialect    string              `json:"db_dialect"`
	Migrations   []string            `json:"migrations"`
	Validity     string              `json:"validity"`
	Support      string              `json:"support"`
}

// Export 根据框架当前事实生成一份可校验、可复现的 manifest。
func Export(req Request) (manifest.Document, error) {
	doc, _, err := ExportDetailed(req)
	return doc, err
}

// ExportDetailed 与 Export 相同，但额外返回本次解析的 requested/resolved/auto-added 等摘要。
func ExportDetailed(req Request) (manifest.Document, Resolution, error) {
	root, err := filepath.Abs(req.Root)
	if err != nil {
		return manifest.Document{}, Resolution{}, fmt.Errorf("resolve framework root: %w", err)
	}
	if req.Module == "" {
		return manifest.Document{}, Resolution{}, fmt.Errorf("module is required")
	}
	if req.Preset != "" && req.Template != "" {
		return manifest.Document{}, Resolution{}, fmt.Errorf("preset selection cannot be specified more than once")
	}
	presetName := req.Preset
	if presetName == "" {
		presetName = req.Template
	}
	if presetName != "" && req.Profile != "" {
		return manifest.Document{}, Resolution{}, fmt.Errorf("preset selection cannot be combined with another selector")
	}
	if presetName == "" && req.Profile == "" && req.With == "" && req.Services == "" {
		presetName = "minimal"
	}
	var doc manifest.Document
	var selected selection
	if presetName != "" {
		var preset Preset
		preset, err = LookupPreset(presetName)
		if err == nil {
			selected, err = resolvePresetSelection(root, preset, req)
		}
	} else {
		selected, err = resolveSelection(root, req)
	}
	if err != nil {
		return manifest.Document{}, Resolution{}, err
	}
	services, err := resolveServices(selected, req)
	if err != nil {
		return manifest.Document{}, Resolution{}, err
	}
	selected.services = services.Explicit
	selected.baseServices = services.Base
	selected.dbDialect = services.DBDialect
	selected.dbDriver = services.DBDialect
	applyDBDriverToSearch(&selected)
	if presetName != "" || req.Profile == "" {
		applySupportMatch(&selected)
	}
	if req.Generation != nil {
		selected.generation = *req.Generation
	} else {
		generationProfile := selected.preset
		if generationProfile == "" {
			generationProfile = selected.profile
		}
		if generationProfile == "" && req.With == "" {
			// Services-only requests use shape "app" but inherit minimal
			// generation defaults (no deploy components, lean runtime).
			generationProfile = "minimal"
		}
		var deploy []string
		if req.Deploy != "" {
			deploy, err = ParseDeploy(req.Deploy)
			if err != nil {
				return manifest.Document{}, Resolution{}, err
			}
		}
		selected.generation, err = ResolveGeneration(generationProfile, req.With, selected.declared, GenerationRequest{
			Tests:   req.Tests,
			Tools:   req.Tools,
			Deploy:  deploy,
			CLIUI:   req.CLIUI,
			Runtime: req.Runtime,
		})
		if err != nil {
			return manifest.Document{}, Resolution{}, err
		}
	}
	doc, err = buildDocument(root, req.Module, selected, req.Framework)
	if err != nil {
		return manifest.Document{}, Resolution{}, err
	}
	digest, err := manifest.Digest(doc)
	if err != nil {
		return manifest.Document{}, Resolution{}, err
	}
	doc.Digest = digest
	return doc, resolutionFor(doc, selected), nil
}

// applyDBDriverToSearch 让 search 的方言跟随数据库驱动，避免 --db=postgres 项目
// 编入 MySQL FULLTEXT 实现，或反之。
func applyDBDriverToSearch(selected *selection) {
	if !slices.Contains(selected.declared, "search") {
		return
	}
	if selected.drivers == nil {
		selected.drivers = map[string][]string{}
	}
	selected.drivers["search"] = []string{selected.dbDriver}
}

// normalizeDBDriver 归一化 --db 取值：空值等价 mysql（与 config 默认一致）。
func normalizeDBDriver(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "mysql", "mariadb":
		return "mysql", nil
	case "postgres", "postgresql":
		return "postgres", nil
	default:
		return "", fmt.Errorf("unsupported --db %q: must be mysql or postgres", value)
	}
}

func resolutionFor(doc manifest.Document, selected selection) Resolution {
	requested := slices.Clone(doc.Selection.Capabilities)
	if selected.requested != nil {
		requested = slices.Clone(selected.requested)
	}
	support := doc.Selection.Support
	if doc.Composition != nil {
		support = doc.Composition.Support
	}
	baseServices := make([]string, 0)
	for service := range effectiveBaseServices(selected) {
		baseServices = append(baseServices, string(service))
	}
	slices.Sort(baseServices)
	explicit := slices.Clone(selected.services)
	if explicit == nil {
		explicit = []string{}
	}
	dialect := selected.dbDialect
	if dialect == "" {
		dialect = selected.dbDriver
	}
	if dialect == "" {
		dialect = "mysql"
	}
	return Resolution{
		Requested:    requested,
		Resolved:     slices.Clone(doc.Selection.Capabilities),
		AutoAdded:    slices.Clone(selected.autoAdded),
		Drivers:      cloneDrivers(doc.Selection.Drivers),
		Services:     explicit,
		BaseServices: baseServices,
		DBDialect:    dialect,
		Migrations:   slices.Clone(doc.Report.Migrations),
		Validity:     string(contract.ValidityValid),
		Support:      support,
	}
}

// ExportForAdd 在原有声明集上增加一个或多个能力（同一批次只校验一次装配集）。
// 硬依赖必须已存在或已写在同一批次里：add 不自动补闭包，避免静默改变用户选择。
func ExportForAdd(root string, previous manifest.Document, names []string, driver string, force bool, framework *manifest.Framework) (manifest.Document, error) {
	if err := manifest.Validate(previous); err != nil {
		return manifest.Document{}, fmt.Errorf("validate previous manifest: %w", err)
	}
	// 旧模板已退役，其渲染路径不存在，无法在其产物上增量。
	// 预设项目（minimal/auth/full）是允许扩展的：它们只是能力集的起点。
	switch previous.Selection.Template {
	case "basic-api", "auth-api":
		return manifest.Document{}, fmt.Errorf(
			"template %q is retired and cannot be extended; regenerate with --profile=minimal|auth|full or --with",
			previous.Selection.Template,
		)
	}
	added := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name != "" && !slices.Contains(added, name) {
			added = append(added, name)
		}
	}
	if len(added) == 0 {
		return manifest.Document{}, fmt.Errorf("capability name must not be empty")
	}
	if driver != "" && len(added) > 1 {
		return manifest.Document{}, fmt.Errorf("--driver needs exactly one capability, got %d", len(added))
	}
	for _, capability := range previous.Capabilities {
		if !capability.MigrationOnly || force || !slices.Contains(added, capability.Name) {
			continue
		}
		return manifest.Document{}, fmt.Errorf("capability %q is already present only as a migration carry; pass --force to promote it to a full declared capability", capability.Name)
	}
	if !force {
		for _, name := range added {
			if contains(previous.Selection.Capabilities, name) {
				return manifest.Document{}, fmt.Errorf("capability %q is already present as a declared capability (already selected)", name)
			}
		}
	}
	selected := slices.Clone(previous.Selection.Capabilities)
	for _, name := range added {
		if !contains(selected, name) {
			selected = append(selected, name)
		}
	}
	all, _ := allDescriptors()
	// add 的产品规则是不自动补依赖：新增能力的硬依赖必须已在现有装配集或本批次里。
	// 批次是用户显式写全的集合，不是 resolver 自动补的闭包。
	for _, name := range added {
		for _, descriptor := range all {
			if descriptor.Name != name {
				continue
			}
			for _, required := range descriptor.Requires {
				if contains(selected, required) {
					continue
				}
				batch := slices.Clone(added)
				if !slices.Contains(batch, required) {
					batch = append(batch, required)
				}
				return manifest.Document{}, fmt.Errorf(
					"capability %q requires %q; add it first (add the dependency first: jimu capability add %s)",
					name, required, strings.Join(batch, ","))
			}
		}
	}
	drivers := cloneDrivers(previous.Composition.Drivers)
	if driver != "" {
		name := added[0]
		var descriptor contract.Descriptor
		found := false
		for _, candidate := range all {
			if candidate.Name == name {
				descriptor = candidate
				found = true
				break
			}
		}
		if !found {
			return manifest.Document{}, fmt.Errorf("unknown capability %q", name)
		}
		if len(descriptor.Drivers) == 0 {
			return manifest.Document{}, fmt.Errorf("capability %q has no drivers", name)
		}
		if !slices.Contains(descriptor.Drivers, driver) {
			return manifest.Document{}, fmt.Errorf("unknown driver %q for capability %q (available: %s)",
				driver, name, strings.Join(descriptor.Drivers, ", "))
		}
		drivers[name] = []string{driver}
	}
	composed := capability.Compose(all, capability.ComposeRequest{
		Capabilities:   selected,
		Drivers:        drivers,
		DefaultDrivers: true,
		// 已生成项目的装配集必须是闭包；严格模式阻止 resolver 自动补依赖。
		RequireResolvedSelection: true,
		Support:                  contract.SupportExperimental,
	})
	if err := composed.Err(); err != nil {
		return manifest.Document{}, fmt.Errorf("capability %q cannot be added: %w", strings.Join(added, ","), err)
	}
	// Rebuild from the requested baseline so capabilities auto-added by an
	// earlier resolution stay auto-added instead of becoming requested.
	requested := slices.Clone(previous.Composition.Requested)
	for _, name := range added {
		if !contains(requested, name) {
			requested = append(requested, name)
		}
	}
	with := strings.Join(requested, ",")
	module := previous.Framework.Module
	for _, rewrite := range previous.Rewrites {
		if rewrite.Kind == "module" && rewrite.To != "" {
			module = rewrite.To
			break
		}
	}
	profile := ""
	if force && len(added) == 1 && contains(previous.Selection.Capabilities, added[0]) {
		// Rebuilding an existing profile selection must preserve its profile identity;
		// otherwise an idempotent --force run would rewrite only metadata.
		profile = previous.Selection.Profile
	}
	resolvedNames := make([]string, 0, len(composed.Resolved))
	for _, descriptor := range composed.Resolved {
		resolvedNames = append(resolvedNames, descriptor.Name)
	}
	runtime := previous.Generation.Runtime
	if runtime == manifest.GenerationRuntimeLean && len(resolvedNames) > 0 {
		runtime = manifest.GenerationRuntimeStandard
	}
	generation, err := ResolveGeneration(profile, with, resolvedNames, GenerationRequest{
		Tests:   previous.Generation.Tests,
		Tools:   previous.Generation.ToolsMode,
		Deploy:  slices.Clone(previous.Generation.Deploy),
		CLI:     previous.Generation.CLI,
		CLIUI:   previous.Generation.CLIUI,
		Runtime: runtime,
	})
	if err != nil {
		return manifest.Document{}, err
	}
	services := strings.Join(previous.Selection.Services, ",")
	if profile != "" {
		return Export(Request{
			Root: root, Profile: profile, Services: services, Module: module, Drivers: composed.Drivers,
			Generation: &generation, Framework: framework,
		})
	}
	return Export(Request{
		Root: root, Profile: profile, With: with, Services: services, Shape: previous.Selection.Shape, Module: module, Drivers: composed.Drivers,
		Generation: &generation, Framework: framework,
	})
}

func buildDocument(root, module string, selected selection, frameworkOverride *manifest.Framework) (manifest.Document, error) {
	pruneReason := "test-import"
	if catalogCoversAll(selected) {
		pruneReason = "catalog-complete"
	}
	framework, err := frameworkProvenance(root, frameworkOverride)
	if err != nil {
		return manifest.Document{}, err
	}
	copyActionsValue, err := copyActions(root, selected)
	if err != nil {
		return manifest.Document{}, err
	}
	generatedFilesValue, err := generatedFiles(root, selected)
	if err != nil {
		return manifest.Document{}, err
	}
	templatesValue, err := templateActions(root, module, selected)
	if err != nil {
		return manifest.Document{}, err
	}
	doc := manifest.Document{
		SchemaVersion: manifest.CurrentSchemaVersion,
		UserOwned:     []string{"internal/business/"},
		Framework:     framework,
		Selection: manifest.Selection{
			Shape: selected.shape, Template: selected.template, TemplateVersion: templateVersion(selected.template),
			Profile: selected.profile, Support: selected.support,
			Capabilities: slices.Clone(selected.declared), Drivers: cloneDrivers(selected.drivers),
			Services: nonNilStrings(selected.services),
		},
		Composition:    compositionFor(selected),
		Generation:     generationFor(selected),
		Capabilities:   capabilityFacts(root, selected),
		Copy:           copyActionsValue,
		Templates:      templatesValue,
		Merges:         mergeActions(root, selected),
		Rewrites:       rewriteActions(root, module, selected),
		Assets:         assetActions(root, selected),
		Prune:          []manifest.PruneRule{{Kind: "test-import", Path: "**/*_test.go", Reason: pruneReason}},
		GeneratedFiles: generatedFilesValue,
	}
	routes, err := routeCount(root, selected.assemblies)
	if err != nil {
		return manifest.Document{}, err
	}
	doc.Report = reportSpec(root, selected, routes)
	if err := manifest.Validate(doc); err != nil {
		return manifest.Document{}, err
	}
	return doc, nil
}

func generationFor(selected selection) *manifest.Generation {
	generation := selected.generation
	generation.ToolsResolved = append([]string(nil), generation.ToolsResolved...)
	generation.Deploy = append([]string(nil), generation.Deploy...)
	return &generation
}

func compositionFor(selected selection) *manifest.Composition {
	requested := selected.requested
	if requested == nil {
		requested = selected.declared
	}
	return &manifest.Composition{
		ContractVersion: manifest.CompositionContractVersion,
		Requested:       sortedStrings(requested),
		Resolved:        sortedStrings(selected.declared),
		AutoAdded:       sortedStrings(selected.autoAdded),
		Drivers:         cloneDrivers(selected.drivers),
		BaseServices:    sortedBaseServices(effectiveBaseServices(selected)),
		Validity:        manifest.CompositionValidityValid,
		Support:         compositionSupport(selected.support),
	}
}

func compositionSupport(legacy string) string {
	switch legacy {
	case "official":
		return manifest.CompositionSupportCertified
	case "validated":
		return manifest.CompositionSupportValidated
	default:
		return manifest.CompositionSupportExperimental
	}
}

func catalogCoversAll(selected selection) bool {
	chosen := make(map[string]bool, len(selected.declared)+len(selected.migration))
	for _, name := range selected.declared {
		chosen[name] = true
	}
	for _, name := range selected.migration {
		chosen[name] = true
	}
	for _, descriptor := range catalog.All() {
		if !chosen[descriptor.Name] {
			return false
		}
	}
	return true
}

// frameworkProvenance resolves Git metadata through the CLI so normal clones and linked worktrees behave identically.
func frameworkProvenance(root string, override *manifest.Framework) (manifest.Framework, error) {
	if override != nil {
		return *override, nil
	}
	commit, err := gitOutput(root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return manifest.Framework{}, fmt.Errorf("resolve framework commit: %w", err)
	}
	if commit == "" {
		return manifest.Framework{}, fmt.Errorf("resolve framework commit: git returned an empty commit")
	}
	status, err := gitOutput(root, "status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return manifest.Framework{}, fmt.Errorf("read framework worktree status: %w", err)
	}
	dirty := strings.TrimSpace(status) != "" || buildinfo.Version == "dev" || strings.Contains(buildinfo.Version, "-dev")
	return manifest.Framework{
		Module: "jimu", Version: buildinfo.Version, Commit: commit, Dirty: dirty,
	}, nil
}

func gitOutput(root string, args ...string) (string, error) {
	commandArgs := append([]string{"-C", root}, args...)
	output, err := exec.CommandContext(context.Background(), "git", commandArgs...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(commandArgs, " "), err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func templateVersion(template string) string {
	if template == "" {
		return ""
	}
	return manifest.TemplateContractVersion
}

func capabilityFacts(root string, selected selection) []manifest.Capability {
	all, _ := allDescriptors()
	selectedNames := make(map[string]bool, len(selected.copy))
	for _, name := range selected.copy {
		selectedNames[name] = true
	}
	for _, name := range selected.declared {
		selectedNames[name] = true
	}
	var out []manifest.Capability
	for _, descriptor := range all {
		if !selectedNames[descriptor.Name] {
			continue
		}
		fact := manifest.Capability{
			Name:                    descriptor.Name,
			Requires:                slices.Clone(descriptor.Requires),
			SoftRequires:            slices.Clone(descriptor.SoftRequires),
			MigrationOnly:           contains(selected.migration, descriptor.Name),
			DomainOnly:              contains(selected.domain, descriptor.Name),
			Owns:                    slices.Clone(descriptor.Owns),
			Mount:                   string(descriptor.Normalized()),
			Drivers:                 slices.Clone(descriptor.Drivers),
			Assets:                  slices.Clone(descriptor.Assets),
			ProtectedHTTPMiddleware: string(descriptor.ProtectedHTTPMiddleware),
			MigrationSchemaDeps:     append([]string{}, descriptor.MigrationSchemaDeps...),
			BaseServices:            sortedBaseServices(sliceToBaseServiceSet(descriptorBaseServices(descriptor, selected.drivers[descriptor.Name]))),
		}
		for _, config := range descriptor.Configs {
			fact.Configs = append(fact.Configs, config.Section)
		}
		for _, permission := range descriptor.Permissions {
			fact.Permissions = append(fact.Permissions, manifest.Permission{Name: permission.Name, Resource: permission.Resource, Action: permission.Action})
		}
		fact.Migrations = migrationFiles(descriptor.Name, descriptor.Migrations)
		out = append(out, fact)
	}
	_ = root
	return out
}

func sliceToBaseServiceSet(services []contract.BaseService) map[contract.BaseService]bool {
	out := make(map[contract.BaseService]bool, len(services))
	for _, service := range services {
		out[service] = true
	}
	return out
}

func sortedBaseServices(services map[contract.BaseService]bool) []string {
	out := make([]string, 0, len(services))
	for service, enabled := range services {
		if !enabled {
			continue
		}
		out = append(out, string(service))
	}
	slices.Sort(out)
	return out
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return slices.Clone(values)
}

// descriptorBaseServices 合并能力自身与所选驱动规格声明的基础服务。
// 生成项目的 preflight 与 jimu check 都读取这份派生事实。
func descriptorBaseServices(descriptor contract.Descriptor, drivers []string) []contract.BaseService {
	seen := make(map[contract.BaseService]bool, len(descriptor.BaseServices))
	var out []contract.BaseService
	appendService := func(service contract.BaseService) {
		if seen[service] {
			return
		}
		seen[service] = true
		out = append(out, service)
	}
	for _, service := range descriptor.BaseServices {
		appendService(service)
	}
	for _, driver := range drivers {
		for _, spec := range descriptor.DriverSpecs {
			if spec.Name != driver {
				continue
			}
			for _, service := range spec.BaseServices {
				appendService(service)
			}
		}
	}
	slices.Sort(out)
	return out
}

func reportSpec(root string, selected selection, routes int) manifest.ReportSpec {
	spec := manifest.ReportSpec{Name: selected.shape, Capabilities: assemblyNames(selected.assemblies), Routes: routes}
	all, _ := allDescriptors()
	byName := make(map[string]contract.Descriptor, len(all))
	for _, descriptor := range all {
		byName[descriptor.Name] = descriptor
	}
	for _, name := range append(slices.Clone(selected.declared), selected.migration...) {
		descriptor, ok := byName[name]
		if !ok {
			continue
		}
		spec.Migrations = append(spec.Migrations, migrationFiles(name, descriptor.Migrations)...)
		spec.Tables = append(spec.Tables, descriptor.Owns...)
	}
	spec.Migrations = uniqueSorted(spec.Migrations)
	spec.Tables = uniqueSorted(spec.Tables)
	_ = root
	return spec
}

func assemblyNames(values []profilemeta.Capability) []string {
	names := make([]string, 0, len(values))
	for _, value := range values {
		names = append(names, value.Descriptor.Name)
	}
	return names
}

func routeCount(_ string, caps []profilemeta.Capability) (int, error) {
	seen := make(map[string]bool, len(caps))
	total := 0
	for _, capability := range caps {
		total += capmeta.RouteCount(capability.Descriptor.Name, seen)
		seen[capability.Descriptor.Name] = true
	}
	return total, nil
}

func cloneDrivers(drivers map[string][]string) map[string][]string {
	out := make(map[string][]string, len(drivers))
	for name, selected := range drivers {
		out[name] = slices.Clone(selected)
	}
	return out
}

func contains(values []string, want string) bool {
	return slices.Contains(values, want)
}
