package generator

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"jimu/tools/generator/frameworkmanifest"
	"jimu/tools/generator/manifest"
	upgradeplan "jimu/tools/generator/upgrade"
	"jimu/tools/generator/workspace"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanUpgradeCleanProjectIsUpToDate(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	result, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)

	assert.Equal(t, upgradeplan.StatusUpToDate, result.Report.Status())
	assert.False(t, result.Report.HasConflicts())
	assert.Positive(t, result.Report.Count(upgradeplan.Untouched))
	assert.Zero(t, result.Report.Count(upgradeplan.Modified))
	assert.Zero(t, result.Report.Count(upgradeplan.Conflict))
	assert.Zero(t, result.Report.Count(upgradeplan.New))
	assert.Zero(t, result.Report.Count(upgradeplan.Deleted))
	assert.Equal(t, dir, result.Dir)
	assert.Equal(t, "example.com/proj", result.Module)
	assert.Equal(t, "minimal", result.Target.Selection.Template)
	assert.NoError(t, manifest.ValidateComplete(result.Target))
}

func TestPlanUpgradeDefaultTidyKeepsGeneratedProjectUpToDate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := NewProject(NewOptions{
		Dir: dir, Template: "minimal", Module: "example.com/proj", NoSelfCheck: true,
	})
	require.NoError(t, err)

	result, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.Equal(t, upgradeplan.StatusUpToDate, result.Report.Status(), "go mod tidy in the planning copy must not create false diffs")
}

func TestPlanUpgradeUserEditIsConflictAndDoesNotWrite(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	managedFile := filepath.Join(dir, "Makefile")
	require.NoError(t, os.WriteFile(managedFile, []byte("# user-owned Makefile\n"), 0o644))
	before := hashTree(t, dir)

	result, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	entry := upgradeEntry(t, result.Report, "Makefile")
	assert.Equal(t, upgradeplan.Conflict, entry.Category)
	assert.Equal(t, upgradeplan.ActionKeep, entry.Action)
	assert.Contains(t, entry.Reason, "target template is unchanged")
	assert.Equal(t, upgradeplan.StatusConflict, result.Report.Status())
	assert.Equal(t, before, hashTree(t, dir), "upgrade planning must not write to the project")
}

func TestApplyUpgradeInstallsModifiedFileAndIsIdempotent(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	managedFile := filepath.Join(dir, "Makefile")
	targetContent, err := os.ReadFile(managedFile)
	require.NoError(t, err)
	previousContent := []byte("# v0.9 baseline Makefile\n")
	require.NoError(t, os.WriteFile(managedFile, previousContent, 0o644))
	rewriteBaselineHash(t, dir, "Makefile", previousContent)
	stubUpgradeVerify(t, nil)

	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Contains(t, result.Changed, "Makefile")
	assert.True(t, result.ManifestUpdated)
	assert.True(t, result.Verified)
	assert.Equal(t, targetContent, readFileForTest(t, managedFile))

	loaded, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.Equal(t, hashBytes(targetContent), loaded.GeneratedFileSHA256["Makefile"])

	repeated, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Empty(t, repeated.Changed)
	assert.False(t, repeated.ManifestUpdated)
	assert.False(t, repeated.Verified, "an up-to-date project must not rerun verification")
}

func TestApplyUpgradeConflictLeavesProjectByteIdentical(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte("user-owned README\n"), 0o644))
	before := hashTree(t, dir)

	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.ErrorIs(t, err, ErrUpgradeConflicts)
	require.NotNil(t, result)
	assert.True(t, result.Report.HasConflicts())
	assert.Equal(t, before, hashTree(t, dir))
}

func TestApplyUpgradeVerifyFailureRollsBackByteForByte(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	induceModifiedFile(t, dir, "Makefile")
	before := hashTree(t, dir)
	stubUpgradeVerify(t, errors.New("generated test failed"))

	_, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.ErrorContains(t, err, "verify upgraded project")
	require.ErrorContains(t, err, "generated test failed")
	assert.Equal(t, before, hashTree(t, dir))
}

func TestApplyUpgradeInstallFailureRestoresEveryFile(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal", Deploy: "compose"})
	induceModifiedFile(t, dir, "Makefile")
	induceModifiedFile(t, dir, "deploy/docker/Dockerfile")
	before := hashTree(t, dir)
	stubUpgradeVerify(t, nil)
	original := workspace.UpgradeInstallFile
	t.Cleanup(func() { workspace.UpgradeInstallFile = original })
	calls := 0
	workspace.UpgradeInstallFile = func(staging, root, rel string) error {
		calls++
		if calls == 2 {
			return errors.New("injected disk failure")
		}
		return original(staging, root, rel)
	}

	_, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.ErrorContains(t, err, "injected disk failure")
	assert.Equal(t, before, hashTree(t, dir))
}

func TestApplyUpgradeUpdatesManifestWithoutFileChanges(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	doc.Framework.Version = "v0.5.0-test"
	require.NoError(t, manifest.Write(filepath.Join(dir, ".jimu", "manifest.json"), doc))
	stubUpgradeVerify(t, nil)

	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Empty(t, result.Changed)
	assert.True(t, result.ManifestUpdated)
	assert.True(t, result.Verified)
	loaded, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.NotEqual(t, "v0.5.0-test", loaded.Framework.Version)
}

func TestApplyUpgradePreservesEditedConfigWithoutConflict(t *testing.T) {
	dir := generateForTest(t, NewOptions{With: withProtectedProvider("queue")})
	config := filepath.Join(dir, "configs", "app.yaml")
	content, err := os.ReadFile(config)
	require.NoError(t, err)
	edited := append(slices.Clone(content), []byte("\nuser:\n  value: custom\n")...)
	require.NoError(t, os.WriteFile(config, edited, 0o644))

	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.False(t, result.Report.HasConflicts())
	assert.Equal(t, edited, readFileForTest(t, config))
}

// TestApplyUpgradePreservesNonDefaultDrivers `--with` 项目的升级必须按
// composition.drivers 重建，不能把用户选择的非默认驱动静默重置为默认驱动；
// 否则构建/测试会通过，运行时却因编译进错误的驱动而 fail-closed。
func TestApplyUpgradePreservesNonDefaultDrivers(t *testing.T) {
	dir := generateForTest(t, NewOptions{With: "auth,queue:kafka"})
	before, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	require.Equal(t, []string{"kafka"}, before.Composition.Drivers["queue"])

	stubUpgradeVerify(t, nil)
	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Empty(t, result.Changed, "upgrading an untouched --with project must not change files")

	loaded, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"kafka"}, loaded.Composition.Drivers["queue"])
	assert.Equal(t, []string{"kafka"}, loaded.Selection.Drivers["queue"])
	assert.FileExists(t, filepath.Join(dir, "internal", "capabilities", "queue", "kafka", "kafka_queue.go"))
	assert.NoFileExists(t, filepath.Join(dir, "internal", "capabilities", "queue", "redis", "redis_queue.go"))
}

// TestApplyUpgradeRefreshesExistingGeneratedReport 升级改变装配或文件集时，项目里已有的
// `--report` 产物必须同批重算刷新；本来没有报告的项目不得凭空创建。
func TestApplyUpgradeRefreshesExistingGeneratedReport(t *testing.T) {
	dir := generateForTest(t, NewOptions{With: withProtectedProvider("queue"), Report: true})
	reportPath := filepath.Join(dir, filepath.FromSlash(reportRelPath))
	stale := []byte("# stale generated report\n")
	require.NoError(t, os.WriteFile(reportPath, stale, 0o644))
	stubUpgradeVerify(t, nil)

	plan, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	entry := upgradeEntry(t, plan.Report, reportRelPath)
	assert.Equal(t, upgradeplan.Modified, entry.Category)
	assert.Equal(t, upgradeplan.ActionInstall, entry.Action)
	assert.Equal(t, stale, readFileForTest(t, reportPath), "planning must not write the report")

	applied, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Contains(t, applied.Changed, reportRelPath)
	refreshed := readFileForTest(t, reportPath)
	assert.NotEqual(t, stale, refreshed)
	assert.Contains(t, string(refreshed), "# 生成项目编译面报告")

	repeated, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Empty(t, repeated.Changed, "a refreshed report must be idempotent")

	plain := generateForTest(t, NewOptions{Template: "minimal"})
	stubUpgradeVerify(t, nil)
	applied, err = ApplyUpgrade(UpgradeOptions{Dir: plain, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Empty(t, applied.Changed)
	assert.NoFileExists(t, filepath.Join(plain, filepath.FromSlash(reportRelPath)),
		"upgrade must not create a report that the project never had")
}

func TestPlanUpgradeMergedConfigIsReadOnly(t *testing.T) {
	dir := generateForTest(t, NewOptions{With: withProtectedProvider("queue")})
	config := filepath.Join(dir, "configs", "app.yaml")
	content, err := os.ReadFile(config)
	require.NoError(t, err)
	edited := append(slices.Clone(content), []byte("\nuser:\n  value: custom\n")...)
	require.NoError(t, os.WriteFile(config, edited, 0o644))
	before := hashTree(t, dir)

	result, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.False(t, result.Report.HasConflicts())
	assert.Equal(t, before, hashTree(t, dir))
}

func TestApplyUpgradeMigratesV2ManifestForOfficialTemplates(t *testing.T) {
	for _, template := range []string{"minimal", "auth"} {
		t.Run(template, func(t *testing.T) {
			legacy := legacyGeneration(template)
			dir := generateForTest(t, NewOptions{Template: template, Generation: &legacy})
			downgradeManifestToV2(t, dir)
			stubUpgradeVerify(t, nil)

			result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
			require.NoError(t, err)
			assert.Empty(t, result.Changed)
			assert.True(t, result.ManifestUpdated)
			assert.True(t, result.Verified)

			loaded, err := workspace.LoadProjectManifest(dir)
			require.NoError(t, err)
			assert.Equal(t, manifest.CurrentSchemaVersion, loaded.SchemaVersion)
			require.NotNil(t, loaded.Composition)

			repeated, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
			require.NoError(t, err)
			assert.Empty(t, repeated.Changed)
			assert.False(t, repeated.ManifestUpdated)
		})
	}
}

func legacyGeneration(template string) manifest.Generation {
	generation := manifest.Generation{
		RuntimeClosure: false,
		Tests:          manifest.GenerationTestsAll,
		ToolsMode:      manifest.GenerationToolsAll,
		ToolsResolved:  []string{"checkcapabilities", "heavydeps", "logcheck", "profileassets"},
		Deploy:         []string{},
		CLI:            manifest.GenerationCLIMinimal,
		CLIUI:          manifest.GenerationCLIUIDirect,
	}
	if template != "minimal" {
		generation.Deploy = []string{manifest.DeployHelm, manifest.DeployK8s}
		generation.CLI = manifest.GenerationCLIFull
	}
	return generation
}

func TestPlanUpgradeV3MinimalKeepsConservativeGeneration(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	downgradeManifestToV3(t, dir)

	result, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	require.NotNil(t, result.Target.Generation)
	assert.Equal(t, manifest.GenerationCLIMinimal, result.Target.Generation.CLI)
	assert.Equal(t, manifest.GenerationCLIUIDirect, result.Target.Generation.CLIUI)
	assert.Empty(t, result.Target.Generation.Deploy)
}

func TestPlanUpgradePreservesDeployComponents(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal", Deploy: "compose,observability"})

	result, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	require.NotNil(t, result.Target.Generation)
	assert.Equal(t, []string{"compose", "observability"}, result.Target.Generation.Deploy)
}

func TestApplyUpgradeKeepsV3DeployLayout(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	legacyCompose := filepath.Join(dir, "docker-compose.yml")
	require.NoError(t, os.WriteFile(legacyCompose, []byte("services: {}\n"), 0o644))
	downgradeManifestToV3(t, dir)
	stubUpgradeVerify(t, nil)

	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.FileExists(t, legacyCompose)
	assert.NoFileExists(t, filepath.Join(dir, "deploy/compose/docker-compose.yml"))
	assert.Empty(t, result.Target.Generation.Deploy)
}

// downgradeManifestToV2 rewrites a generated project's manifest into the
// read-only v2 shape with its legacy digest, so the upgrade path exercises the
// same compatibility branch as a v0.5 project.
type legacyTestManifest struct {
	SchemaVersion       int                       `json:"schema_version"`
	Framework           manifest.Framework        `json:"framework"`
	Selection           legacyTestSelection       `json:"selection"`
	Composition         *legacyTestComposition    `json:"composition,omitempty"`
	Generation          *manifest.Generation      `json:"generation,omitempty"`
	Capabilities        []legacyTestCapability    `json:"capabilities"`
	Copy                []manifest.CopyAction     `json:"copy"`
	Templates           []manifest.TemplateAction `json:"templates"`
	Merges              []manifest.MergeAction    `json:"merges"`
	Rewrites            []manifest.RewriteAction  `json:"rewrites"`
	Assets              []manifest.AssetAction    `json:"assets"`
	Prune               []manifest.PruneRule      `json:"prune"`
	Report              manifest.ReportSpec       `json:"report"`
	GeneratedFiles      []string                  `json:"generated_files"`
	GeneratedFileSHA256 map[string]string         `json:"generated_file_sha256"`
	Digest              string                    `json:"digest"`
}

type legacyTestSelection struct {
	Shape           string              `json:"shape"`
	Template        string              `json:"template"`
	TemplateVersion string              `json:"template_version"`
	Profile         string              `json:"profile"`
	Support         string              `json:"support"`
	Capabilities    []string            `json:"capabilities"`
	Drivers         map[string][]string `json:"drivers"`
}

type legacyTestComposition struct {
	ContractVersion string              `json:"contract_version"`
	Requested       []string            `json:"requested"`
	Resolved        []string            `json:"resolved"`
	AutoAdded       []string            `json:"auto_added"`
	Drivers         map[string][]string `json:"drivers"`
	Validity        string              `json:"validity"`
	Support         string              `json:"support"`
}

type legacyTestCapability struct {
	Name                    string                `json:"name"`
	Requires                []string              `json:"requires"`
	SoftRequires            []string              `json:"soft_requires"`
	MigrationOnly           bool                  `json:"migration_only"`
	DomainOnly              bool                  `json:"domain_only"`
	Owns                    []string              `json:"owns"`
	Configs                 []string              `json:"configs"`
	Permissions             []manifest.Permission `json:"permissions"`
	Mount                   string                `json:"mount"`
	Migrations              []string              `json:"migrations"`
	Drivers                 []string              `json:"drivers"`
	Assets                  []string              `json:"assets"`
	ProtectedHTTPMiddleware string                `json:"protected_http_middleware"`
	MigrationSchemaDeps     []string              `json:"migration_schema_deps"`
	RuntimeServices         []string              `json:"runtime_services"`
}

func legacyTestDocument(doc manifest.Document) legacyTestManifest {
	out := legacyTestManifest{
		SchemaVersion: doc.SchemaVersion, Framework: doc.Framework,
		Selection: legacyTestSelection{
			Shape: doc.Selection.Shape, Template: doc.Selection.Template, TemplateVersion: doc.Selection.TemplateVersion,
			Profile: doc.Selection.Profile, Support: doc.Selection.Support,
			Capabilities: doc.Selection.Capabilities, Drivers: doc.Selection.Drivers,
		},
		Generation: doc.Generation, Copy: doc.Copy, Templates: doc.Templates, Merges: doc.Merges,
		Rewrites: doc.Rewrites, Assets: doc.Assets, Prune: doc.Prune, Report: doc.Report,
		GeneratedFiles: doc.GeneratedFiles, GeneratedFileSHA256: doc.GeneratedFileSHA256,
	}
	if doc.Composition != nil {
		out.Composition = &legacyTestComposition{
			ContractVersion: manifest.LegacyCompositionContractVersion,
			Requested:       doc.Composition.Requested, Resolved: doc.Composition.Resolved,
			AutoAdded: doc.Composition.AutoAdded, Drivers: doc.Composition.Drivers,
			Validity: doc.Composition.Validity, Support: doc.Composition.Support,
		}
	}
	out.Capabilities = make([]legacyTestCapability, 0, len(doc.Capabilities))
	for _, capability := range doc.Capabilities {
		services := make([]string, len(capability.BaseServices))
		for i, service := range capability.BaseServices {
			if service == "db" {
				services[i] = "mysql"
			} else {
				services[i] = service
			}
		}
		out.Capabilities = append(out.Capabilities, legacyTestCapability{
			Name: capability.Name, Requires: capability.Requires, SoftRequires: capability.SoftRequires,
			MigrationOnly: capability.MigrationOnly, DomainOnly: capability.DomainOnly, Owns: capability.Owns,
			Configs: capability.Configs, Permissions: capability.Permissions, Mount: capability.Mount,
			Migrations: capability.Migrations, Drivers: capability.Drivers, Assets: capability.Assets,
			ProtectedHTTPMiddleware: capability.ProtectedHTTPMiddleware,
			MigrationSchemaDeps:     capability.MigrationSchemaDeps, RuntimeServices: services,
		})
	}
	return out
}

func writeLegacyManifest(t *testing.T, dir string, doc legacyTestManifest) {
	t.Helper()
	doc.Digest = ""
	content, err := json.Marshal(doc)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	doc.Digest = "sha256:" + hex.EncodeToString(sum[:])
	content, err = json.Marshal(doc)
	require.NoError(t, err)
	path := filepath.Join(dir, ".jimu", "manifest.json")
	require.NoError(t, os.WriteFile(path, append(content, '\n'), 0o644))
}

func downgradeManifestToV2(t *testing.T, dir string) {
	t.Helper()
	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	doc.SchemaVersion = manifest.LegacySchemaVersion
	legacy := legacyTestDocument(doc)
	legacy.Composition = nil
	legacy.Generation = nil
	writeLegacyManifest(t, dir, legacy)
}

// downgradeManifestToV4 rewrites a generated project's manifest into the
// read-only v4 shape with its legacy digest.
func downgradeManifestToV4(t *testing.T, dir string) {
	t.Helper()
	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	doc.SchemaVersion = manifest.SchemaVersionV4
	writeLegacyManifest(t, dir, legacyTestDocument(doc))
}

// downgradeManifestToV3 rewrites a generated project's manifest into the
// read-only v3 shape with its legacy digest.
func downgradeManifestToV3(t *testing.T, dir string) {
	t.Helper()
	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	doc.SchemaVersion = manifest.PreviousSchemaVersion
	legacy := legacyTestDocument(doc)
	legacy.Generation = nil
	writeLegacyManifest(t, dir, legacy)
}

func stubUpgradeVerify(t *testing.T, stubErr error) {
	t.Helper()
	original := upgradeVerify
	t.Cleanup(func() { upgradeVerify = original })
	upgradeVerify = func(string) error { return stubErr }
}

func induceModifiedFile(t *testing.T, dir, rel string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	previous := []byte("v0.5 baseline for " + rel + "\n")
	require.NoError(t, os.WriteFile(path, previous, 0o644))
	rewriteBaselineHash(t, dir, rel, previous)
}

func rewriteBaselineHash(t *testing.T, dir, rel string, content []byte) {
	t.Helper()
	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	doc.GeneratedFileSHA256[rel] = hashBytes(content)
	require.NoError(t, manifest.Write(filepath.Join(dir, ".jimu", "manifest.json"), doc))
}

func hashBytes(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func readFileForTest(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	return content
}

func upgradeEntry(t *testing.T, report upgradeplan.Report, path string) upgradeplan.Entry {
	t.Helper()
	index := slices.IndexFunc(report.Entries, func(entry upgradeplan.Entry) bool {
		return entry.Path == path
	})
	require.NotEqual(t, -1, index, "report has no entry for %s", path)
	return report.Entries[index]
}

func TestUpgradeReplaysExtendedPresetAndServices(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "auth", With: "mfa", Services: "db:postgres"})
	previous, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	require.Contains(t, previous.Selection.Services, "db:postgres")
	require.Empty(t, previous.Selection.Template, "extended preset is experimental")
	require.Contains(t, previous.Composition.Requested, "mfa")

	request, err := upgradeRequest(previous, FrameworkRoot(), dir, nil)
	require.NoError(t, err)
	require.Empty(t, request.Template, "upgrade must replay the effective request, not the template id")
	target, resolution, err := frameworkmanifest.ExportDetailed(request)
	require.NoError(t, err)
	require.Equal(t, previous.Selection.Capabilities, target.Selection.Capabilities)
	require.Equal(t, previous.Composition.Requested, target.Composition.Requested)
	require.Contains(t, target.Selection.Services, "db:postgres")
	require.Equal(t, previous.Composition.BaseServices, target.Composition.BaseServices)
	require.Equal(t, "experimental", target.Selection.Support)
	require.Empty(t, target.Selection.Template)
	require.Equal(t, previous.Generation, target.Generation)
	require.Equal(t, "postgres", resolution.DBDialect)
}

func TestV4PostgresDialectInferred(t *testing.T) {
	t.Run("db capability with managed postgres driver file", func(t *testing.T) {
		dir := generateForTest(t, NewOptions{Template: "auth", Services: "db:postgres"})
		doc, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		doc.SchemaVersion = manifest.SchemaVersionV4
		// Reflect an actual old generator manifest: --db=postgres was not part
		// of the support key, so the auth template was still stamped official.
		legacy := legacyTestDocument(doc)
		legacy.Selection.Template = "auth"
		legacy.Selection.TemplateVersion = manifest.TemplateContractVersion
		legacy.Selection.Support = "official"
		legacy.Composition.Support = manifest.CompositionSupportCertified
		writeLegacyManifest(t, dir, legacy)

		loaded, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		require.Equal(t, manifest.CurrentSchemaVersion, loaded.SchemaVersion)
		require.Equal(t, []string{"db:postgres"}, loaded.Selection.Services)
		require.Equal(t, []string{"db", "redis"}, loaded.Composition.BaseServices)
		require.Equal(t, "postgres", frameworkmanifest.DialectForServices(loaded.Selection.Services))
		require.Empty(t, loaded.Selection.Template)
		require.Empty(t, loaded.Selection.TemplateVersion)
		require.Equal(t, "experimental", loaded.Selection.Support)
		require.Equal(t, manifest.CompositionSupportExperimental, loaded.Composition.Support)

		request, err := upgradeRequest(loaded, FrameworkRoot(), dir, nil)
		require.NoError(t, err)
		target, _, err := frameworkmanifest.ExportDetailed(request)
		require.NoError(t, err)
		require.Equal(t, loaded.Selection.Template, target.Selection.Template)
		require.Equal(t, loaded.Selection.TemplateVersion, target.Selection.TemplateVersion)
		require.Equal(t, loaded.Selection.Support, target.Selection.Support)
		require.Equal(t, loaded.Composition.Support, target.Composition.Support)
	})
	t.Run("db capability default mysql", func(t *testing.T) {
		dir := generateForTest(t, NewOptions{Template: "auth"})
		downgradeManifestToV4(t, dir)
		loaded, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		require.Empty(t, loaded.Selection.Services)
		require.Equal(t, []string{"db", "redis"}, loaded.Composition.BaseServices)
		require.Equal(t, "mysql", frameworkmanifest.DialectForServices(loaded.Selection.Services))
		for _, capability := range loaded.Capabilities {
			if capability.Name == "user" {
				require.Equal(t, []string{"db"}, capability.BaseServices)
			}
		}
	})
	t.Run("no db capability keeps leftover postgres file from enabling services", func(t *testing.T) {
		dir := generateForTest(t, NewOptions{Template: "minimal"})
		const postgresFile = "internal/platform/db/postgres.go"
		content := []byte("package db\n")
		postgresPath := filepath.Join(dir, filepath.FromSlash(postgresFile))
		require.NoError(t, os.MkdirAll(filepath.Dir(postgresPath), 0o755))
		require.NoError(t, os.WriteFile(postgresPath, content, 0o644))
		doc, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		doc.GeneratedFiles = append(doc.GeneratedFiles, postgresFile)
		doc.GeneratedFileSHA256[postgresFile] = hashBytes(content)
		doc.Digest = ""
		digest, err := manifest.Digest(doc)
		require.NoError(t, err)
		doc.Digest = digest
		require.NoError(t, manifest.Write(filepath.Join(dir, ".jimu", "manifest.json"), doc))
		downgradeManifestToV4(t, dir)

		loaded, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		require.Empty(t, loaded.Selection.Services)
		require.Empty(t, loaded.Composition.BaseServices)
	})
}

const businessSeedRel = "internal/business/business.go"

func TestUpgradePreservesUserBusinessFiles(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	original := readProjectFile(t, dir, businessSeedRel)
	edited := original + "\n// user edit\n"
	writeProjectFile(t, dir, businessSeedRel, edited)
	writeProjectFile(t, dir, "internal/business/jwt.go", "package business\n// custom\n")
	stubUpgradeVerify(t, nil)

	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.NotContains(t, result.Changed, businessSeedRel)
	assert.Equal(t, edited, readProjectFile(t, dir, businessSeedRel))
	assert.Equal(t, "package business\n// custom\n", readProjectFile(t, dir, "internal/business/jwt.go"))

	loaded, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.NotContains(t, loaded.GeneratedFiles, businessSeedRel)
	assert.NotContains(t, loaded.GeneratedFileSHA256, businessSeedRel)
}

func TestUpgradeHealsMissingBusinessSeed(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	seedPath := filepath.Join(dir, filepath.FromSlash(businessSeedRel))
	require.NoError(t, os.Remove(seedPath))
	stubUpgradeVerify(t, nil)

	result, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Contains(t, result.Changed, businessSeedRel)
	require.FileExists(t, seedPath)
	assert.Contains(t, readProjectFile(t, dir, businessSeedRel), "func Register(")

	loaded, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.NotContains(t, loaded.GeneratedFiles, businessSeedRel)
	assert.NotContains(t, loaded.GeneratedFileSHA256, businessSeedRel)

	repeated, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Empty(t, repeated.Changed)
	assert.Equal(t, upgradeplan.StatusUpToDate, repeated.Report.Status())
}

func TestUpgradeHealsMissingSeedForLegacyV4AndV5(t *testing.T) {
	t.Run("v5", func(t *testing.T) {
		dir := generateForTest(t, NewOptions{Template: "minimal"})
		seedPath := filepath.Join(dir, filepath.FromSlash(businessSeedRel))
		require.NoError(t, os.Remove(seedPath))
		writeProjectFile(t, dir, "internal/business/custom.go", "package business\n// existing user code\n")
		doc, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		doc.UserOwned = nil
		require.NoError(t, manifest.Write(filepath.Join(dir, ".jimu", "manifest.json"), doc))
		stubUpgradeVerify(t, nil)

		_, err = ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
		require.NoError(t, err)
		require.FileExists(t, seedPath)
		assert.Equal(t, "package business\n// existing user code\n", readProjectFile(t, dir, "internal/business/custom.go"))
		loaded, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		assert.Contains(t, loaded.UserOwned, "internal/business/")
		assert.NotContains(t, loaded.GeneratedFiles, businessSeedRel)
	})
	t.Run("v4", func(t *testing.T) {
		dir := generateForTest(t, NewOptions{Template: "minimal"})
		seedPath := filepath.Join(dir, filepath.FromSlash(businessSeedRel))
		require.NoError(t, os.Remove(seedPath))
		writeProjectFile(t, dir, "internal/business/custom.go", "package business\n// existing user code\n")
		downgradeManifestToV4(t, dir)
		stubUpgradeVerify(t, nil)

		_, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
		require.NoError(t, err)
		require.FileExists(t, seedPath)
		assert.Equal(t, "package business\n// existing user code\n", readProjectFile(t, dir, "internal/business/custom.go"))
		loaded, err := workspace.LoadProjectManifest(dir)
		require.NoError(t, err)
		assert.Equal(t, manifest.CurrentSchemaVersion, loaded.SchemaVersion)
		assert.Contains(t, loaded.UserOwned, "internal/business/")
		assert.NotContains(t, loaded.GeneratedFiles, businessSeedRel)
	})
}

func TestUpgradeSeedConflictFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		block func(t *testing.T, dir string)
	}{
		{
			name: "seed path is a directory",
			block: func(t *testing.T, dir string) {
				seedPath := filepath.Join(dir, filepath.FromSlash(businessSeedRel))
				require.NoError(t, os.Remove(seedPath))
				require.NoError(t, os.Mkdir(seedPath, 0o755))
			},
		},
		{
			name: "parent path is a regular file",
			block: func(t *testing.T, dir string) {
				businessDir := filepath.Join(dir, "internal", "business")
				require.NoError(t, os.RemoveAll(businessDir))
				require.NoError(t, os.WriteFile(businessDir, []byte("not a directory\n"), 0o644))
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := generateForTest(t, NewOptions{Template: "minimal"})
			tc.block(t, dir)
			before := hashTree(t, dir)

			plan, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
			require.NoError(t, err)
			entry := upgradeEntry(t, plan.Report, businessSeedRel)
			assert.Equal(t, upgradeplan.Conflict, entry.Category)
			assert.Equal(t, upgradeplan.ActionKeep, entry.Action)
			assert.Equal(t, upgradeplan.StatusConflict, plan.Report.Status())

			stubUpgradeVerify(t, nil)
			_, err = ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
			require.ErrorIs(t, err, ErrUpgradeConflicts)
			assert.Equal(t, before, hashTree(t, dir))
		})
	}
}

func TestUpgradeSeedHealingRollsBackOnVerifyFailure(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	seedPath := filepath.Join(dir, filepath.FromSlash(businessSeedRel))
	require.NoError(t, os.Remove(seedPath))
	before := hashTree(t, dir)
	stubUpgradeVerify(t, errors.New("generated test failed"))

	_, err := ApplyUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.ErrorContains(t, err, "verify upgraded project")
	require.ErrorContains(t, err, "generated test failed")
	assert.NoFileExists(t, seedPath)
	assert.Equal(t, before, hashTree(t, dir))
}

func TestUpgradeRejectsRetiredTemplates(t *testing.T) {
	for _, template := range []string{"basic-api", "auth-api"} {
		t.Run(template, func(t *testing.T) {
			dir := writeManifestWithTemplate(t, template)
			before := hashTree(t, dir)
			_, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot()})
			require.ErrorIs(t, err, ErrRetiredTemplate)
			require.Contains(t, err.Error(), template)
			require.Contains(t, err.Error(), "--profile=")
			require.Equal(t, before, hashTree(t, dir), "retired template must not write")
		})
	}
}
