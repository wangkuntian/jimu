package frameworkmanifest

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"text/template"

	"jimu/internal/contract"
	"jimu/tools/generator/manifest"

	"github.com/stretchr/testify/require"
)

func minimalSelection() selection {
	return selection{}
}

func selectionWithBase(service contract.BaseService) selection {
	switch service {
	case contract.BaseServiceKafka:
		return selection{declared: []string{"queue"}, drivers: map[string][]string{"queue": {"kafka"}}}
	case contract.BaseServiceRabbitMQ:
		return selection{declared: []string{"queue"}, drivers: map[string][]string{"queue": {"rabbitmq"}}}
	case contract.BaseServiceS3:
		return selection{declared: []string{"storage"}, drivers: map[string][]string{"storage": {"s3"}}}
	default:
		return selection{}
	}
}

func TestConfigSectionsPruneKafkaWhenServiceAbsent(t *testing.T) {
	require.NotContains(t, configSections(minimalSelection()), "kafka")
	require.Contains(t, configSections(selectionWithBase(contract.BaseServiceKafka)), "kafka")
}

func TestOptionalKernelFilesSelectKafkaVariantByBaseService(t *testing.T) {
	without := optionalKernelFiles(minimalSelection())
	require.Contains(t, without["internal/app"], "container_kafka.go")
	require.Contains(t, without["internal/app"], "bootstrap_kafka.go")
	require.NotContains(t, without["internal/app"], "container_kafka_empty.go")
	require.NotContains(t, without["internal/app"], "bootstrap_kafka_empty.go")

	with := optionalKernelFiles(selectionWithBase(contract.BaseServiceKafka))
	require.NotContains(t, with["internal/app"], "container_kafka.go")
	require.NotContains(t, with["internal/app"], "bootstrap_kafka.go")
	require.NotContains(t, with["internal/app"], "container_kafka_empty.go")
	require.NotContains(t, with["internal/app"], "bootstrap_kafka_empty.go")
}

func TestRewriteActionsNeverReferenceRemovedEmptyStubs(t *testing.T) {
	for _, sel := range []selection{
		minimalSelection(),
		selectionWithBase(contract.BaseServiceKafka),
		selectionWithBase(contract.BaseServiceRabbitMQ),
		selectionWithBase(contract.BaseServiceS3),
	} {
		for _, action := range rewriteActions("", "example.com/proj", sel) {
			require.NotEqual(t, "//go:build jimu_nokafka", action.From)
			require.NotEqual(t, "//go:build jimu_norabbitmq", action.From)
			require.NotEqual(t, "//go:build jimu_nos3", action.From)
			for _, file := range action.Files {
				require.NotContains(t, file, "_empty.go")
			}
		}
	}
}

func TestOptionalKernelFilesSelectRabbitMQVariantByBaseService(t *testing.T) {
	without := optionalKernelFiles(minimalSelection())
	require.Contains(t, without["internal/app"], "container_rabbitmq.go")
	require.Contains(t, without["internal/app"], "bootstrap_rabbitmq.go")
	require.NotContains(t, without["internal/app"], "container_rabbitmq_empty.go")
	require.NotContains(t, without["internal/app"], "bootstrap_rabbitmq_empty.go")

	with := optionalKernelFiles(selectionWithBase(contract.BaseServiceRabbitMQ))
	require.NotContains(t, with["internal/app"], "container_rabbitmq.go")
	require.NotContains(t, with["internal/app"], "bootstrap_rabbitmq.go")
	require.NotContains(t, with["internal/app"], "container_rabbitmq_empty.go")
	require.NotContains(t, with["internal/app"], "bootstrap_rabbitmq_empty.go")
}

func TestOptionalKernelFilesRedisFollowsBaseServiceNotCapabilityCount(t *testing.T) {
	authMemory := selection{declared: []string{"auth"}, drivers: map[string][]string{"auth": {"memory"}}}
	pruned := optionalKernelFiles(authMemory)
	require.Contains(t, pruned["internal/app"], "container_redis.go")
	require.NotContains(t, pruned["internal/app"], "container_redis_empty.go")
}

func TestOptionalKernelFilesSelectS3VariantByBaseService(t *testing.T) {
	without := optionalKernelFiles(minimalSelection())
	require.Contains(t, without["internal/app"], "container_s3.go")
	require.Contains(t, without["internal/app"], "bootstrap_s3.go")
	require.NotContains(t, without["internal/app"], "container_s3_empty.go")
	require.NotContains(t, without["internal/app"], "bootstrap_s3_empty.go")

	with := optionalKernelFiles(selectionWithBase(contract.BaseServiceS3))
	require.NotContains(t, with["internal/app"], "container_s3.go")
	require.NotContains(t, with["internal/app"], "bootstrap_s3.go")
	require.NotContains(t, with["internal/app"], "container_s3_empty.go")
	require.NotContains(t, with["internal/app"], "bootstrap_s3_empty.go")
}

func TestComposeRendersKafkaRabbitMQS3OnlyWhenSelected(t *testing.T) {
	selected := selection{
		declared: []string{"queue", "storage"},
		drivers:  map[string][]string{"queue": {"kafka", "rabbitmq"}, "storage": {"s3"}},
	}
	got := renderComposeTemplate(t, selected)
	for _, want := range []string{
		"kafka:", "KAFKA_BROKERS", "kafka-broker-api-versions.sh",
		"rabbitmq:", "RABBITMQ_URL", "rabbitmq-diagnostics",
		"s3:", "s3-bucket-init", "S3_ENDPOINT", "S3_BUCKET",
	} {
		require.Contains(t, got, want)
	}

	minimal := renderComposeTemplate(t, selection{})
	for _, forbidden := range []string{"kafka", "rabbitmq", "rustfs", "rclone", "KAFKA_BROKERS", "RABBITMQ_URL", "S3_ENDPOINT"} {
		require.NotContains(t, minimal, forbidden)
	}
}

func TestComposeJimuInitRedisOnlyWhenRedisSelected(t *testing.T) {
	dbOnly := renderComposeTemplate(t, selection{services: []string{"db:mysql"}})
	require.Contains(t, dbOnly, "jimu-init:")
	require.NotContains(t, dbOnly, "redis")
	require.NotContains(t, dbOnly, "REDIS_ADDR")

	dbRedis := renderComposeTemplate(t, selection{services: []string{"db:mysql", "redis"}})
	require.Contains(t, dbRedis, "redis:")
	require.Contains(t, dbRedis, "REDIS_ADDR: redis:6379")
	require.Contains(t, dbRedis, "condition: service_healthy")
	require.Contains(t, dbRedis, "      redis:\n        condition: service_healthy")
}

func TestK8sBaseServiceEnvOnlyWhenSelected(t *testing.T) {
	selected := selection{
		declared: []string{"queue", "storage"},
		drivers:  map[string][]string{"queue": {"kafka", "rabbitmq"}, "storage": {"s3"}},
	}
	configPatch, secretPatch := findK8sPatches(t, k8sServiceEnvActions(selected))
	require.Contains(t, configPatch.To, "KAFKA_BROKERS")
	require.Contains(t, configPatch.To, "S3_ENDPOINT")
	require.NotContains(t, configPatch.To, "RABBITMQ_URL", "RabbitMQ URL carries credentials and belongs in Secret")
	require.Contains(t, secretPatch.To, "RABBITMQ_URL")
	require.Contains(t, secretPatch.To, "S3_ACCESS_KEY")
	require.Contains(t, secretPatch.To, "S3_SECRET_KEY")

	require.Empty(t, k8sServiceEnvActions(selection{}), "no K8s env patch when no extra base service is enabled")
}

func TestHelmTemplatesRouteRabbitMQURLToSecret(t *testing.T) {
	root := repositoryRoot(t)
	config, err := os.ReadFile(filepath.Join(root, filepath.FromSlash("deploy/helm/templates/configmap.yaml")))
	require.NoError(t, err)
	require.NotContains(t, string(config), "RABBITMQ_URL", "RabbitMQ URL carries credentials and must not be in ConfigMap")
	require.NotContains(t, string(config), "rabbitmq:")
	secret, err := os.ReadFile(filepath.Join(root, filepath.FromSlash("deploy/helm/templates/secret.yaml")))
	require.NoError(t, err)
	require.Contains(t, string(secret), "RABBITMQ_URL")
	require.Contains(t, string(secret), `.Values.rabbitmq.url`)
}

func TestHelmValuesSectionsFollowBaseServices(t *testing.T) {
	root := repositoryRoot(t)
	selected := selection{
		declared: []string{"queue", "storage"},
		drivers:  map[string][]string{"queue": {"kafka", "rabbitmq"}, "storage": {"s3"}},
	}
	sections := valuesSections(root, selected)
	require.Contains(t, sections, "kafka")
	require.Contains(t, sections, "rabbitmq")
	require.Contains(t, sections, "s3")

	minimal := valuesSections(root, selection{})
	for _, section := range []string{"kafka", "rabbitmq", "s3"} {
		require.NotContains(t, minimal, section)
	}
}

func TestBaseServiceSecretAssetIncludedForS3WithoutDatabase(t *testing.T) {
	root := repositoryRoot(t)
	selected := selection{
		declared:   []string{"storage"},
		drivers:    map[string][]string{"storage": {"s3"}},
		generation: manifest.Generation{Deploy: []string{manifest.DeployK8s, manifest.DeployHelm}},
	}
	for _, action := range assetActions(root, selected) {
		if action.Destination == "deploy/k8s" || action.Destination == "deploy/helm" {
			require.NotContains(t, action.Exclude, "secret.yaml")
			require.NotContains(t, action.Exclude, "templates/secret.yaml")
		}
	}
}

func renderComposeTemplate(t *testing.T, value selection) string {
	t.Helper()
	root := repositoryRoot(t)
	src, err := os.ReadFile(filepath.Join(root, filepath.FromSlash("tools/generator/render/templates/project/docker-compose.yml.tmpl")))
	require.NoError(t, err)
	tmpl, err := template.New("compose").Parse(string(src))
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, tmpl.Execute(&out, renderData("demo", value)))
	return out.String()
}

func findK8sPatches(t *testing.T, actions []manifest.RewriteAction) (manifest.RewriteAction, manifest.RewriteAction) {
	t.Helper()
	var configPatch, secretPatch manifest.RewriteAction
	for _, action := range actions {
		if len(action.Files) == 1 && action.Files[0] == "deploy/k8s/configmap.yaml" {
			configPatch = action
		}
		if len(action.Files) == 1 && action.Files[0] == "deploy/k8s/secret.yaml" {
			secretPatch = action
		}
	}
	require.NotEmpty(t, configPatch.From, "configmap patch missing")
	require.NotEmpty(t, secretPatch.From, "secret patch missing")
	return configPatch, secretPatch
}

func TestConfigSectionsPruneRabbitMQAndS3WhenAbsent(t *testing.T) {
	minimal := configSections(minimalSelection())
	require.NotContains(t, minimal, "rabbitmq")
	require.NotContains(t, minimal, "s3")

	rabbit := configSections(selectionWithBase(contract.BaseServiceRabbitMQ))
	require.Contains(t, rabbit, "rabbitmq")
	require.NotContains(t, rabbit, "kafka")
	require.NotContains(t, rabbit, "s3")

	s3 := configSections(selectionWithBase(contract.BaseServiceS3))
	require.Contains(t, s3, "s3")
	require.NotContains(t, s3, "kafka")
	require.NotContains(t, s3, "rabbitmq")
}

func TestNoCapabilityRedisServiceUsesRealFilesWithoutEmptyStub(t *testing.T) {
	sel := selection{baseServices: map[contract.BaseService]bool{contract.BaseServiceRedis: true}}
	pruned := optionalKernelFiles(sel)
	require.NotContains(t, pruned["internal/app"], "container_redis.go")
	require.NotContains(t, pruned["internal/app"], "bootstrap_redis.go")
	require.NotContains(t, pruned["internal/app"], "container_redis_empty.go")
	require.NotContains(t, pruned["internal/app"], "bootstrap_redis_empty.go")
	for _, action := range rewriteActions("", "example.com/proj", sel) {
		require.NotEqual(t, "//go:build jimu_noredis", action.From)
	}
}

func TestServiceOnlyConfigSectionsFollowExplicitServices(t *testing.T) {
	dbRedis := configSections(selection{services: []string{"db:mysql", "redis"}})
	for _, section := range []string{"db", "id", "redis", "ratelimit"} {
		require.Contains(t, dbRedis, section)
	}
	for _, section := range []string{"kafka", "rabbitmq", "s3"} {
		require.NotContains(t, dbRedis, section)
	}

	extra := configSections(selection{services: []string{"kafka", "rabbitmq", "s3"}})
	for _, section := range []string{"kafka", "rabbitmq", "s3"} {
		require.Contains(t, extra, section)
	}
	for _, section := range []string{"db", "id", "redis", "ratelimit"} {
		require.NotContains(t, extra, section)
	}
}
