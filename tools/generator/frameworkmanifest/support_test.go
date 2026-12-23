package frameworkmanifest

import (
	"testing"

	"jimu/tools/generator/manifest"

	"github.com/stretchr/testify/require"
)

func exportFor(t *testing.T, req Request) (manifest.Document, Resolution) {
	t.Helper()
	if req.Root == "" {
		req.Root = repositoryRoot(t)
	}
	doc, res, err := ExportDetailed(req)
	require.NoError(t, err)
	return doc, res
}

func ResolveGenerationFor(t *testing.T, req Request) manifest.Generation {
	t.Helper()
	doc, _ := exportFor(t, req)
	require.NotNil(t, doc.Generation)
	return *doc.Generation
}

func TestPresetWithIsAdditive(t *testing.T) {
	doc, plan := exportFor(t, Request{Template: "auth", With: "mfa", Module: "example.com/app"})
	require.Contains(t, doc.Selection.Capabilities, "mfa")
	require.Empty(t, doc.Selection.Template)
	require.Empty(t, doc.Selection.TemplateVersion)
	require.Equal(t, "experimental", plan.Support)
}

func TestEquivalentWithMatchesOfficialSupport(t *testing.T) {
	doc, plan := exportFor(t, Request{With: "user,access,auth", Module: "example.com/app"})
	require.Equal(t, "auth", doc.Selection.Template)
	require.NotEqual(t, "experimental", plan.Support)
	require.Equal(t, "certified", plan.Support)
}

func TestDuplicateCapabilityInWithIsRejected(t *testing.T) {
	_, err := Export(Request{With: "cache:redis,cache:memory", Module: "example.com/app", Root: repoRootForSupportTest(t)})
	require.ErrorContains(t, err, "duplicate")
}

func TestDuplicateBareCapabilityInWithIsRejected(t *testing.T) {
	_, err := Export(Request{With: "user,user", Module: "example.com/app", Root: repoRootForSupportTest(t)})
	require.ErrorContains(t, err, "duplicate")
}

func TestAuthGenerationDefaultsStayAuthLike(t *testing.T) {
	gen := ResolveGenerationFor(t, Request{Preset: "auth", With: "mfa", Module: "example.com/app"})
	require.Equal(t, []string{"compose"}, gen.Deploy)
	require.Equal(t, manifest.GenerationCLIUIBoth, gen.CLIUI)
	require.Equal(t, manifest.GenerationCLIFull, gen.CLI)
}

func TestMinimalPresetWithCapabilityPromotesRuntime(t *testing.T) {
	gen := ResolveGenerationFor(t, Request{Preset: "minimal", With: "cache:redis", Module: "example.com/app"})
	require.Equal(t, manifest.GenerationRuntimeStandard, gen.Runtime)
	require.Empty(t, gen.Deploy)
	require.Equal(t, manifest.GenerationCLIUIDirect, gen.CLIUI)
}

func TestWithOnlyUsesExpertGenerationDefaults(t *testing.T) {
	gen := ResolveGenerationFor(t, Request{With: "apidocs", Module: "example.com/app"})
	require.Equal(t, manifest.GenerationCLIUIBoth, gen.CLIUI)
	require.Equal(t, manifest.GenerationToolsAll, gen.ToolsMode)
	require.Len(t, gen.Deploy, 4)
}

func TestOfficialPresetsKeepSupportAndTemplateIdentity(t *testing.T) {
	for _, tc := range []struct {
		preset   string
		support  string
		template string
	}{
		{preset: "minimal", support: "official", template: "minimal"},
		{preset: "auth", support: "official", template: "auth"},
		{preset: "full", support: "validated", template: "full"},
	} {
		t.Run(tc.preset, func(t *testing.T) {
			doc, res := exportFor(t, Request{Preset: tc.preset, Module: "example.com/" + tc.preset})
			require.Equal(t, tc.support, doc.Selection.Support)
			require.Equal(t, tc.template, doc.Selection.Template)
			require.Equal(t, manifest.TemplateContractVersion, doc.Selection.TemplateVersion)
			require.NotEqual(t, "experimental", res.Support)
		})
	}
}

func TestAuthSupportKeySensitiveToDialect(t *testing.T) {
	doc, res := exportFor(t, Request{Preset: "auth", DBDriver: "postgres", Module: "example.com/auth-pg"})
	require.Equal(t, "experimental", res.Support)
	require.Empty(t, doc.Selection.Template)
}

func TestPresetWithExistingCapabilityKeepsBaselineDriverUnlessOverridden(t *testing.T) {
	doc, _ := exportFor(t, Request{Preset: "auth", With: "auth", Module: "example.com/app"})
	require.Equal(t, []string{"redis"}, doc.Selection.Drivers["auth"])
	require.Equal(t, "auth", doc.Selection.Template)

	doc, _ = exportFor(t, Request{Preset: "auth", With: "auth:memory", Module: "example.com/app"})
	require.Equal(t, []string{"memory"}, doc.Selection.Drivers["auth"])
	require.Empty(t, doc.Selection.Template)
}

func repoRootForSupportTest(t *testing.T) string {
	t.Helper()
	return repositoryRoot(t)
}
