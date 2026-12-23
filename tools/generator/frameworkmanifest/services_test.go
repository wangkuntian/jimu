package frameworkmanifest

import (
	"testing"

	"jimu/internal/contract"
	"jimu/tools/generator/manifest"

	"github.com/stretchr/testify/require"
)

func resolveForTest(t *testing.T, req Request) ServiceSelection {
	t.Helper()
	_, plan := exportFor(t, req)
	base := map[contract.BaseService]bool{}
	for _, service := range plan.BaseServices {
		base[contract.BaseService(service)] = true
	}
	return ServiceSelection{Explicit: plan.Services, Base: base, DBDialect: plan.DBDialect}
}

func TestParseServicesCanonical(t *testing.T) {
	got, err := ParseServices("s3,redis,db:postgres,redis", "")
	require.NoError(t, err)
	require.Equal(t, []string{"db:postgres", "redis", "s3"}, got)

	bare, err := ParseServices("db", "")
	require.NoError(t, err)
	require.Equal(t, []string{"db:mysql"}, bare)
}

func TestParseServicesRejectsUnknownAndConflictingDB(t *testing.T) {
	_, err := ParseServices("mysql", "")
	require.ErrorContains(t, err, "unknown service")
	require.ErrorContains(t, err, "db:postgres")

	_, err = ParseServices("db:mysql,db:postgres", "")
	require.ErrorContains(t, err, "db")

	_, err = ParseServices("redis,", "")
	require.ErrorContains(t, err, "empty")
}

func TestDBFlagAliasAndConflict(t *testing.T) {
	explicit, err := ParseServices("", "postgres")
	require.NoError(t, err)
	require.Equal(t, []string{"db:postgres"}, explicit)

	explicit, err = ParseServices("", "mariadb")
	require.NoError(t, err)
	require.Equal(t, []string{"db:mysql"}, explicit)

	_, err = ParseServices("db:mysql", "postgres")
	require.ErrorContains(t, err, "db")
}

func TestEffectiveBaseServicesUnion(t *testing.T) {
	got := resolveForTest(t, Request{With: "cache:memory", Services: "redis", Module: "example.com/app"})
	require.Equal(t, map[contract.BaseService]bool{contract.BaseServiceRedis: true}, got.Base)
	require.Equal(t, []string{"redis"}, got.Explicit)
}

func TestServicesOnlyBaseSelection(t *testing.T) {
	_, plan := exportFor(t, Request{Services: "db:mysql,redis", Module: "example.com/app"})
	require.Equal(t, []string{"db", "redis"}, plan.BaseServices)
	require.Equal(t, "mysql", plan.DBDialect)
	require.Equal(t, []string{"db:mysql", "redis"}, plan.Services)
}

func TestServicesOnlyShapeDefaultsToApp(t *testing.T) {
	doc, plan := exportFor(t, Request{Services: "db:postgres", Module: "example.com/app"})
	require.Equal(t, "app", doc.Selection.Shape)
	require.Equal(t, "app", doc.Report.Name)
	require.Empty(t, doc.Selection.Template)
	require.Equal(t, "experimental", plan.Support)
	require.Equal(t, "postgres", plan.DBDialect)
	require.NotNil(t, doc.Generation)
	require.Empty(t, doc.Generation.Deploy, "services-only inherits minimal generation defaults")
	require.Equal(t, manifest.GenerationRuntimeLean, doc.Generation.Runtime)
}

func TestWithDBServiceTokenRejected(t *testing.T) {
	_, err := Export(Request{With: "redis", Module: "example.com/app", Root: repoRootForSupportTest(t)})
	require.ErrorContains(t, err, "unknown capability")
	require.ErrorContains(t, err, "--services")
}

func TestRedundantServiceAndDBDialectKeepPresetSupport(t *testing.T) {
	doc, plan := exportFor(t, Request{Template: "auth", Services: "redis", DBDriver: "mysql", Module: "example.com/app"})
	require.NotEqual(t, "experimental", plan.Support)
	require.Equal(t, "auth", doc.Selection.Template)
	require.Equal(t, []string{"db", "redis"}, plan.BaseServices)

	doc2, plan2 := exportFor(t, Request{Template: "auth", Services: "db:postgres", Module: "example.com/app"})
	require.Equal(t, "experimental", plan2.Support)
	require.Empty(t, doc2.Selection.Template)
	require.Equal(t, "postgres", plan2.DBDialect)
}
