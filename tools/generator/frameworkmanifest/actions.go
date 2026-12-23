package frameworkmanifest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	catalog "jimu/internal/catalogmeta"
	"jimu/internal/config"
	contract "jimu/internal/contract/metadata"
	"jimu/tools/generator/manifest"
	"jimu/tools/internal/cataloggen"

	"golang.org/x/tools/go/packages"
)

var kernelDirs = []string{
	"internal/platform",
	"internal/app",
	"internal/assembly",
	"internal/capability",
	"internal/contract",
	"internal/config",
	"internal/shared",
	"internal/e2e",
	"conf",
	"cmd/server",
}

var kernelFiles = []string{
	"internal/profiles/profiles.go",
	"internal/profiles/seed_db.go",
	".golangci.yml",
	".gitignore",
}

var toolSources = map[string]string{
	"profileassets":     "tools/internal/profileassets",
	"heavydeps":         "tools/internal/heavydeps",
	"checkcapabilities": "tools/checkcapabilities",
	"logcheck":          "tools/logcheck",
}

var kernelExcludes = []string{
	"internal/assembly/portflow.go",
	"internal/assembly/portflow_test.go",
	"internal/assembly/portflow_probe_test.go",
	"internal/assembly/wirefor_test.go",
	"internal/assembly/extension_test.go",
	"internal/capability/aliases.go",
	"internal/capability/compose.go",
	"internal/capability/compose_test.go",
	"internal/capability/composition_test.go",
	"internal/capability/diagnostic.go",
}

func copyActions(root string, selected selection) ([]manifest.CopyAction, error) {
	actions := make([]manifest.CopyAction, 0, len(kernelDirs)+len(kernelFiles)+len(selected.copy)+len(selected.generation.ToolsResolved)+len(selected.migration)+len(selected.domain))
	kernelActions, err := kernelCopyActions(root, selected)
	if err != nil {
		return nil, err
	}
	actions = append(actions, kernelActions...)
	descriptors, _ := allDescriptors()
	byName := descriptorByName(descriptors)
	for _, name := range selected.copy {
		if contains(selected.migration, name) || contains(selected.domain, name) {
			continue
		}
		exclude := []string{}
		if descriptor, ok := byName[name]; ok {
			chosen := selected.drivers[name]
			for _, driver := range descriptor.Drivers {
				if !contains(chosen, driver) {
					exclude = append(exclude, driver)
				}
			}
		}
		if selected.dbDriver != "postgres" && directoryExists(root, filepath.ToSlash(filepath.Join("internal/capabilities", name, "migrations", "postgres"))) {
			exclude = append(exclude, "migrations/postgres")
		}
		if selected.dbDriver != "mysql" && directoryExists(root, filepath.ToSlash(filepath.Join("internal/capabilities", name, "migrations", "mysql"))) {
			exclude = append(exclude, "migrations/mysql")
		}
		actions = append(actions, manifest.CopyAction{
			Source:      filepath.ToSlash(filepath.Join("internal/capabilities", name)),
			Destination: filepath.ToSlash(filepath.Join("internal/capabilities", name)),
			Include:     []string{},
			Exclude:     sortedStrings(exclude),
		})
	}
	for _, name := range selected.migration {
		base := filepath.ToSlash(filepath.Join("internal/capabilities", name))
		// 迁移按方言分子目录：只复制选中的驱动方言，避免另一方言的 SQL 进入产物。
		exclude := []string{}
		if selected.dbDriver != "postgres" {
			exclude = append(exclude, "postgres")
		}
		if selected.dbDriver != "mysql" {
			exclude = append(exclude, "mysql")
		}
		actions = append(actions, manifest.CopyAction{Source: base + "/migrations", Destination: base + "/migrations", Include: []string{}, Exclude: exclude})
		if directoryExists(root, filepath.FromSlash(base+"/domain")) {
			actions = append(actions, manifest.CopyAction{Source: base + "/domain", Destination: base + "/domain", Include: []string{}, Exclude: []string{}})
		}
	}
	for _, name := range selected.domain {
		base := filepath.ToSlash(filepath.Join("internal/capabilities", name, "domain"))
		actions = append(actions, manifest.CopyAction{Source: base, Destination: base, Include: []string{}, Exclude: []string{}})
	}
	for _, tool := range copiedTools(selected.generation.ToolsResolved) {
		source, ok := toolSources[tool]
		if !ok {
			return nil, fmt.Errorf("unknown generated tool %q", tool)
		}
		actions = append(actions, manifest.CopyAction{Source: source, Destination: source, Include: []string{}, Exclude: []string{"*_test.go"}})
	}
	return actions, nil
}

func kernelExcludesFor(root string) []string {
	var out []string
	for _, value := range kernelExcludes {
		if value == root || strings.HasPrefix(value, root+"/") {
			out = append(out, strings.TrimPrefix(value, root+"/"))
		}
	}
	return sortedStrings(out)
}

func templateActions(root, module string, selected selection) ([]manifest.TemplateAction, error) {
	shapeData := map[string]any{
		"Shape":        selected.shape,
		"Capabilities": shapeCapabilities(selected),
	}
	if services := sortedBaseServices(effectiveBaseServices(selected)); len(services) > 0 {
		shapeData["BaseServices"] = services
	}
	hasCompose := HasDeploy(selected.generation.Deploy, manifest.DeployCompose)
	hasObservability := HasDeploy(selected.generation.Deploy, manifest.DeployObservability)
	hasDockerfile := hasCompose ||
		HasDeploy(selected.generation.Deploy, manifest.DeployK8s) ||
		HasDeploy(selected.generation.Deploy, manifest.DeployHelm)
	buildData := renderData(module, selected)
	catalogData := catalogTemplateData(selected)
	catalogEntries := catalogRenderEntries(catalogData)
	entriesContent, err := cataloggen.RenderEntriesFile(catalogEntries, selected.drivers)
	if err != nil {
		return nil, err
	}
	migrationCapabilities := cataloggen.MigrationCapabilities(catalogEntries)
	cliImportsData := cliImports(root, selected)
	cliData := map[string]any{"CLIImports": cliImportsData, "Seed": hasSeedCapabilities(selected)}
	cliSource := "tools/generator/render/templates/project/cli_main.go.tmpl"
	if !includeDatabase(selected) && len(cliImportsData) == 0 {
		cliSource = "tools/generator/render/templates/project/cli_main_nodb.go.tmpl"
	}
	hasTUI := selected.generation.CLIUI == manifest.GenerationCLIUIBoth
	actions := []manifest.TemplateAction{
		{Source: "go.mod", Destination: "go.mod", Kind: "gomod", Data: map[string]any{"Module": module, "IncludeTUI": hasTUI}},
		{Source: "go.sum", Destination: "go.sum", Kind: "gosum", Data: map[string]any{}},
		{Source: "tools/generator/render/templates/project/Makefile.tmpl", Destination: "Makefile", Kind: "build", Data: buildData},
		{Source: "tools/generator/render/templates/project/business.go.tmpl", Destination: "internal/business/business.go", Kind: "business", Data: map[string]any{}},
		{Source: "tools/generator/render/templates/project/registry.go.tmpl", Destination: "internal/profiles/registry/registry.go", Kind: "shape", Data: shapeData},
		{Source: "tools/generator/render/templates/project/assembly.go.tmpl", Destination: filepath.ToSlash(filepath.Join("internal/profiles", selected.shape, "assembly.go")), Kind: "shape", Data: shapeData},
		{Source: "tools/generator/render/templates/project/active.go.tmpl", Destination: "internal/profiles/active/assembly.go", Kind: "shape", Data: map[string]any{"Shape": selected.shape}},
		{Source: "tools/generator/render/templates/project/catalog.go.tmpl", Destination: "internal/capabilities/catalog/catalog.go", Kind: "catalog", Data: catalogData},
		{Source: "tools/generator/render/templates/project/catalog_migration.go.tmpl", Destination: "internal/capabilities/catalog/migration.go", Kind: "catalog", Data: catalogData},
		{Source: "tools/generator/render/templates/project/catalog_entries.go.tmpl", Destination: "internal/capabilities/catalog/entries.go", Kind: "text", Data: map[string]any{"Content": string(entriesContent)}},
		{Source: "tools/generator/render/templates/project/catalog_fs.go.tmpl", Destination: "internal/capabilities/catalog/fs.go", Kind: "text", Data: map[string]any{}},
		{Source: cliSource, Destination: "cmd/cli/main.go", Kind: "cli", Data: cliData},
		{Source: "tools/generator/render/templates/project/README.md.tmpl", Destination: "README.md", Kind: "text", Data: buildData},
		{Source: "tools/generator/render/templates/project/dockerignore.tmpl", Destination: ".dockerignore", Kind: "build", Data: map[string]any{}},
	}
	for _, name := range migrationCapabilities {
		actions = append(actions, manifest.TemplateAction{
			Source:      "tools/generator/render/templates/project/migration_embed.go.tmpl",
			Destination: filepath.ToSlash(filepath.Join("internal", "capabilities", name, "migrations", "embed.go")),
			Kind:        "text",
			Data:        map[string]any{"Dialect": selected.dbDriver},
		})
	}
	if shapeHasDrivers(selected) {
		actions = append(actions, manifest.TemplateAction{
			Source:      "tools/generator/render/templates/project/drivers.go.tmpl",
			Destination: filepath.ToSlash(filepath.Join("internal/profiles", selected.shape, "drivers.go")),
			Kind:        "shape",
			Data:        shapeData,
		})
	}
	if hasDockerfile {
		actions = append(actions, manifest.TemplateAction{
			Source: "tools/generator/render/templates/project/Dockerfile.tmpl", Destination: "deploy/docker/Dockerfile",
			Kind: "build", Data: buildData,
		})
	}
	if hasCompose {
		actions = append(actions, manifest.TemplateAction{
			Source: "tools/generator/render/templates/project/docker-compose.yml.tmpl", Destination: "deploy/compose/docker-compose.yml",
			Kind: "compose", Data: buildData,
		})
	}
	if hasCompose && hasObservability {
		actions = append(actions, manifest.TemplateAction{
			Source: "tools/generator/render/templates/project/compose.observability.yml.tmpl", Destination: "deploy/compose/compose.observability.yml",
			Kind: "compose", Data: buildData,
		})
	}
	if hasTUI {
		actions = append(actions, manifest.TemplateAction{
			Source: "tools/generator/render/templates/project/cli_tui.go.tmpl", Destination: "cmd/cli/tui.go",
			Kind: "cli", Data: map[string]any{},
		})
	}
	if contains(copiedTools(selected.generation.ToolsResolved), "profileassets") {
		actions = append(actions, manifest.TemplateAction{
			Source:      "tools/generator/render/templates/project/assets_selection.go.tmpl",
			Destination: "tools/internal/profileassets/selection.go",
			Kind:        "assets",
			Data:        map[string]any{"Files": selectedAssetFiles(root, selected)},
		})
	}
	if includeDatabase(selected) {
		actions = append(actions,
			manifest.TemplateAction{Source: "tools/generator/render/templates/project/activecaps.go.tmpl", Destination: "cmd/cli/activecaps.go", Kind: "activecaps", Data: map[string]any{"ProfileName": selected.shape, "Declared": slices.Clone(selected.declared)}},
			manifest.TemplateAction{Source: "tools/generator/render/templates/project/selected.go.tmpl", Destination: "internal/profiles/selected/selected.go", Kind: "selected", Data: map[string]any{"Name": selected.shape, "Declared": slices.Clone(selected.declared)}},
		)
	}
	return actions, nil
}

// renderData 构造构建/部署模板共享的渲染数据；基础服务开关只由有效基础服务决定。
func renderData(module string, selected selection) map[string]any {
	hasMySQL := includeDatabase(selected)
	hasCompose := HasDeploy(selected.generation.Deploy, manifest.DeployCompose)
	hasDockerfile := hasCompose ||
		HasDeploy(selected.generation.Deploy, manifest.DeployK8s) ||
		HasDeploy(selected.generation.Deploy, manifest.DeployHelm)
	return map[string]any{
		"Shape":                selected.shape,
		"HasAPIdocs":           contains(selected.copy, "apidocs"),
		"HasConf":              contains(selected.copy, "access"),
		"HasLogcheck":          contains(selected.generation.ToolsResolved, "logcheck"),
		"HasCheckcapabilities": contains(selected.generation.ToolsResolved, "checkcapabilities"),
		"HasDockerfile":        hasDockerfile,
		"HasCompose":           hasCompose,
		"HasDatabase":          hasMySQL,
		"HasMySQL":             hasMySQL,
		"HasRedis":             includeRedis(selected),
		"HasKafka":             includeKafka(selected),
		"HasRabbitMQ":          includeRabbitMQ(selected),
		"HasS3":                includeS3(selected),
		"HasScripts":           hasDockerfile,
		"HasBackup":            hasMySQL,
		"WithObservability":    includeObservability(selected),
		"ProjectName":          projectName(module),
		"Module":               module,
		"Expected":             strings.Join(selected.roots, " "),
	}
}

// copiedTools expands tools with their compile-time support packages without
// changing the user-facing resolved set persisted in the manifest.
func copiedTools(tools []string) []string {
	out := slices.Clone(tools)
	if contains(out, "checkcapabilities") {
		for _, support := range []string{"heavydeps", "profileassets"} {
			if !contains(out, support) {
				out = append(out, support)
			}
		}
	}
	return out
}

func configSections(selected selection) []string {
	keep := map[string]bool{}
	typ := reflect.TypeOf(config.Config{})
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("mapstructure"), ",")
		if name != "" && name != "-" {
			keep[name] = true
		}
	}
	all, _ := allDescriptors()
	selectedNames := make(map[string]bool, len(selected.declared))
	for _, name := range selected.declared {
		selectedNames[name] = true
	}
	for _, descriptor := range all {
		if !selectedNames[descriptor.Name] {
			continue
		}
		for _, spec := range descriptor.Configs {
			keep[spec.Section] = true
		}
	}
	for name, sections := range map[string][]string{
		"storage":      {"storage"},
		"notification": {"email", "sms", "notification"},
	} {
		if !selectedNames[name] {
			continue
		}
		for _, section := range sections {
			keep[section] = true
		}
	}
	// db/redis/kafka/rabbitmq/s3 段跟随基础服务需求：0 能力项目不连库，配置里也不该出现。
	// 否则 minimal 的 app.yaml 会声称需要 MySQL/Redis，与"无外部依赖"自相矛盾。
	services := selectionBaseServices(selected)
	if !services[contract.BaseServiceDatabase] {
		delete(keep, "db")
		// 雪花 ID 只在数据库状态初始化时使用；无 DB 的 minimal 不需要 worker_id。
		delete(keep, "id")
	}
	if !services[contract.BaseServiceRedis] {
		delete(keep, "redis")
		// 租户维度限流是 Redis 滑动窗口；无 Redis 时该段没有消费者。
		delete(keep, "ratelimit")
	}
	for service, section := range map[contract.BaseService]string{
		contract.BaseServiceKafka:    "kafka",
		contract.BaseServiceRabbitMQ: "rabbitmq",
		contract.BaseServiceS3:       "s3",
	} {
		if services[service] {
			keep[section] = true
			continue
		}
		delete(keep, section)
	}
	if !includeObservability(selected) {
		delete(keep, "otel")
	}
	if !selectedNames["grpc"] {
		delete(keep, "grpc")
	}
	if len(selected.copy) == 0 {
		// 0 能力形态没有可门控的能力；capabilities.enabled 只会引入未知能力错误。
		delete(keep, "capabilities")
	}
	if selected.generation.Runtime == manifest.GenerationRuntimeLean {
		delete(keep, "http_client")
		delete(keep, "error_reporting")
	}
	return sortedStrings(mapsKeys(keep))
}

func selectionBaseServices(selected selection) map[contract.BaseService]bool {
	return effectiveBaseServices(selected)
}

// includeObservability 决定部署资产是否携带观测栈；由 deploy 组件选择控制。
func includeObservability(selected selection) bool {
	return HasDeploy(selected.generation.Deploy, manifest.DeployObservability)
}

func includeDatabase(selected selection) bool {
	return selectionBaseServices(selected)[contract.BaseServiceDatabase]
}

func includeRedis(selected selection) bool {
	return selectionBaseServices(selected)[contract.BaseServiceRedis]
}

func includeKafka(selected selection) bool {
	return selectionBaseServices(selected)[contract.BaseServiceKafka]
}

func includeRabbitMQ(selected selection) bool {
	return selectionBaseServices(selected)[contract.BaseServiceRabbitMQ]
}

func includeS3(selected selection) bool {
	return selectionBaseServices(selected)[contract.BaseServiceS3]
}

func valuesSections(root string, selected selection) []string {
	path := filepath.Join(root, filepath.FromSlash("deploy/helm/values.yaml"))
	content, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	selectedNames := make(map[string]bool, len(selected.declared))
	for _, name := range selected.declared {
		selectedNames[name] = true
	}
	services := selectionBaseServices(selected)
	capabilityKeys := map[string]string{"audit": "audit", "storage": "storage", "auth": "auth", "cache": "cache"}
	var sections []string
	for _, line := range strings.Split(string(content), "\n") {
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, ok := strings.Cut(line, ":")
		if !ok || key == "" {
			continue
		}
		key = strings.TrimSpace(key)
		switch key {
		case "db":
			if !services[contract.BaseServiceDatabase] {
				continue
			}
		case "redis":
			if !services[contract.BaseServiceRedis] {
				continue
			}
		case "kafka":
			if !services[contract.BaseServiceKafka] {
				continue
			}
		case "rabbitmq":
			if !services[contract.BaseServiceRabbitMQ] {
				continue
			}
		case "s3":
			if !services[contract.BaseServiceS3] {
				continue
			}
		case "backup":
			if !services[contract.BaseServiceDatabase] {
				continue
			}
		case "otel", "openobserve", "otelCollector":
			if !includeObservability(selected) {
				continue
			}
		}
		if capability, ok := capabilityKeys[strings.TrimSpace(key)]; ok && !selectedNames[capability] {
			continue
		}
		sections = append(sections, key)
	}
	return sections
}

func shapeHasDrivers(selected selection) bool {
	for _, item := range selected.assemblies {
		if len(selected.drivers[item.Descriptor.Name]) > 0 {
			return true
		}
	}
	return false
}

func shapeCapabilities(selected selection) []map[string]any {
	capabilities := make([]map[string]any, 0, len(selected.assemblies))
	for _, item := range selected.assemblies {
		name := item.Descriptor.Name
		drivers := slices.Clone(selected.drivers[name])
		slices.Sort(drivers)
		capabilities = append(capabilities, map[string]any{
			"Alias":      name + "module",
			"Path":       "jimu/internal/capabilities/" + name,
			"Ungated":    item.Ungated || selected.ungated[name],
			"Drivers":    drivers,
			"HasDrivers": len(drivers) > 0,
			"Capability": name,
		})
	}
	return capabilities
}

func catalogTemplateData(selected selection) map[string]any {
	selectedNames := make(map[string]bool, len(selected.declared)+len(selected.migration))
	for _, name := range selected.declared {
		selectedNames[name] = true
	}
	for _, name := range selected.migration {
		selectedNames[name] = true
	}
	all, _ := allDescriptors()
	inCatalog := make(map[string]bool, len(catalog.All()))
	for _, descriptor := range catalog.All() {
		inCatalog[descriptor.Name] = true
	}
	entries := make([]map[string]any, 0, len(selectedNames))
	for _, descriptor := range all {
		if !selectedNames[descriptor.Name] || !inCatalog[descriptor.Name] {
			continue
		}
		entries = append(entries, catalogEntry(descriptor.Name))
	}
	for _, name := range selected.declared {
		if !inCatalog[name] {
			entries = append(entries, catalogEntry(name))
		}
	}
	migrationOnly := make([]map[string]any, 0, len(selected.migration))
	for _, name := range selected.migration {
		migrationOnly = append(migrationOnly, catalogEntry(name))
	}
	deps := make([]map[string]any, 0)
	for _, entry := range entries {
		name, ok := entry["Name"].(string)
		if !ok {
			continue
		}
		values := catalog.MigrationSchemaDeps[name]
		if len(values) == 0 {
			continue
		}
		quoted := make([]string, 0, len(values))
		for _, value := range values {
			quoted = append(quoted, strconv.Quote(value))
		}
		deps = append(deps, map[string]any{
			"From": name,
			"To":   "{" + strings.Join(quoted, ", ") + "}",
		})
	}
	return map[string]any{
		"Entries":       entries,
		"MigrationOnly": migrationOnly,
		"KnownNames":    slices.Clone(selected.known),
		"SchemaDeps":    deps,
	}
}

func catalogRenderEntries(data map[string]any) []cataloggen.Entry {
	raw, _ := data["Entries"].([]map[string]any)
	out := make([]cataloggen.Entry, 0, len(raw))
	for _, item := range raw {
		name, _ := item["Name"].(string)
		alias, _ := item["Alias"].(string)
		out = append(out, cataloggen.Entry{Name: name, Alias: alias})
	}
	return out
}

func catalogEntry(name string) map[string]any {
	return map[string]any{
		"Name":  name,
		"Alias": name + "module",
		"Path":  "jimu/internal/capabilities/" + name,
	}
}

func hasSeedCapabilities(selected selection) bool {
	inCatalog := make(map[string]bool, len(catalog.Names()))
	for _, name := range catalog.Names() {
		inCatalog[name] = true
	}
	for _, name := range selected.declared {
		if inCatalog[name] {
			return true
		}
	}
	return false
}

func cliImports(root string, selected selection) []map[string]any {
	imports := make([]map[string]any, 0)
	for _, name := range selected.declared {
		info, err := os.Stat(filepath.Join(root, "internal", "capabilities", name, "cli"))
		if err != nil || !info.IsDir() {
			continue
		}
		imports = append(imports, map[string]any{
			"Alias": name + "cli",
			"Path":  "jimu/internal/capabilities/" + name + "/cli",
		})
	}
	return imports
}

func mergeActions(root string, selected selection) []manifest.MergeAction {
	sections := configSections(selected)
	var dropKeys []string
	if selected.generation.Runtime == manifest.GenerationRuntimeLean {
		dropKeys = []string{"rate_limit_rate", "rate_limit_burst", "idempotency_enabled", "idempotency_ttl_sec"}
	}
	actions := []manifest.MergeAction{
		{Source: "configs/app.yaml", Destination: "configs/app.yaml", Strategy: "sections", Sections: slices.Clone(sections), DropKeys: slices.Clone(dropKeys)},
		{Source: "configs/app.prod.yaml", Destination: "configs/app.prod.yaml", Strategy: "sections", Sections: slices.Clone(sections), DropKeys: slices.Clone(dropKeys)},
	}
	if HasDeploy(selected.generation.Deploy, manifest.DeployHelm) {
		actions = append(actions, manifest.MergeAction{
			Source: "deploy/helm/values.yaml", Destination: "deploy/helm/values.yaml",
			Strategy: "sections", Sections: valuesSections(root, selected),
		})
	}
	return actions
}

func rewriteActions(root, module string, selected selection) []manifest.RewriteAction {
	actions := []manifest.RewriteAction{
		{Kind: "module", From: "jimu", To: module, Files: []string{}},
		{Kind: "file-patch", From: `Use:   "jimu",`, To: `Use:   "` + projectName(module) + `",`, Files: []string{"cmd/cli/main.go"}},
		{Kind: "file-patch", From: `Short: "Jimu backend framework CLI",`, To: `Short: "` + projectName(module) + ` backend CLI",`, Files: []string{"cmd/cli/main.go"}},
		{Kind: "deploy", From: "jimu", To: projectName(module), Files: deployFiles()},
	}
	if contains(selected.generation.ToolsResolved, "checkcapabilities") {
		actions = append(actions, manifest.RewriteAction{
			Kind: "file-patch", From: `const modulePath = "jimu"`, To: `const modulePath = "` + module + `"`, Files: []string{"tools/checkcapabilities/drivers.go"},
		})
	}
	if contains(selected.generation.ToolsResolved, "logcheck") {
		actions = append(actions, manifest.RewriteAction{
			Kind: "file-patch", From: `"jimu/tools/logcheck"`, To: `"` + module + `/tools/logcheck"`, Files: []string{"tools/logcheck/main.go"},
		})
	}
	if !includeDatabase(selected) {
		actions = append(actions, manifest.RewriteAction{
			Kind: "file-patch",
			From: "\tif c.ID.WorkerID < 0 || c.ID.WorkerID > 1023 {\n\t\treturn errors.New(\"invalid id.worker_id, must be 0-1023\")\n\t}\n",
			To:   "", Files: []string{"internal/config/validate.go"},
		})
	}
	if selected.generation.Runtime == manifest.GenerationRuntimeLean {
		actions = append(actions, manifest.RewriteAction{
			Kind: "file-patch", From: "//go:build jimu_lean", To: "// lean 内核：由生成器去掉 build tag",
			Files: []string{"internal/platform/http/middleware/observability_lean.go"},
		})
	}
	actions = append(actions, driverRewriteActions(root, selected)...)
	if HasDeploy(selected.generation.Deploy, manifest.DeployK8s) {
		actions = append(actions, k8sServiceEnvActions(selected)...)
	}
	actions = append(actions, manifest.RewriteAction{
		Kind: "file-patch", From: `serviceName            = "jimu"` + "\n",
		To:    `serviceName            = "` + projectName(module) + `"` + "\n",
		Files: []string{"internal/platform/http/serviceinfo.go"},
	})
	if !contains(selected.copy, "apidocs") {
		actions = append(actions, manifest.RewriteAction{
			Kind: "file-patch", From: `serviceAPIDocs         = "/swagger/index.html"` + "\n",
			To: `serviceAPIDocs         = ""` + "\n", Files: []string{"internal/platform/http/serviceinfo.go"},
		})
	}
	if selected.generation.Runtime == manifest.GenerationRuntimeLean {
		actions = append(actions, manifest.RewriteAction{
			Kind: "file-patch", From: `serviceMetrics         = "management 端口 /metrics（默认 9090）"` + "\n",
			To: `serviceMetrics         = ""` + "\n", Files: []string{"internal/platform/http/serviceinfo.go"},
		})
	}
	if !HasDeploy(selected.generation.Deploy, manifest.DeployObservability) {
		actions = append(actions, manifest.RewriteAction{
			Kind: "file-patch",
			From: `serviceObservabilityUI = "OpenObserve http://localhost:5080（make up-observability 后可用）"` + "\n",
			To:   `serviceObservabilityUI = ""` + "\n", Files: []string{"internal/platform/http/serviceinfo.go"},
		})
	}
	return actions
}

// driverRewriteActions 让生成项目的配置跟随本次选择的驱动。蓝本 configs/*.yaml
// 与 deploy/helm/values.yaml 写的是框架默认值（mysql/redis/local）；生成项目只编入
// 所选驱动时，继续沿用蓝本值会在运行期报「驱动未编译进本构建」。
func driverRewriteActions(root string, selected selection) []manifest.RewriteAction {
	var actions []manifest.RewriteAction
	add := func(kind, file, from, to string) {
		if from != to {
			actions = append(actions, manifest.RewriteAction{Kind: kind, From: from, To: to, Files: []string{file}})
		}
	}
	chosen := func(name, fallback string) string {
		drivers := selected.drivers[name]
		if slices.Contains(drivers, fallback) {
			return fallback
		}
		if len(drivers) > 0 {
			return drivers[0]
		}
		return ""
	}

	sections := configSections(selected)
	if slices.Contains(sections, "db") && selected.dbDriver == "postgres" {
		add("file-patch", "configs/app.yaml", `  driver: "mysql"`, `  driver: "postgres"`)
	}
	if slices.Contains(sections, "cache") {
		if driver := chosen("cache", "redis"); driver != "" {
			add("file-patch", "configs/app.yaml", `  driver: "redis"`, `  driver: "`+driver+`"`)
		}
	}
	if slices.Contains(sections, "queue") {
		if driver := chosen("queue", "redis"); driver != "" {
			add("file-patch", "configs/app.yaml", `  type: "redis"`, `  type: "`+driver+`"`)
		}
	}
	if slices.Contains(sections, "storage") {
		if driver := chosen("storage", "local"); driver != "" {
			add("file-patch", "configs/app.yaml", `  type: "local"`, `  type: "`+driver+`"`)
		}
	}

	if HasDeploy(selected.generation.Deploy, manifest.DeployHelm) {
		values := valuesSections(root, selected)
		if slices.Contains(values, "cache") {
			if driver := chosen("cache", "redis"); driver != "" {
				add("file-patch", "deploy/helm/values.yaml", `  driver: redis`, `  driver: `+driver)
			}
		}
		if slices.Contains(values, "storage") {
			if driver := chosen("storage", "local"); driver != "" {
				add("file-patch", "deploy/helm/values.yaml", `  type: local`, `  type: `+driver)
			}
		}
		if (slices.Contains(values, "db") || slices.Contains(values, "backup")) && selected.dbDriver == "postgres" {
			add("file-patch", "deploy/helm/values.yaml", `  driver: mysql`, `  driver: postgres`)
		}
	}
	if HasDeploy(selected.generation.Deploy, manifest.DeployK8s) && includeBackup(selected) && selected.dbDriver == "postgres" {
		add("asset-file-patch", "deploy/k8s/backup-cronjob.yaml", `value: "mysql"`, `value: "postgres"`)
	}
	return actions
}

// k8sServiceEnvActions 把已启用基础服务的外部连接配置注入 K8s ConfigMap/Secret；
// 不在集群内嵌 Kafka/RabbitMQ/S3 兼容对象存储清单，连接地址由部署环境提供。
func k8sServiceEnvActions(selected selection) []manifest.RewriteAction {
	var configLines, secretLines []string
	if includeKafka(selected) {
		configLines = append(configLines, `  KAFKA_BROKERS: "kafka:9092"`)
	}
	if includeRabbitMQ(selected) {
		secretLines = append(secretLines, `  RABBITMQ_URL: "amqp://guest:guest@rabbitmq:5672/"`)
	}
	if includeS3(selected) {
		configLines = append(configLines,
			`  S3_ENDPOINT: "http://s3:9000"`,
			`  S3_REGION: "us-east-1"`,
			`  S3_BUCKET: "jimu"`,
			`  S3_PATH_STYLE: "true"`,
		)
		secretLines = append(secretLines,
			`  S3_ACCESS_KEY: "REPLACE_WITH_ACTUAL_ACCESS_KEY"`,
			`  S3_SECRET_KEY: "REPLACE_WITH_ACTUAL_SECRET_KEY"`,
		)
	}
	out := make([]manifest.RewriteAction, 0, 2)
	if len(configLines) > 0 {
		out = append(out, manifest.RewriteAction{
			Kind:  "asset-file-patch",
			From:  `  APP_ENV: "prod"`,
			To:    `  APP_ENV: "prod"` + "\n" + strings.Join(configLines, "\n"),
			Files: []string{"deploy/k8s/configmap.yaml"},
		})
	}
	if len(secretLines) > 0 {
		out = append(out, manifest.RewriteAction{
			Kind:  "asset-file-patch",
			From:  `  REDIS_DB: "0"`,
			To:    `  REDIS_DB: "0"` + "\n" + strings.Join(secretLines, "\n"),
			Files: []string{"deploy/k8s/secret.yaml"},
		})
	}
	return out
}

// deployFiles 是部署清单（k8s / helm / backup）里需要换项目标识的文件。
// OpenObserve 资产与告警规则不在内：它们的 jimu_ 前缀是运行期协议名，改名会断开既有仪表盘。
func deployFiles() []string {
	return []string{
		"deploy/docker/Dockerfile",
		"deploy/compose/docker-compose.yml",
		"deploy/compose/compose.observability.yml",
		"deploy/k8s/deployment.yaml",
		"deploy/k8s/service.yaml",
		"deploy/k8s/configmap.yaml",
		"deploy/k8s/config-files.yaml",
		"deploy/k8s/secret.yaml",
		"deploy/k8s/ingress.yaml",
		"deploy/k8s/hpa.yaml",
		"deploy/k8s/pdb.yaml",
		"deploy/k8s/networkpolicy.yaml",
		"deploy/k8s/backup-cronjob.yaml",
		"deploy/k8s/observability/openobserve.yaml",
		"deploy/k8s/observability/otel-collector.yaml",
		"deploy/helm/Chart.yaml",
		"deploy/helm/values.yaml",
		"deploy/helm/templates/observability/openobserve.yaml",
		"deploy/helm/templates/observability/otel-collector.yaml",
		"deploy/helm/templates/service.yaml",
		"deploy/backup/Dockerfile",
		"deploy/scripts/backup.sh",
		"deploy/scripts/restore.sh",
		"deploy/scripts/db_common.sh",
		"deploy/scripts/install_db_clients.sh",
		"deploy/scripts/init-secrets.sh",
		"deploy/scripts/observability.sh",
	}
}

func generatedFiles(root string, selected selection) ([]string, error) {
	seen := map[string]bool{}
	actions, err := copyActions(root, selected)
	if err != nil {
		return nil, err
	}
	for _, action := range actions {
		collectFiles(root, action.Source, action.Exclude, seen)
	}
	templateActionsList, err := templateActions(root, "", selected)
	if err != nil {
		return nil, err
	}
	for _, action := range templateActionsList {
		seen[action.Destination] = true
	}
	for _, action := range mergeActions(root, selected) {
		seen[action.Destination] = true
	}
	for _, action := range assetActions(root, selected) {
		collectFiles(root, action.Source, action.Exclude, seen)
	}
	return sortedStrings(mapsKeys(seen)), nil
}

func collectFiles(root, source string, excluded []string, seen map[string]bool) {
	base := filepath.Join(root, filepath.FromSlash(source))
	info, err := os.Stat(base)
	if err != nil {
		return
	}
	if !info.IsDir() {
		seen[source] = true
		return
	}
	_ = filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel != source && isTransientEntry(entry.Name()) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if rel != source && excludedPath(rel, source, excluded) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.IsDir() && entry.Type()&fs.ModeSymlink == 0 && !nestedModuleMarker(rel, source, info.IsDir()) {
			seen[rel] = true
		}
		return nil
	})
}

func isTransientEntry(name string) bool {
	switch name {
	case ".git", ".DS_Store", ".idea", ".vscode":
		return true
	}
	return strings.HasSuffix(name, ".tmp-") || (strings.HasPrefix(name, ".") && strings.Contains(name, ".tmp-"))
}

// nestedModuleMarker reports whether rel is a nested go.mod/go.sum below a
// copied directory. The root module baseline is synthesized as a template, so
// markers encountered while copying subtrees never enter generated projects.
func nestedModuleMarker(rel, source string, sourceIsDir bool) bool {
	if !sourceIsDir {
		return false
	}
	base := filepath.Base(rel)
	return base == "go.mod" || base == "go.sum"
}

func excludedPath(rel, source string, excluded []string) bool {
	relative := strings.TrimPrefix(strings.TrimPrefix(rel, source), "/")
	for _, value := range excluded {
		if value == "*_test.go" && strings.HasSuffix(relative, "_test.go") {
			return true
		}
		if relative == value || strings.HasPrefix(relative, value+"/") {
			return true
		}
	}
	return false
}

func directoryExists(root, rel string) bool {
	info, err := os.Stat(filepath.Join(root, rel))
	return err == nil && info.IsDir()
}

func mapsKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func sortedStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	out := slices.Clone(values)
	sort.Strings(out)
	return out
}

// projectName 从 module path 派生项目名：取最后一段并做 Helm/K8s 合法化
// （小写、非字母数字折叠为 "-"、去首尾 "-"）。与 render.artifactName 同口径。
func projectName(module string) string {
	base := module
	if index := strings.LastIndex(module, "/"); index >= 0 {
		base = module[index+1:]
	}
	var builder strings.Builder
	for _, value := range strings.ToLower(base) {
		if (value >= 'a' && value <= 'z') || (value >= '0' && value <= '9') || value == '-' {
			builder.WriteRune(value)
		} else {
			builder.WriteByte('-')
		}
	}
	name := strings.Trim(builder.String(), "-")
	if name == "" {
		return "app"
	}
	if len(name) > 53 {
		name = strings.TrimRight(name[:53], "-")
	}
	return name
}

// kernelCopyActions 只复制真正会被编译进本项目的内核包。
//
// 种子不是 cmd/server/cmd/cli：那条路会经 internal/profiles/active → profiles/full
// 把全部 23 个能力拉进闭包（实测 83 个能力包），裁剪等于没做。生成器会重写
// active 与 cli 的 import，复制它们本身不需要闭包判断。正确种子是内核入口 +
// 已选能力根包：
//   - internal/assembly 拉进 kernel/app/config/contract/shared 的真实子集
//   - internal/capability 拉进组合算法叶子
//   - 每个 selected.copy 能力根包拉进该能力的全部子包
//
// internal/e2e 只有测试文件，Tests=false 下永远不可达，因此 0 能力项目会自动丢掉它。
func kernelCopyActions(root string, selected selection) ([]manifest.CopyAction, error) {
	seeds := []string{"./internal/assembly", "./internal/capability", "./internal/platform/db", "./internal/platform/lock"}
	if includeDatabase(selected) {
		// CLI 的 migrate/seed 仍需要数据库连接与种子实现；它们不是 server 依赖，
		// 但不加入闭包会让 internal/platform 的聚合复制把这两个包漏掉。
		seeds = append(seeds, "./internal/platform/seeding")
	}
	for _, name := range selected.copy {
		seeds = append(seeds, "./internal/capabilities/"+name)
		for _, driver := range selected.drivers[name] {
			seeds = append(seeds, "./internal/capabilities/"+name+"/"+driver)
		}
	}
	// 可选文件必须先于闭包计算剔除：internal/assembly 引用 internal/app，
	// 若 seed_casbin.go 仍在，闭包会把 platform/authz 与 Casbin 算成可达，
	// 之后再排除文件就来不及了。overlay 让这些文件对 packages.Load 不可见。
	pruned := optionalKernelFiles(selected)
	reachable, err := kernelPackages(root, seeds, pruned)
	if err != nil {
		return nil, err
	}
	actions := make([]manifest.CopyAction, 0, len(kernelDirs)+len(kernelFiles))
	for _, dir := range kernelDirs {
		if !kernelDirRequired(dir, reachable) {
			continue
		}
		exclude := kernelExcludesFor(dir)
		exclude = append(exclude, prunedInDir(pruned, dir)...)
		// internal/platform 是聚合目录：整目录复制会把不可达的子包也带上。
		// 只排除闭包里不存在的 kernel 子包（保留目录下非包文件）。
		// 聚合目录：整目录复制会把不可达的子包也带上，只保留闭包里有的。
		if dir == "internal/platform" {
			exclude = append(exclude, unreachableKernelSubdirs(root, dir, reachable)...)
		}
		actions = append(actions, manifest.CopyAction{
			Source: dir, Destination: dir, Include: []string{}, Exclude: exclude,
		})
	}
	for _, file := range kernelFiles {
		if kernelFilePruned(pruned, file) {
			continue
		}
		actions = append(actions, manifest.CopyAction{Source: file, Destination: file, Include: []string{}, Exclude: []string{}})
	}
	return actions, nil
}

func kernelFilePruned(pruned map[string][]string, file string) bool {
	dir := filepath.ToSlash(filepath.Dir(file))
	for _, name := range pruned[dir] {
		if name == filepath.Base(file) {
			return true
		}
	}
	return false
}

// prunedInDir 把按绝对目录记录的裁剪项转换为相对于复制根目录的路径。
// 例如 dir="internal/platform" 时，pruned["internal/platform/db"] 里的
// "postgres.go" 要转成 "db/postgres.go"，才能被 excludedPath 匹配到。
func prunedInDir(pruned map[string][]string, dir string) []string {
	var out []string
	for pruneDir, files := range pruned {
		if pruneDir == dir {
			out = append(out, files...)
			continue
		}
		if rel, ok := strings.CutPrefix(pruneDir, dir+"/"); ok {
			for _, name := range files {
				out = append(out, rel+"/"+name)
			}
		}
	}
	slices.Sort(out)
	return out
}

// optionalKernelFiles 返回未启用对应能力时应从复制结果中剔除的、按目录索引的文件名。
//
// 这些文件是「一个文件决定一整条重依赖」的裁剪点；它们也必须在闭包计算前通过
// overlay 隐藏，否则依赖链会经 internal/assembly → internal/app 提前成立。
func optionalKernelFiles(selected selection) map[string][]string {
	pruned := map[string][]string{}
	if !includeObservability(selected) {
		pruned["internal/app"] = append(pruned["internal/app"],
			"bootstrap_otel.go", "container_otel.go", "tracing_otel.go", "container_otel_db.go")
	} else if !includeDatabase(selected) {
		pruned["internal/app"] = append(pruned["internal/app"], "container_otel_db.go")
	}
	if includeDatabase(selected) {
		// 有数据库时只编入真实数据库实现；无数据库由核心默认空状态承载。
	} else {
		pruned["internal/app"] = append(pruned["internal/app"], "container_db.go", "container_mysql_store.go")
		pruned["internal/profiles"] = append(pruned["internal/profiles"], "seed_db.go")
		pruned["internal/platform/scheduler"] = append(pruned["internal/platform/scheduler"], "mysql_store.go", "mysql_store_test.go")
		// db 包仍作为 seed 保留到测试裁剪阶段：internal/shared/testutil 会 import 它，
		// 过早移除会让生成期“生产文件不得 import 缺失包”检查误报。最终无 DB 项目
		// 的 db Go 文件会被运行时闭包裁掉，这里只需确保 SQL 夹具不进入产物。
		pruned["internal/platform/db"] = append(pruned["internal/platform/db"], "testdata")
	}
	if !contains(selected.copy, "access") {
		pruned["internal/app"] = append(pruned["internal/app"], "seed_casbin.go")
		pruned["internal/platform/seeding"] = append(pruned["internal/platform/seeding"], "seed_casbin.go")
		pruned["conf"] = append(pruned["conf"], "rbac_model.conf")
	}
	if len(selected.copy) == 0 {
		// 0 能力项目没有能力端口、能力请求校验或管理端路由；这些文件只在能力
		// 装配后才有消费者。保留 contract 的基础接口与 HTTP 内核中间件即可。
		pruned["internal/contract"] = append(pruned["internal/contract"],
			"admin_websocket_port.go",
			"client.go",
			"client_test.go",
			"events.go",
			"openapi.go",
			"outbox_mq_port.go",
		)
		if !includeDatabase(selected) {
			// 有 DB 的 0 能力项目仍需 seedmodel/PlatformSystemRoles 做内核播种
			// （ports.go 提供 ProvisioningPermission）；只有无 DB 项目没有消费者。
			pruned["internal/contract"] = append(pruned["internal/contract"], "ports.go", "systemroles.go", "systemroles_test.go")
		}
		pruned["internal/assembly"] = append(pruned["internal/assembly"], "context_auth.go", "context_ports_test.go")
		// 0 能力项目只有通用错误码和 HTTP 文案；能力错误码及其
		// i18n/响应映射由独立文件提供，可随能力面一起裁掉。
		pruned["internal/shared/errors"] = append(pruned["internal/shared/errors"],
			"capability.go", "capability_test.go")
		pruned["internal/shared/i18n"] = append(pruned["internal/shared/i18n"],
			"capability.go", "capability_test.go")
		pruned["internal/shared/response"] = append(pruned["internal/shared/response"],
			"capability.go", "capability_test.go")
		pruned["internal/platform/http/middleware"] = append(pruned["internal/platform/http/middleware"],
			"admin_auth.go",
			"admin_auth_test.go",
			"signature.go",
			"signature_test.go",
			"validate.go",
			"validate_test.go",
		)
	}
	if selected.generation.Runtime == manifest.GenerationRuntimeLean {
		pruned["internal/app"] = append(pruned["internal/app"],
			"container_runtime.go",
			"container_mysql_store.go",
			"bootstrap_metrics.go",
		)
		pruned["internal/platform/http/middleware"] = append(pruned["internal/platform/http/middleware"],
			"metrics.go", "metrics_test.go",
			"concurrency.go", "concurrency_test.go",
			"ratelimit.go", "ratelimit_test.go",
		)
	} else {
		pruned["internal/platform/http/middleware"] = append(pruned["internal/platform/http/middleware"], "observability_lean.go")
		if !includeDatabase(selected) {
			pruned["internal/app"] = append(pruned["internal/app"], "container_mysql_store.go")
		}
	}
	// Postgres 驱动只在显式选择 db.driver=postgres 时编译；默认 MySQL 项目
	// 不带 gorm postgres driver 与 pgx（约 1.9 MB）。
	if selected.dbDriver != "postgres" {
		pruned["internal/platform/db"] = append(pruned["internal/platform/db"], "postgres.go", "postgres_test.go")
	}
	// 未启用 Redis 的项目去掉引用 go-redis 的真实实现文件；核心默认空状态负责无 Redis 构建。
	if !includeRedis(selected) {
		pruned["internal/app"] = append(pruned["internal/app"],
			"bootstrap_redis.go", "container_redis.go")
	}
	// Kafka 同 Redis：未启用 kafka 基础服务时不编译 kafkaclient。
	if !includeKafka(selected) {
		pruned["internal/app"] = append(pruned["internal/app"],
			"bootstrap_kafka.go", "container_kafka.go", "container_kafka_test.go")
	}
	// RabbitMQ 同 Kafka：未启用 rabbitmq 基础服务时不编译 rabbitmqclient。
	if !includeRabbitMQ(selected) {
		pruned["internal/app"] = append(pruned["internal/app"],
			"bootstrap_rabbitmq.go", "container_rabbitmq.go", "container_rabbitmq_test.go")
	}
	// S3 同 Kafka/RabbitMQ：未启用 s3 基础服务时不编译 s3client/AWS SDK。
	if !includeS3(selected) {
		pruned["internal/app"] = append(pruned["internal/app"],
			"bootstrap_s3.go", "container_s3.go", "container_s3_test.go")
	}
	return pruned
}

// kernelPackages 返回 seeds 的 import 闭包里属于本仓的相对目录集合。
// 前缀固定为 jimu/：闭包在框架仓内计算，与目标项目模块名无关。
// pruned 中的文件对 go/packages 不可见（overlay 为空内容），用于在闭包层面
// 模拟「该文件不参与编译」，而不是只从复制结果里删掉。
func kernelPackages(root string, seeds []string, pruned map[string][]string) (map[string]bool, error) {
	overlay := map[string][]byte{}
	for dir, files := range pruned {
		// 覆写为空包而不是空内容：空内容会被 Go 判为语法错误。
		// 包名取目录 basename，保证与被替换文件所在包的声明一致。
		pkg := filepath.Base(dir)
		for _, name := range files {
			overlay[filepath.Join(root, filepath.FromSlash(dir), name)] = []byte("package " + pkg + "\n")
		}
	}
	pkgs, err := packages.Load(&packages.Config{
		Mode:    packages.NeedName | packages.NeedImports | packages.NeedDeps,
		Dir:     root,
		Tests:   false,
		Overlay: overlay,
	}, seeds...)
	if err != nil {
		return nil, fmt.Errorf("load kernel packages: %w", err)
	}
	reachable := map[string]bool{}
	var loadErrors []string
	packages.Visit(pkgs, nil, func(pkg *packages.Package) {
		for _, e := range pkg.Errors {
			loadErrors = append(loadErrors, e.Error())
		}
		if rel, ok := strings.CutPrefix(pkg.PkgPath, "jimu/"); ok {
			reachable[rel] = true
		}
	})
	if len(loadErrors) > 0 {
		return nil, fmt.Errorf("kernel package load errors: %s", strings.Join(loadErrors, "; "))
	}
	return reachable, nil
}

func anyPackageUnder(reachable map[string]bool, dir string) bool {
	if reachable[dir] {
		return true
	}
	prefix := dir + "/"
	for pkg := range reachable {
		if strings.HasPrefix(pkg, prefix) {
			return true
		}
	}
	return false
}

// kernelDirRequired 判定一个内核目录是否要复制。
//
// 两类无条件复制：
//   - conf/：数据目录（RBAC 模型），不是 Go 包
//   - cmd/server：手写入口，生成器会重写其 import，闭包算不到它
//
// cmd/cli 由模板生成，不再从这里复制；其余按 import 闭包判定。
func kernelDirRequired(dir string, reachable map[string]bool) bool {
	switch dir {
	case "conf", "cmd/server":
		return true
	default:
		return anyPackageUnder(reachable, dir)
	}
}

// unreachableKernelSubdirs 列出 internal/platform 下没有任何可达包的子目录。
// 用于把聚合目录的复制收缩到实际编译的部分。
func unreachableKernelSubdirs(root, dir string, reachable map[string]bool) []string {
	return unreachableSubdirs(root, dir, dir, reachable)
}

// unreachableSubdirs 递归收集 base 下没有任何可达包的子目录（相对 base 的路径）。
// 递归是必需的：http/middleware 本身可达，但它的 idempotency/ratelimit 子包
// 只在启用对应能力时才可达，必须逐个目录判断。
func unreachableSubdirs(root, base, dir string, reachable map[string]bool) []string {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		return nil
	}
	var out []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" {
			continue
		}
		full := dir + "/" + entry.Name()
		if !anyPackageUnder(reachable, full) {
			out = append(out, strings.TrimPrefix(full, base+"/"))
			continue
		}
		out = append(out, unreachableSubdirs(root, base, full, reachable)...)
	}
	slices.Sort(out)
	return out
}
