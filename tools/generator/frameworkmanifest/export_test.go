package frameworkmanifest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"jimu/internal/contract"
	"jimu/internal/profiles/minimal"
	"jimu/tools/generator/manifest"

	"github.com/stretchr/testify/require"
)

func TestShapeCapabilitiesFollowProfileAssemblyOrder(t *testing.T) {
	root := repositoryRoot(t)
	selected, err := resolveSelection(root, Request{Root: root, Profile: "minimal"})
	if err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, capability := range shapeCapabilities(selected) {
		got = append(got, capability["Capability"].(string))
	}

	want := make([]string, 0, len(minimal.Assembly().Capabilities))
	for _, capability := range minimal.Assembly().Capabilities {
		want = append(want, capability.Descriptor.Name)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("shape capability order = %v, want profile assembly order %v", got, want)
	}
}

func TestExportMinimalIsDeterministic(t *testing.T) {
	root := repositoryRoot(t)
	req := Request{Root: root, Profile: "minimal", Module: "example.com/minimal"}
	first, err := Export(req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Export(req)
	if err != nil {
		t.Fatal(err)
	}
	one, err := manifest.CanonicalJSON(first)
	if err != nil {
		t.Fatal(err)
	}
	two, err := manifest.CanonicalJSON(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(one, two) {
		t.Fatal("repeated minimal exports are not byte-identical")
	}
	if first.Digest == "" || first.Digest != second.Digest {
		t.Fatalf("repeated exports have different digests: %q and %q", first.Digest, second.Digest)
	}
	assertNoAbsolutePath(t, one)
	if got := first.Selection.Profile; got != "minimal" {
		t.Fatalf("profile = %q, want minimal", got)
	}
	if first.Selection.Template != "" || first.Selection.TemplateVersion != "" {
		t.Fatalf("internal profile selection unexpectedly records a template: %#v", first.Selection)
	}
	if len(first.Selection.Capabilities) == 0 {
		t.Fatal("minimal export has no selected capabilities")
	}
}

func TestExportWithUsesHardDependencyClosureAndDriverSelection(t *testing.T) {
	doc, err := Export(Request{Root: repositoryRoot(t), With: "user,access,queue", Shape: "app", Module: "example.com/with"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Selection.Profile != "" || doc.Selection.Shape != "app" {
		t.Fatalf("selection = %#v, want app shape without profile", doc.Selection)
	}
	if doc.Selection.Support != "experimental" || doc.Selection.Template != "" || doc.Selection.TemplateVersion != "" {
		t.Fatalf("selection support/template = %#v, want experimental without template", doc.Selection)
	}
	for _, name := range []string{"user", "access", "queue"} {
		if !contains(doc.Selection.Capabilities, name) {
			t.Errorf("selection does not contain %q: %v", name, doc.Selection.Capabilities)
		}
	}
	foundTenant := false
	for _, capability := range doc.Capabilities {
		if capability.Name == "tenant" && capability.MigrationOnly {
			foundTenant = true
		}
	}
	if !foundTenant {
		t.Fatal("manifest does not record tenant as a migration-only capability")
	}
	if got := doc.Selection.Drivers["queue"]; len(got) != 1 || got[0] != "redis" {
		t.Fatalf("queue drivers = %v, want [redis]", got)
	}
	if len(doc.Copy) == 0 || len(doc.Templates) == 0 || len(doc.Merges) == 0 {
		t.Fatalf("manifest actions are incomplete: copy=%d templates=%d merges=%d", len(doc.Copy), len(doc.Templates), len(doc.Merges))
	}
}

func TestExportRejectsInvalidSelection(t *testing.T) {
	root := repositoryRoot(t)
	for name, req := range map[string]Request{
		"template and preset":  {Root: root, Template: "minimal", Preset: "minimal", Module: "example.com/x"},
		"template and profile": {Root: root, Template: "minimal", Profile: "minimal", Module: "example.com/x"},
		"unknown template":     {Root: root, Template: "ghost", Module: "example.com/x"},
		"invalid shape":        {Root: root, With: "user", Shape: "../bad", Module: "example.com/x"},
		"invalid preset shape": {Root: root, Preset: "auth", Shape: "../bad", Module: "example.com/x"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Export(req); err == nil {
				t.Fatal("Export() succeeded, want validation error")
			}
		})
	}
}

func TestExportManifestValidates(t *testing.T) {
	doc, err := Export(Request{Root: repositoryRoot(t), Profile: "minimal", Module: "example.com/minimal"})
	if err != nil {
		t.Fatal(err)
	}
	if err := manifest.Validate(doc); err != nil {
		t.Fatalf("exported manifest is invalid: %v", err)
	}
	if got, err := manifest.Digest(doc); err != nil || got != doc.Digest {
		t.Fatalf("exported digest mismatch: got=%q err=%v want=%q", got, err, doc.Digest)
	}
}

func TestExportCarriesPreflightFacts(t *testing.T) {
	doc, err := Export(Request{Root: repositoryRoot(t), Profile: "minimal", Module: "example.com/minimal"})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]manifest.Capability{}
	for _, capability := range doc.Capabilities {
		byName[capability.Name] = capability
	}
	auth := byName["auth"]
	if auth.ProtectedHTTPMiddleware != "primary" {
		t.Fatalf("auth protected middleware = %q, want primary", auth.ProtectedHTTPMiddleware)
	}
	if got := auth.BaseServices; len(got) != 2 || got[0] != "db" || got[1] != "redis" {
		t.Fatalf("auth base services = %v, want [db redis]", got)
	}
	user := byName["user"]
	if got := user.MigrationSchemaDeps; len(got) != 1 || got[0] != "tenant" {
		t.Fatalf("user migration schema deps = %v, want [tenant]", got)
	}
}

func TestExportDefaultsToMinimalPreset(t *testing.T) {
	doc, err := Export(Request{Root: repositoryRoot(t), Module: "example.com/basic"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Selection.Template != "minimal" || doc.Selection.TemplateVersion != manifest.TemplateContractVersion || doc.Selection.Support != "official" {
		t.Fatalf("selection = %#v, want official minimal preset", doc.Selection)
	}
	if doc.Composition == nil || doc.Composition.Support != manifest.CompositionSupportCertified {
		t.Fatalf("composition = %#v, want certified minimal preset", doc.Composition)
	}
	if len(doc.Composition.Requested) != 0 || len(doc.Composition.Resolved) != 0 {
		t.Fatalf("minimal composition = %#v, want empty selection", doc.Composition)
	}
	if doc.Generation.Runtime != manifest.GenerationRuntimeLean {
		t.Fatalf("minimal runtime = %q, want lean", doc.Generation.Runtime)
	}
	if doc.Framework.Commit == "" {
		t.Fatal("minimal manifest has an empty framework commit")
	}
}

func TestExportAuthAPITemplateIsOfficialStandaloneSelection(t *testing.T) {
	doc, err := Export(Request{Root: repositoryRoot(t), Template: "auth", Module: "example.com/auth"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Selection.Template != "auth" || doc.Selection.TemplateVersion != manifest.TemplateContractVersion || doc.Selection.Support != "official" {
		t.Fatalf("selection = %#v, want official auth-api", doc.Selection)
	}
	if doc.Composition == nil || doc.Composition.Support != manifest.CompositionSupportCertified {
		t.Fatalf("composition = %#v, want certified auth-api", doc.Composition)
	}
	if got := doc.Composition.Resolved; len(got) != 3 || got[0] != "access" || got[1] != "auth" || got[2] != "user" {
		t.Fatalf("auth-api resolved = %v, want sorted declared capabilities", got)
	}
	if doc.Framework.Commit == "" {
		t.Fatal("auth-api manifest has an empty framework commit")
	}
	if doc.Selection.Profile != "" {
		t.Fatalf("profile = %q, want standalone auth-api selection", doc.Selection.Profile)
	}
}

func TestExportPersistsCompositionResult(t *testing.T) {
	doc, err := Export(Request{Root: repositoryRoot(t), With: "access,auth", Shape: "app", Module: "example.com/composed"})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Composition == nil {
		t.Fatal("manifest has no composition")
	}
	if got := doc.Composition.Requested; len(got) != 2 || got[0] != "access" || got[1] != "auth" {
		t.Fatalf("requested = %v, want [access auth]", got)
	}
	if got := doc.Composition.Resolved; len(got) != 3 || got[0] != "access" || got[1] != "auth" || got[2] != "user" {
		t.Fatalf("resolved = %v, want [access auth user]", got)
	}
	if got := doc.Composition.AutoAdded; len(got) != 1 || got[0] != "user" {
		t.Fatalf("auto_added = %v, want [user]", got)
	}
	if doc.Composition.Validity != manifest.CompositionValidityValid || doc.Composition.Support != manifest.CompositionSupportCertified {
		t.Fatalf("status = %s/%s, want valid/certified (equivalent to auth)", doc.Composition.Validity, doc.Composition.Support)
	}
}

func TestExportForAddPreservesRequestedAndAutoAdded(t *testing.T) {
	root := repositoryRoot(t)
	previous, err := Export(Request{Root: root, With: "access,auth", Shape: "app", Module: "example.com/composed"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := ExportForAdd(root, previous, []string{"notification"}, "", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := next.Composition.Requested; len(got) != 3 || got[0] != "access" || got[1] != "auth" || got[2] != "notification" {
		t.Fatalf("requested after add = %v, want [access auth notification]", got)
	}
	if got := next.Composition.Resolved; len(got) != 4 || got[0] != "access" || got[1] != "auth" || got[2] != "notification" || got[3] != "user" {
		t.Fatalf("resolved after add = %v, want [access auth notification user]", got)
	}
	if got := next.Composition.AutoAdded; len(got) != 1 || got[0] != "user" {
		t.Fatalf("auto_added after add = %v, want [user]", got)
	}
}

func TestExportMatchesGoldens(t *testing.T) {
	root := repositoryRoot(t)
	cases := map[string]Request{
		"minimal":                {Root: root, Profile: "minimal", Module: "example.com/minimal"},
		"with_user_access_queue": {Root: root, With: "user,access,queue", Shape: "app", Module: "example.com/with"},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			doc, err := Export(req)
			if err != nil {
				t.Fatal(err)
			}
			golden := goldenDocument(doc)
			want, err := json.MarshalIndent(golden, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			want = append(want, '\n')
			path := goldenPath(name)
			if os.Getenv("UPDATE_GOLDENS") == "1" {
				if err := os.WriteFile(path, want, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("golden mismatch for %s", name)
			}
		})
	}
}

func TestCapabilityFactsUseAbstractBaseServices(t *testing.T) {
	root := repositoryRoot(t)
	got := selectionBaseServices(selection{
		declared: []string{"queue"},
		drivers:  map[string][]string{"queue": {"kafka"}},
	})
	if !got[contract.BaseServiceDatabase] || !got[contract.BaseServiceKafka] {
		t.Fatalf("selection base services = %v, want db and kafka", got)
	}
	if got[contract.BaseServiceRedis] {
		t.Fatal("selection base services unexpectedly include redis")
	}

	doc, err := Export(Request{Root: root, With: "user,access,queue:kafka", Shape: "app", Module: "example.com/kafka"})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]manifest.Capability{}
	for _, capability := range doc.Capabilities {
		byName[capability.Name] = capability
	}
	queue := byName["queue"]
	if got := queue.BaseServices; len(got) != 2 || got[0] != "db" || got[1] != "kafka" {
		t.Fatalf("queue base services = %v, want [db kafka]", got)
	}
	if doc.Selection.Profile != "" || len(doc.Merges) == 0 {
		t.Fatalf("manifest is incomplete: %#v", doc.Selection)
	}
	appSections := map[string]bool{}
	for _, section := range doc.Merges[0].Sections {
		appSections[section] = true
	}
	if !appSections["kafka"] {
		t.Fatalf("queue:kafka merges do not include kafka section: %v", doc.Merges[0].Sections)
	}
}

func TestQueueRedisClosureExcludesKafkaClient(t *testing.T) {
	root := repositoryRoot(t)
	redisDoc, err := Export(Request{Root: root, With: "user,access,queue", Shape: "app", Module: "example.com/queue-redis"})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range redisDoc.GeneratedFiles {
		if strings.HasPrefix(file, "internal/platform/kafkaclient/") {
			t.Fatalf("queue:redis generated files must not include %s", file)
		}
	}

	kafkaDoc, err := Export(Request{Root: root, With: "user,access,queue:kafka", Shape: "app", Module: "example.com/queue-kafka"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range kafkaDoc.GeneratedFiles {
		if strings.HasPrefix(file, "internal/platform/kafkaclient/") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("queue:kafka generated files must include internal/platform/kafkaclient")
	}
}

func TestQueueKafkaAndRedisClosureExcludesRabbitMQClient(t *testing.T) {
	root := repositoryRoot(t)
	for _, with := range []string{"user,access,queue", "user,access,queue:kafka"} {
		doc, err := Export(Request{Root: root, With: with, Shape: "app", Module: "example.com/queue-no-rabbit"})
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range doc.GeneratedFiles {
			if strings.HasPrefix(file, "internal/platform/rabbitmqclient/") {
				t.Fatalf("%s generated files must not include %s", with, file)
			}
		}
	}

	rabbitDoc, err := Export(Request{Root: root, With: "user,access,queue:rabbitmq", Shape: "app", Module: "example.com/queue-rabbitmq"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range rabbitDoc.GeneratedFiles {
		if strings.HasPrefix(file, "internal/platform/rabbitmqclient/") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("queue:rabbitmq generated files must include internal/platform/rabbitmqclient")
	}
}

func TestStorageLocalClosureExcludesS3Client(t *testing.T) {
	root := repositoryRoot(t)
	localDoc, err := Export(Request{Root: root, With: "user,access,storage:local", Shape: "app", Module: "example.com/storage-local"})
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range localDoc.GeneratedFiles {
		if strings.HasPrefix(file, "internal/platform/s3client/") || strings.HasPrefix(file, "internal/capabilities/storage/s3/") {
			t.Fatalf("storage:local generated files must not include %s", file)
		}
	}

	s3Doc, err := Export(Request{Root: root, With: "user,access,storage:s3", Shape: "app", Module: "example.com/storage-s3"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range s3Doc.GeneratedFiles {
		if strings.HasPrefix(file, "internal/platform/s3client/") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("storage:s3 generated files must include internal/platform/s3client")
	}
}

func TestV4FactRoundTrip(t *testing.T) {
	doc, err := Export(Request{Root: repositoryRoot(t), Profile: "minimal", Module: "example.com/minimal"})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]manifest.Capability{}
	for _, capability := range doc.Capabilities {
		byName[capability.Name] = capability
	}
	if got := byName["auth"].BaseServices; len(got) != 2 || got[0] != "db" || got[1] != "redis" {
		t.Fatalf("auth base services = %v, want [db redis]", got)
	}
}

func TestExportForAddPreservesExplicitServicesDialectAndGeneration(t *testing.T) {
	root := repositoryRoot(t)
	for _, tc := range []struct {
		name     string
		services string
		explicit []string
		dialect  string
	}{
		{name: "mysql", services: "db:mysql,redis", explicit: []string{"db:mysql", "redis"}, dialect: "mysql"},
		{name: "postgres", services: "db:postgres", explicit: []string{"db:postgres"}, dialect: "postgres"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous, err := Export(Request{
				Root: root, Template: "auth", Services: tc.services, Module: "example.com/" + tc.name,
			})
			require.NoError(t, err)
			require.Equal(t, tc.explicit, previous.Selection.Services)
			require.Equal(t, tc.dialect, DialectForServices(previous.Selection.Services))

			next, err := ExportForAdd(root, previous, []string{"cache"}, "memory", false, nil)
			require.NoError(t, err)
			require.Equal(t, tc.explicit, next.Selection.Services)
			require.Equal(t, tc.dialect, DialectForServices(next.Selection.Services))
			require.Equal(t, previous.Composition.BaseServices, next.Composition.BaseServices)
			require.Equal(t, previous.Generation, next.Generation)
			require.Contains(t, next.Composition.Resolved, "cache")
			require.Contains(t, next.Composition.Requested, "cache")
		})
	}
}

func TestCollectFilesSkipsTransientEntries(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		path = filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/keep.go", "package keep\n")
	write("src/.DS_Store", "finder metadata\n")
	write("src/.idea/workspace.xml", "editor metadata\n")
	write("src/nested/.tmp-123", "temporary file\n")

	seen := map[string]bool{}
	collectFiles(root, "src", nil, seen)

	if !seen["src/keep.go"] {
		t.Fatal("collectFiles dropped a regular source file")
	}
	for _, path := range []string{"src/.DS_Store", "src/.idea/workspace.xml", "src/nested/.tmp-123"} {
		if seen[path] {
			t.Fatalf("collectFiles included transient file %q", path)
		}
	}
}

func goldenPath(name string) string {
	_, source, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(source), "testdata", name+".json")
}

func goldenDocument(doc manifest.Document) manifest.Document {
	doc.Framework.Commit = "<commit>"
	doc.Framework.Dirty = true
	if doc.GeneratedFileSHA256 == nil {
		doc.GeneratedFileSHA256 = map[string]string{}
	}
	doc.Digest = ""
	digest, err := manifest.Digest(doc)
	if err != nil {
		panic(err)
	}
	doc.Digest = digest
	return doc
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root, err = filepath.Abs(filepath.Join(root, "../../.."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func assertNoAbsolutePath(t *testing.T, data []byte) {
	t.Helper()
	text := string(data)
	if strings.Contains(text, repositoryMarker(t)) {
		t.Fatalf("manifest contains repository absolute path %q", repositoryMarker(t))
	}
	_ = text
}

func repositoryMarker(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join(mustGetwd(t), "../../.."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func mustGetwd(t *testing.T) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return root
}
