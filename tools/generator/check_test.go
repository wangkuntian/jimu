package generator

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	upgradeplan "jimu/tools/generator/upgrade"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckProjectFastReportsHealthyLifecycleAndIsReadOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "minimal", Module: "example.com/proj",
	})
	require.NoError(t, err)
	before := hashTree(t, dir)

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.Equal(t, CheckStatusPassed, result.Status())
	assert.False(t, result.HasErrors())
	assert.False(t, result.HasWarnings())
	assert.NotEmpty(t, result.ManagedFiles)
	for _, file := range result.ManagedFiles {
		assert.Equal(t, ManagedFileClean, file.Status, file.Path)
	}
	require.NotNil(t, result.Upgrade)
	assert.Equal(t, string(upgradeplan.StatusUpToDate), result.Upgrade.Status)
	assert.NotEmpty(t, result.Upgrade.TargetVersion)
	assert.NotEmpty(t, result.Upgrade.TargetTemplateVersion)
	assert.NotEmpty(t, result.NextActions)
	assert.Equal(t, before, hashTree(t, dir), "fast check must not write the project")
}

func TestCheckProjectFastWarnsOnManagedDriftWithoutFailing(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal", Deploy: "compose"})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "deploy", "docker", "Dockerfile"), []byte("local change\n"), 0o644))
	require.NoError(t, os.Remove(filepath.Join(dir, "Makefile")))
	before := hashTree(t, dir)

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.False(t, result.HasErrors())
	assert.True(t, result.HasWarnings())
	assert.Contains(t, diagnosticCodes(result), "managed_file_modified")
	assert.Contains(t, diagnosticCodes(result), "managed_file_missing")
	assert.Contains(t, diagnosticCodes(result), "upgrade_conflict")
	assert.Equal(t, ManagedFileModified, managedFile(result, "deploy/docker/Dockerfile").Status)
	assert.Equal(t, ManagedFileMissing, managedFile(result, "Makefile").Status)
	assert.Equal(t, before, hashTree(t, dir), "drift warnings must not write the project")
}

func TestCheckIgnoresUserOwnedDrift(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	_, err := newProjectForTest(t, NewOptions{
		Dir: dir, Template: "minimal", Module: "example.com/proj",
	})
	require.NoError(t, err)
	edited := readProjectFile(t, dir, businessSeedRel) + "\n// user edit\n"
	writeProjectFile(t, dir, businessSeedRel, edited)
	writeProjectFile(t, dir, "internal/business/jwt.go", "package business\n// custom\n")
	before := hashTree(t, dir)

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.Equal(t, CheckStatusPassed, result.Status(), "diagnostics: %#v", result.Diagnostics)
	assert.Empty(t, result.Diagnostics)
	for _, file := range result.ManagedFiles {
		assert.False(t, strings.HasPrefix(file.Path, "internal/business/"), "user-owned path reported as managed: %s", file.Path)
	}
	require.NotNil(t, result.Upgrade)
	assert.Equal(t, string(upgradeplan.StatusUpToDate), result.Upgrade.Status)
	assert.Equal(t, before, hashTree(t, dir), "check must stay read-only")
}

func TestCheckReportsMissingBusinessSeed(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	require.NoError(t, os.Remove(filepath.Join(dir, filepath.FromSlash(businessSeedRel))))

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.Equal(t, CheckStatusWarnings, result.Status())
	assert.Contains(t, diagnosticCodes(result), "user_owned_seed_missing")
	for _, file := range result.ManagedFiles {
		assert.NotEqual(t, businessSeedRel, file.Path)
	}
	require.NotNil(t, result.Upgrade)
	assert.Equal(t, string(upgradeplan.StatusUpgradeAvailable), result.Upgrade.Status)
	assert.True(t, slices.ContainsFunc(result.Upgrade.Entries, func(entry upgradeplan.Entry) bool {
		return entry.Path == businessSeedRel && entry.Category == upgradeplan.New && entry.Action == upgradeplan.ActionInstall
	}))
}

func TestCheckProjectFastReportsOldFixtureUpgradeTargetWithoutWriting(t *testing.T) {
	fixture := upgradeFixtureCases[0]
	dir := prepareUpgradeFixture(t, fixture, "lifecycle-check")
	before := hashTree(t, dir)

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.False(t, result.HasErrors())
	require.NotNil(t, result.Upgrade)
	assert.Equal(t, string(upgradeplan.StatusUpgradeAvailable), result.Upgrade.Status)
	assert.NotEqual(t, "v0.5.0", result.Upgrade.TargetVersion)
	assert.NotEmpty(t, result.Upgrade.Entries)
	assert.True(t, slices.ContainsFunc(result.NextActions, func(action string) bool {
		return strings.Contains(action, "upgrade") && strings.Contains(action, "--check")
	}))
	assert.Equal(t, before, hashTree(t, dir), "upgrade availability must not write the project")
}

func TestCheckProjectReturnsStructuredManifestFailure(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".jimu"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".jimu", "manifest.json"), []byte("{"), 0o644))

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.Equal(t, CheckStatusFailed, result.Status())
	assert.True(t, result.HasErrors())
	assert.Contains(t, diagnosticCodes(result), "manifest_invalid")
	require.NotNil(t, result.Upgrade)
	assert.NotEmpty(t, result.Upgrade.TargetVersion)
}

func TestCheckProjectDeepFailureIsReadOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("runs deep check build/test; skipped in -short")
	}
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	testPath := filepath.Join(dir, "internal", "platform", "health", "health_deep_failure_test.go")
	require.NoError(t, os.WriteFile(testPath, []byte("package health\n\nimport \"testing\"\n\nfunc TestHealthDeepFailure(t *testing.T) { t.Fatal(\"intentional deep failure\") }\n"), 0o644))
	before := hashTree(t, dir)

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot(), Deep: true})
	require.NoError(t, err)
	assert.Equal(t, CheckStatusFailed, result.Status())
	require.NotNil(t, result.Deep)
	assert.True(t, result.Deep.Enabled)
	assert.False(t, result.Deep.Passed)
	assert.Contains(t, diagnosticCodes(result), "deep_test_failed")
	assert.Equal(t, before, hashTree(t, dir), "deep check must not write the project, even on failure")
}

func TestCheckProjectDeepSupportsCertifiedTemplates(t *testing.T) {
	if testing.Short() {
		t.Skip("runs deep check build/test; skipped in -short")
	}
	for _, template := range []string{"minimal", "auth"} {
		t.Run(template, func(t *testing.T) {
			// 两个子用例各自生成独立临时目录、独立 go build/test，没有共享状态；
			// 串行时这条用例是 generator 包里最重的一条（~66s），并行后减半。
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "proj")
			_, err := newProjectForTest(t, NewOptions{
				Dir: dir, Template: template, Module: "example.com/proj",
			})
			require.NoError(t, err)
			before := hashTree(t, dir)

			result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot(), Deep: true})
			require.NoError(t, err)
			assert.Equal(t, CheckStatusPassed, result.Status(), "diagnostics: %#v", result.Diagnostics)
			require.NotNil(t, result.Deep)
			assert.True(t, result.Deep.Passed)
			if assert.Len(t, result.Deep.Steps, 3) {
				assert.Equal(t, []string{"config", "build", "test"}, []string{
					result.Deep.Steps[0].Name,
					result.Deep.Steps[1].Name,
					result.Deep.Steps[2].Name,
				})
			}
			assert.Equal(t, before, hashTree(t, dir), "deep check must be read-only")
		})
	}
}

func TestYAMLKeyPathsIncludesSequenceMappingKeys(t *testing.T) {
	paths := yamlKeyPaths([]byte("queue:\n  kafka:\n    - brokers: [\"k:9092\"]\nstorage:\n  - bucket: demo\n"))
	require.True(t, paths["queue.kafka.brokers"])
	require.True(t, paths["storage.bucket"])
}

func TestLegacyConfigKeyDiagnostic(t *testing.T) {
	dir := generateForTest(t, NewOptions{Template: "minimal"})
	config := filepath.Join(dir, "configs", "app.yaml")
	content, err := os.ReadFile(config)
	require.NoError(t, err)
	legacy := `
queue:
  kafka:
    brokers: ["legacy:9092"]
  rabbitmq:
    url: "amqp://legacy"
storage:
  endpoint: "http://legacy:9000"
  region: "us-east-1"
  bucket: "legacy"
  access_key: "legacy-key"
  secret_key: "legacy-secret"
  path_style: true
`
	updated := append(slices.Clone(content), []byte(legacy)...)
	require.NoError(t, os.WriteFile(config, updated, 0o644))
	before := hashTree(t, dir)

	result, err := CheckProject(CheckOptions{Dir: dir, From: FrameworkRoot()})
	require.NoError(t, err)
	assert.False(t, result.HasErrors())
	assert.True(t, result.HasWarnings())
	legacyDiagnostics := slices.DeleteFunc(slices.Clone(result.Diagnostics), func(diagnostic CheckDiagnostic) bool {
		return diagnostic.Code != "legacy_config_key"
	})
	require.Len(t, legacyDiagnostics, len(legacyConfigKeys))
	for _, diagnostic := range legacyDiagnostics {
		assert.Equal(t, CheckSeverityWarning, diagnostic.Severity)
		assert.Equal(t, "configs/app.yaml", diagnostic.Path)
	}
	assert.True(t, slices.ContainsFunc(legacyDiagnostics, func(diagnostic CheckDiagnostic) bool {
		return strings.Contains(diagnostic.Message, "queue.kafka.brokers") &&
			strings.Contains(diagnostic.Fix, "kafka.brokers")
	}))
	assert.True(t, slices.ContainsFunc(legacyDiagnostics, func(diagnostic CheckDiagnostic) bool {
		return strings.Contains(diagnostic.Message, "storage.bucket") &&
			strings.Contains(diagnostic.Fix, "s3.bucket")
	}))
	assert.Equal(t, before, hashTree(t, dir), "legacy config diagnostics must not rewrite user config")

	plan, err := PlanUpgrade(UpgradeOptions{Dir: dir, From: FrameworkRoot(), NoTidy: true})
	require.NoError(t, err)
	assert.Len(t, plan.Diagnostics, len(legacyConfigKeys))
	assert.Equal(t, before, hashTree(t, dir), "upgrade planning must not rewrite legacy config keys")
}

func diagnosticCodes(result *CheckResult) []string {
	codes := make([]string, 0, len(result.Diagnostics))
	for _, diagnostic := range result.Diagnostics {
		codes = append(codes, diagnostic.Code)
	}
	return codes
}

func managedFile(result *CheckResult, path string) ManagedFile {
	index := slices.IndexFunc(result.ManagedFiles, func(file ManagedFile) bool {
		return file.Path == path
	})
	if index == -1 {
		return ManagedFile{}
	}
	return result.ManagedFiles[index]
}
