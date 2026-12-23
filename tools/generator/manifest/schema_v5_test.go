package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func validV5Document() Document {
	return validDocument()
}

func loadFixtureRaw(t *testing.T, name string) legacyDocument {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	var doc legacyDocument
	require.NoError(t, json.Unmarshal(content, &doc))
	return doc
}

func capabilityFactBase(doc Document, name string) []string {
	for _, capability := range doc.Capabilities {
		if capability.Name == name {
			return capability.BaseServices
		}
	}
	return nil
}

func TestV4ManifestConvertsToV5Services(t *testing.T) {
	raw := loadFixtureRaw(t, "v4-auth.json")
	got, err := decodeV4ToV5(raw)
	require.NoError(t, err)
	require.Equal(t, 5, got.SchemaVersion)
	require.Equal(t, CompositionContractVersion, got.Composition.ContractVersion)
	require.Equal(t, []string{"db", "redis"}, got.Composition.BaseServices)
	require.Empty(t, got.Selection.Services)
	require.Equal(t, []string{"db"}, capabilityFactBase(got, "user"))
	require.Empty(t, got.UserOwned)

	loaded, err := Load(filepath.Join("testdata", "v4-auth.json"))
	require.NoError(t, err)
	require.Equal(t, CurrentSchemaVersion, loaded.SchemaVersion)
	require.Equal(t, []string{"db", "redis"}, loaded.Composition.BaseServices)
	require.Equal(t, []string{"db"}, capabilityFactBase(loaded, "user"))
	require.Empty(t, loaded.Selection.Services)
}

func TestV4StorageS3DriverAddsBaseService(t *testing.T) {
	doc := legacyDocumentFrom(validDocument())
	doc.SchemaVersion = SchemaVersionV4
	doc.Selection.Capabilities = []string{"storage"}
	doc.Selection.Drivers = map[string][]string{"storage": {"s3"}}
	doc.Composition.ContractVersion = LegacyCompositionContractVersion
	doc.Composition.Requested = []string{"storage"}
	doc.Composition.Resolved = []string{"storage"}
	doc.Composition.Drivers = map[string][]string{"storage": {"s3"}}
	doc.Capabilities = []legacyCapability{{Name: "storage", RuntimeServices: []string{}}}
	generation := GenerationDefaults(Document{})
	doc.Generation = &generation

	got, err := Load(writeLegacyFixture(t, doc))
	require.NoError(t, err)
	require.Equal(t, []string{"s3"}, capabilityFactBase(got, "storage"))
	require.Equal(t, []string{"s3"}, got.Composition.BaseServices)
	require.Empty(t, got.Selection.Services)
}

func TestV4StorageLocalDoesNotAddS3(t *testing.T) {
	doc := legacyDocumentFrom(validDocument())
	doc.SchemaVersion = SchemaVersionV4
	doc.Selection.Capabilities = []string{"storage"}
	doc.Selection.Drivers = map[string][]string{"storage": {"local"}}
	doc.Composition.ContractVersion = LegacyCompositionContractVersion
	doc.Composition.Requested = []string{"storage"}
	doc.Composition.Resolved = []string{"storage"}
	doc.Composition.Drivers = map[string][]string{"storage": {"local"}}
	doc.Capabilities = []legacyCapability{{Name: "storage", RuntimeServices: []string{}}}
	generation := GenerationDefaults(Document{})
	doc.Generation = &generation

	got, err := Load(writeLegacyFixture(t, doc))
	require.NoError(t, err)
	require.Empty(t, capabilityFactBase(got, "storage"))
	require.Empty(t, got.Composition.BaseServices)
}

func TestV5RejectsUnknownBaseService(t *testing.T) {
	doc := validV5Document()
	doc.Composition.BaseServices = []string{"bogus"}
	require.ErrorContains(t, Validate(doc), "base_services")
}

func TestV5RejectsUnsortedServices(t *testing.T) {
	doc := validV5Document()
	doc.Selection.Services = []string{"s3", "db:mysql"}
	require.ErrorContains(t, Validate(doc), "selection.services")
}

func TestV5RejectsNonCanonicalServiceSpec(t *testing.T) {
	doc := validV5Document()
	doc.Selection.Services = []string{"db"}
	require.ErrorContains(t, Validate(doc), "selection.services")
}

func TestV5RejectsUnsortedCapabilityBaseServices(t *testing.T) {
	doc := validV5Document()
	doc.Capabilities = []Capability{{Name: "user", BaseServices: []string{"redis", "db"}}}
	require.ErrorContains(t, Validate(doc), "capabilities[0].base_services")
}

func TestV5RejectsCompositionBaseServicesMismatch(t *testing.T) {
	doc := validV5Document()
	doc.Selection.Services = []string{"db:mysql"}
	require.ErrorContains(t, Validate(doc), "composition.base_services")

	doc = validV5Document()
	doc.Composition.BaseServices = []string{"db"}
	require.ErrorContains(t, Validate(doc), "composition.base_services")
}

func TestV5RejectsDirtyUserOwnedPath(t *testing.T) {
	doc := validV5Document()
	doc.UserOwned = []string{"../outside/"}
	require.ErrorContains(t, Validate(doc), "user_owned")

	doc = validV5Document()
	doc.UserOwned = []string{"internal//business/"}
	require.ErrorContains(t, Validate(doc), "user_owned")

	doc = validV5Document()
	doc.UserOwned = []string{"./internal/business/"}
	require.ErrorContains(t, Validate(doc), "user_owned")
}

func TestIsUserOwnedRespectsCleanPathBoundaries(t *testing.T) {
	prefixes := []string{"internal/business/"}
	require.True(t, IsUserOwned("internal/business/business.go", prefixes))
	require.True(t, IsUserOwned("internal/business/sub/helper.go", prefixes))
	require.True(t, IsUserOwned("internal/business", prefixes))
	require.True(t, IsUserOwned("./internal/business/business.go", prefixes))
	require.False(t, IsUserOwned("internal/business-other/main.go", prefixes))
	require.False(t, IsUserOwned("internal/businesslike.go", prefixes))
	require.False(t, IsUserOwned("internal/business/../other.go", prefixes))
	require.False(t, IsUserOwned("../internal/business/business.go", prefixes))
	require.True(t, IsUserOwned("internal/business/business.go", []string{"internal/business"}))
}

func TestV5SelectionServicesDeriveBaseServices(t *testing.T) {
	doc := validV5Document()
	doc.Selection.Services = []string{"db:postgres", "redis", "s3"}
	doc.Composition.BaseServices = []string{"db", "redis", "s3"}
	require.NoError(t, Validate(doc))

	path := filepath.Join(t.TempDir(), "manifest.json")
	require.NoError(t, Write(path, doc))
	loaded, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, []string{"db:postgres", "redis", "s3"}, loaded.Selection.Services)
	require.Equal(t, []string{"db", "redis", "s3"}, loaded.Composition.BaseServices)
}

func TestV5WriterOnly(t *testing.T) {
	doc := validDocument()
	doc.SchemaVersion = SchemaVersionV4
	path := filepath.Join(t.TempDir(), "manifest.json")
	require.ErrorContains(t, Write(path, doc), "schema version")
	_, err := CanonicalJSON(doc)
	require.ErrorContains(t, err, "schema version")
}

func TestV5UserOwnedRoundTrip(t *testing.T) {
	doc := validDocument()
	doc.UserOwned = []string{"internal/business/"}
	path := filepath.Join(t.TempDir(), "manifest.json")
	require.NoError(t, Write(path, doc))
	loaded, err := Load(path)
	require.NoError(t, err)
	require.Equal(t, []string{"internal/business/"}, loaded.UserOwned)
}
