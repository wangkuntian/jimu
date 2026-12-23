# Base Services Contract and Kernel Clients Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Unify runtime services into `contract.BaseService` (db/redis/kafka/rabbitmq/s3), move Kafka/RabbitMQ/S3 connectors into the kernel, and adapt queue/storage drivers and generator wiring so every existing generated project still builds and passes tests.

**Architecture:** Contract fields become `BaseServices []BaseService`; kernel config gains `kafka`/`rabbitmq`/`s3` sections, clients in `internal/platform/{kafkaclient,rabbitmqclient,s3client}`, container states with build-tag empty variants, and `Context` accessors. Queue/storage drivers receive injected kernel clients instead of dialing from their own config. Generator `frameworkmanifest`/preflight consume `BaseService`; v4 manifest wire values keep legacy `mysql` for db until the v5 schema plan.

**Tech Stack:** Go 1.27, `segmentio/kafka-go`, `rabbitmq/amqp091-go`, `aws-sdk-go-v2/service/s3`, existing build-tag/overlay/generator pipeline.

**Spec:** `docs/superpowers/specs/2026-12-22-selection-request-and-multi-module-design.md` (§4.3)

## Global Constraints

- Do not run `git commit` or `git push` unless the user explicitly asks; commit steps below are conditional on that permission.
- Do not reintroduce `RuntimeService` or `ExternalDependency`; the contract has exactly `BaseService` with `db`, `redis`, `kafka`, `rabbitmq`, `s3`.
- Base-service names are `db`, `redis`, `kafka`, `rabbitmq`, `s3`; db dialect is `mysql` (default) or `postgres`.
- No-service builds (`minimal`, `auth` without s3, `storage:local`) must not compile/copy Kafka/RabbitMQ/S3 client packages or add their direct dependencies.
- Existing generated project parity: auth/full budgets and generated files change only for the new service wiring; update budgets only with explicit test evidence.
- Keep Chinese docs/comments consistent with repo style; no new framework runtime dependency beyond existing go.mod entries.

## Review Focus

- A project with `queue:kafka` must include `kafka` in its effective base services, compile `kafkaclient`, and fail closed if the injected client is nil.
- A project without `kafka`/`rabbitmq`/`s3` must not import their platform packages or expose their config sections.
- A `queue:kafka` build with empty `kafka.brokers` or `storage:s3` build with empty `s3.bucket` must fail startup/config validation, not panic or silently downgrade.
- `/readyz` and `Container.Stop` must include Kafka/RabbitMQ/S3 when enabled and must not call them when disabled.
- Existing v4 manifests with `"mysql"` in capability `runtime_services` must still resolve to DB after the contract rename.
- RabbitMQ channel/connection and Kafka writer/reader lifecycle must be closed exactly once without closing shared clients owned by the container.

## File Structure

**Create**

- `internal/platform/kafkaclient/client.go`, `client_test.go`
- `internal/platform/rabbitmqclient/client.go`, `client_test.go`
- `internal/platform/s3client/client.go`, `client_test.go`
- `internal/app/container_kafka.go`, `container_kafka_empty.go`, `bootstrap_kafka.go`, `bootstrap_kafka_empty.go`
- `internal/app/container_rabbitmq.go`, `container_rabbitmq_empty.go`, `bootstrap_rabbitmq.go`, `bootstrap_rabbitmq_empty.go`
- `internal/app/container_s3.go`, `container_s3_empty.go`, `bootstrap_s3.go`, `bootstrap_s3_empty.go`
- `internal/assembly/context_kafka.go`, `context_kafka_empty.go`, `context_rabbitmq.go`, `context_rabbitmq_empty.go`, `context_s3.go`, `context_s3_empty.go`

**Modify**

- `internal/contract/capability.go` — `BaseService` type/constants; `Descriptor.BaseServices`; `DriverSpec.BaseServices`.
- `internal/capability/resolve.go` — `validBaseService`, deep copy fields.
- `internal/capabilities/**/module.go|capability.go|migrations.go` — descriptor/driver spec migration (DB/Redis/Kafka/RabbitMQ/S3).
- `internal/capabilities/queue/{factory,kafka_config,rabbitmq_config,wire}.go`, `queue/{kafka,rabbitmq}/*.go` — injected kernel clients.
- `internal/capabilities/storage/{factory,wire,config}*.go`, `storage/s3/*.go` — injected kernel S3 client.
- `internal/config/{config,validate}.go`, `configs/app.yaml`, `configs/app.prod.yaml` — new service config sections/env.
- `internal/app/{container,container_redis,bootstrap}.go`, `internal/assembly/context*.go` — base-service states/accessors.
- `tools/generator/frameworkmanifest/{export,actions}.go`, `tools/generator/preflight/preflight.go` — BaseService adapter (v4 wire compatibility).
- `tools/generator/render/templates/project/docker-compose.yml.tmpl`, Helm/K8s config templates under `deploy/` — assets.

---

### Task 1: Unify `RuntimeService` into `BaseService`

**Files:**
- Modify: `internal/contract/capability.go`
- Modify: `internal/capability/resolve.go`
- Modify: all capability descriptors and driver specs under `internal/capabilities/**`
- Test: `internal/contract/capability_test.go` (create if absent), `internal/capability/resolve_test.go`, capability descriptor tests (`internal/capabilities/queue/*_test.go`, `internal/capabilities/storage/*_test.go`)

**Interfaces:**
- Produces:
```go
type BaseService string

const (
	BaseServiceDatabase BaseService = "db"
	BaseServiceRedis    BaseService = "redis"
	BaseServiceKafka    BaseService = "kafka"
	BaseServiceRabbitMQ BaseService = "rabbitmq"
	BaseServiceS3       BaseService = "s3"
)
```
- `contract.Descriptor.BaseServices []BaseService`
- `contract.DriverSpec.BaseServices []BaseService`
- `validBaseService` accepts only the five values; `deepCopyDescriptor` copies `BaseServices`.

- [ ] **Step 1: Write the failing contract/resolver tests**

```go
func TestBaseServiceValues(t *testing.T) {
	for _, s := range []contract.BaseService{
		contract.BaseServiceDatabase, contract.BaseServiceRedis,
		contract.BaseServiceKafka, contract.BaseServiceRabbitMQ, contract.BaseServiceS3,
	} { require.NotEmpty(t, string(s)) }
}
func TestResolveRejectsUnknownBaseService(t *testing.T) {
	desc := contract.Descriptor{Name: "x", BaseServices: []contract.BaseService{"bogus"}}
	require.ErrorContains(t, validateDescriptor(desc), "base service")
}
func TestQueueDriverBaseServices(t *testing.T) {
	require.ElementsMatch(t, []contract.BaseService{contract.BaseServiceRedis}, driverSpecs("redis")...)
	require.ElementsMatch(t, []contract.BaseService{contract.BaseServiceKafka}, driverSpecs("kafka")...)
	require.ElementsMatch(t, []contract.BaseService{contract.BaseServiceRabbitMQ}, driverSpecs("rabbitmq")...)
}
func TestStorageS3DriverRequiresBaseServiceS3(t *testing.T) {
	require.Contains(t, driverSpecsFor("storage", "s3"), contract.BaseServiceS3)
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/contract ./internal/capability ./internal/capabilities/queue ./internal/capabilities/storage -run 'BaseService|Driver' -v`
Expected: FAIL because `BaseService` and renamed fields do not exist.

- [ ] **Step 3: Implement the contract and migrate every descriptor**

- Delete `RuntimeService` and its four constants. Add `BaseService` constants above; rename `Descriptor.RuntimeServices`→`BaseServices`, `DriverSpec.RuntimeServices`→`BaseServices`.
- Replace capability declarations using `RuntimeServiceMySQL`→`BaseServiceDatabase`, `RuntimeServiceRedis`→`BaseServiceRedis`; queue driver specs map redis/kafka/rabbitmq to matching BaseServices; storage s3 DriverSpec declares `BaseServiceS3`; all other `DriverSpecs` with runtime services update likewise.
- Update `internal/capability/resolve.go` validation and deep copy; update `tools/checkcapabilities` and any switch using old constants until compile succeeds.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/contract ./internal/capability ./internal/capabilities/queue/... ./internal/capabilities/storage/... ./tools/checkcapabilities`
Expected: PASS.

- [ ] **Step 5: Commit (only if user permits)**

```bash
git add internal/contract internal/capability internal/capabilities tools/checkcapabilities
git commit -m "refactor(contract): unify runtime services into BaseService"
```

---

### Task 2: Generator/preflight BaseService adapter and config section rules

**Files:**
- Modify: `tools/generator/frameworkmanifest/export.go`
- Modify: `tools/generator/frameworkmanifest/actions.go`
- Modify: `tools/generator/preflight/preflight.go`
- Modify: `tools/generator/manifest/model.go` only if fact conversion needs it
- Test: `tools/generator/frameworkmanifest/*_test.go`, `tools/generator/preflight/preflight_test.go`, `tools/generator/manifest/*_test.go`

**Interfaces:**
- `func effectiveBaseServices(d contract.Descriptor, drivers []string) []contract.BaseService`
- `func selectionBaseServices(sel selection) map[contract.BaseService]bool` (rename of `selectionRuntimeServices`, includes explicit services in the next plan; here capability/driver-derived only)
- `preflight.runtimeServiceSection map[contract.BaseService]string` = `{db:"db", redis:"redis", kafka:"kafka", rabbitmq:"rabbitmq", s3:"s3"}`
- Compatibility while schema is v4: manifest capability facts keep JSON field `runtime_services`, written as legacy wire names (`BaseServiceDatabase` → `"mysql"`, others `string(service)`); preflight `runtimeServices([]string)` maps both `"mysql"` and `"db"` to `BaseServiceDatabase`.

- [ ] **Step 1: Write failing tests**

```go
func TestCapabilityFactsUseBaseServicesWithV4WireNames(t *testing.T) {
	doc := exportMinimalDocument(t)
	// storage:s3 requires s3; queue:kafka requires db+kafka
	got := selectionBaseServices(selection{declared: []string{"queue"}, drivers: map[string][]string{"queue": {"kafka"}}})
	require.True(t, got[contract.BaseServiceDatabase] && got[contract.BaseServiceKafka])
	require.False(t, got[contract.BaseServiceRedis])
}
func TestPreflightMapsKafkaToKafkaSection(t *testing.T) {
	require.Equal(t, "kafka", preflightSection(contract.BaseServiceKafka))
	require.Equal(t, "s3", preflightSection(contract.BaseServiceS3))
}
func TestPreflightAcceptsLegacyMySQLValue(t *testing.T) {
	require.Equal(t, contract.BaseServiceDatabase, parseRuntimeService("mysql"))
	require.Equal(t, contract.BaseServiceDatabase, parseRuntimeService("db"))
}
func TestV4FactRoundTrip(t *testing.T) {
	doc := docWithBaseServices(contract.BaseServiceDatabase)
	require.Contains(t, capabilityFacts(doc), "mysql") // v4 compatibility before v5
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator/frameworkmanifest ./tools/generator/preflight -run 'BaseServices|Kafka|MySQL|V4Fact' -v`
Expected: FAIL with undefined helpers/constants.

- [ ] **Step 3: Implement adapter**

- `export.go`: build facts from `Descriptor.BaseServices` + selected `DriverSpec.BaseServices`; serialize to `manifest.Capability.RuntimeServices` using v4 wire mapping (`db`→`mysql`); keep `selection` helper; update `Resolution.RuntimeServices` similarly (v5 rename happens in the next plan).
- `preflight.go`: map facts via `parseRuntimeService` (legacy `mysql` + new names); map every BaseService to config sections; update error paths/messages to mention base services where appropriate; unknown values diagnosed.
- `actions.go`: replace map type/keys with `contract.BaseService`; keep `includeDatabase` (`BaseServiceDatabase`) and add helper functions for redis/kafka/rabbitmq/s3; update `configSections` to prune/keep `kafka`/`rabbitmq`/`s3` based on selected base services; update `valuesSections` keys for new sections.
- Update tests/fixtures asserting `runtime_services` values (v4 legacy names stay unchanged for existing fixtures).

- [ ] **Step 4: Run tests**

Run: `go test ./tools/generator/frameworkmanifest ./tools/generator/preflight ./tools/generator/manifest ./tools/checkcapabilities`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator
git commit -m "refactor(generator): adapt runtime services to BaseService"
```

---

### Task 3: Kernel config sections for Kafka/RabbitMQ/S3

**Files:**
- Modify: `internal/config/config.go` (or new `internal/config/services.go`), `internal/config/env.go` (where env bindings/overrides live), `internal/config/validate.go`
- Modify: `configs/app.yaml`, `configs/app.prod.yaml`
- Test: `internal/config/*_test.go`, `tools/generator/frameworkmanifest/actions_test.go`

**Interfaces:**
```go
type KafkaConfig struct {
	Brokers []string `mapstructure:"brokers"`
}
type RabbitMQConfig struct {
	URL string `mapstructure:"url"`
}
type S3Config struct {
	Endpoint  string `mapstructure:"endpoint"`
	Region    string `mapstructure:"region"`
	Bucket    string `mapstructure:"bucket"`
	AccessKey string `mapstructure:"access_key"`
	SecretKey string `mapstructure:"secret_key"`
	PathStyle bool   `mapstructure:"path_style"`
}
```
- `config.Config` fields: `Kafka KafkaConfig \`mapstructure:"kafka"\``, `RabbitMQ RabbitMQConfig \`mapstructure:"rabbitmq"\``, `S3 S3Config \`mapstructure:"s3"\``.
- Env overrides: `KAFKA_BROKERS` (comma-separated), `RABBITMQ_URL`, `S3_ENDPOINT`, `S3_REGION`, `S3_BUCKET`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_PATH_STYLE`.
- Required-value validation (`brokers` non-empty, `url` non-empty, `bucket` non-empty) is enforced by client `ConnectWithRetry` and including-section preflight; generic config load must not fail for pruned/absent sections.

- [ ] **Step 1: Write failing config/template tests**

```go
func TestKafkaEnvOverride(t *testing.T) {
	t.Setenv("KAFKA_BROKERS", "k1:9092,k2:9092")
	cfg := loadEnvOnlyConfig(t)
	require.Equal(t, []string{"k1:9092", "k2:9092"}, cfg.Kafka.Brokers)
}
func TestConfigSectionsPruneKafkaWhenServiceAbsent(t *testing.T) {
	require.NotContains(t, configSections(minimalSelection()), "kafka")
	require.Contains(t, configSections(selectionWithBase(contract.BaseServiceKafka)), "kafka")
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/config ./tools/generator/frameworkmanifest -run 'KafkaEnv|PruneKafka' -v`
Expected: FAIL.

- [ ] **Step 3: Implement structs, env bindings, and template sections**

- Add config structs/fields and env binding following the existing DB/Redis env convention.
- Add `kafka`/`rabbitmq`/`s3` sections to dev config template with Compose-oriented defaults (`kafka:9092`, RabbitMQ URL, MinIO endpoint/bucket/path_style) and sparse prod placeholders overridden by env. Keep Chinese comments consistent.
- Update generator `configSections` to drop `kafka`/`rabbitmq`/`s3` when their base service is absent and keep them when present; update `configs/app.yaml` source copy expectations in tests.

- [ ] **Step 4: Run tests**

Run: `go test ./internal/config ./tools/generator/frameworkmanifest`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/config configs tools/generator/frameworkmanifest
git commit -m "feat(config): add kafka, rabbitmq and s3 kernel sections"
```

---

### Task 4: Kernel Kafka client and queue:kafka adapter

**Files:**
- Create: `internal/platform/kafkaclient/client.go`, `client_test.go`
- Create: `internal/app/container_kafka.go`, `container_kafka_empty.go`, `bootstrap_kafka.go`, `bootstrap_kafka_empty.go`
- Create: `internal/assembly/context_kafka.go`, `context_kafka_empty.go`
- Modify: `internal/app/container.go`, `internal/app/bootstrap.go`, `internal/assembly/context.go` (only if needed)
- Modify: `internal/capabilities/queue/factory.go`, `internal/capabilities/queue/kafka_config.go`, `wire.go`, `queue/kafka/kafka_queue.go`, tests
- Modify: `tools/generator/frameworkmanifest/actions.go` (`optionalKernelFiles`, `rewriteActions`)
- Test: client tests, container/context tests, queue/kafka tests, generator tests

**Interfaces:**
```go
package kafkaclient

func ConnectWithRetry(cfg config.KafkaConfig, log *logger.Logger) (*Client, error)
func (c *Client) NewWriter(topic string) *kafka.Writer
func (c *Client) NewReader(topic, groupID string) *kafka.Reader
func (c *Client) Ping(ctx context.Context) error
func (c *Client) Close() error
```
- `queue.Config` adds injected clients:
```go
type Config struct {
	Type        Type
	Redis       redistore.Client   `mapstructure:"-"`
	KafkaClient *kafkaclient.Client `mapstructure:"-"`
	Kafka       KafkaConfig
	RabbitMQ    RabbitMQConfig
	Retention   RetentionConfig
}
```
(`RabbitMQClient` is added in Task 5; do not add it before the RabbitMQ client exists.)
- `queue.KafkaConfig` keeps only `Topic`, `GroupID`, `MaxRetry`; brokers move to `config.KafkaConfig`.
- `queue.Wire` injects `factory.cfg.KafkaClient = ctx.Kafka()`.
- Queue `kafka.New(cfg queue.Config)` uses `cfg.KafkaClient`; if nil returns error `queue: kafka client is not available`; `NewKafkaQueue` builds writer/reader through `NewWriter(topic)`/`NewReader(topic, groupID)` and keeps FakeWriter/FakeReader test helpers via existing interfaces.
- `app.Container` adds `kafka kafkaState`; `requiredBaseServices(caps, drivers) map[contract.BaseService]bool`; `newKafkaState(cfg, log, required[BaseServiceKafka])`; `Container.KafkaClient() *kafkaclient.Client`; `app.bootstrap` adds health checker (`Ping`) and close in `Container.Stop`.
- Build tags: real files `//go:build !jimu_nokafka`, empty files `//go:build jimu_nokafka` with `newKafkaState(...)`, `hasClient`, `close`; context empty returns `any(nil)`. Generator `optionalKernelFiles` prunes real/empty pair based on `hasBaseService(sel, contract.BaseServiceKafka)` and `rewriteActions` strips the chosen tag (same pattern as redis).
- Action `deploy/compose` template handled in Task 7.

- [ ] **Step 1: Write failing tests**

```go
func TestKafkaClientRejectsEmptyBrokers(t *testing.T) {
	_, err := kafkaclient.ConnectWithRetry(config.KafkaConfig{}, nil)
	require.ErrorContains(t, err, "brokers")
}
func TestKafkaClientTracksAndClosesWriterReader(t *testing.T) {
	c := kafkaclient.NewForTest(config.KafkaConfig{Brokers: []string{"localhost:9092"}})
	w, r := c.NewWriter("topic"), c.NewReader("topic", "group")
	require.NotNil(t, w); require.NotNil(t, r)
	require.NoError(t, c.Close())
}
func TestKafkaQueueRequiresInjectedClient(t *testing.T) {
	_, err := kafka.New(queue.Config{Kafka: queue.KafkaConfig{Topic: "t"}})
	require.ErrorContains(t, err, "kafka client")
}
func TestKafkaQueueUsesInjectedClient(t *testing.T) {
	// fake kafkaclient interface/factory returning fake writer/reader; Submit/Consume/Ack pass
}
func TestContainerKafkaHealthAndClose(t *testing.T) {
	// container with required kafka builds health checker Ping + closes client on Stop;
	// container without kafka has no kafka health checker and Stop does not call Kafka
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/platform/kafkaclient ./internal/capabilities/queue/kafka ./internal/app ./internal/assembly -run Kafka -v`
Expected: FAIL (packages/types missing).

- [ ] **Step 3: Implement Kafka client, container/context wiring, queue adapter and generator file selection**

Follow the interfaces above. Keep existing queue/kafka at-least-once semantics: `Hash` balancer, `RequireAll`, manual `FetchMessage`/`CommitMessages`; track created writers/readers in client and close them on `Close`; `ConnectWithRetry` uses existing logger/backoff style (`redisclient.ConnectWithRetry` as reference).
Add generator actions:
- `configSections` keeps `kafka` when kafka base service is required.
- `optionalKernelFiles`: prune `container_kafka.go`/`bootstrap_kafka.go` when kafka absent, prune empty variants when present; add rewrite actions stripping `jimu_nokafka` tag for selected variant; remove old `len(copy)==0` Redis-only logic in favor of base-service checks.
- Update `kernelExcludes`/path lists only if new files must be excluded from generated project (none).

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/platform/kafkaclient ./internal/app ./internal/assembly ./internal/capabilities/queue/... ./tools/generator/frameworkmanifest ./tools/generator/preflight`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/platform/kafkaclient internal/app internal/assembly internal/capabilities/queue tools/generator/frameworkmanifest
git commit -m "feat(kernel): move Kafka client into base service"
```

---

### Task 5: Kernel RabbitMQ client and queue:rabbitmq adapter

**Files:**
- Create: `internal/platform/rabbitmqclient/client.go`, `client_test.go`
- Create: `internal/app/container_rabbitmq*.go`, `bootstrap_rabbitmq*.go`
- Create: `internal/assembly/context_rabbitmq*.go`
- Modify: `internal/capabilities/queue/factory.go`, `rabbitmq_config.go`, `wire.go`, `queue/rabbitmq/rabbitmq_queue.go`, tests
- Modify: `internal/app/container.go`, `internal/assembly/context*.go`, generator actions

**Interfaces:**
```go
package rabbitmqclient

func ConnectWithRetry(cfg config.RabbitMQConfig, log *logger.Logger) (*Client, error)
func (c *Client) Channel() (*amqp.Channel, error)
func (c *Client) Ping(ctx context.Context) error
func (c *Client) Close() error
```
- `queue.Config` gains `RabbitMQClient *rabbitmqclient.Client \`mapstructure:"-"\``; `queue.Wire` injects `ctx.RabbitMQ()`.
- `queue.RabbitMQConfig` keeps `QueueName`/`Exchange` only; URL comes from `config.RabbitMQConfig`.
- `rabbitmq.New` uses injected client; nil returns `queue: rabbitmq client is not available`; opens channel via `client.Channel()`, keeps existing queue declare/consume/ack/nack/reconnect behavior; no direct `amqp.Dial` in driver and remove `conn` field (container owns connection).
- `app.Container` adds `rabbitmq rabbitState`; required check `requiredBaseServices(...)[BaseServiceRabbitMQ]`; health checker Ping; Stop closes. Build tags `jimu_norabbitmq`. Generator file pruning/rewrite same pattern.

- [ ] **Step 1: Write failing tests**

```go
func TestRabbitMQClientRejectsEmptyURL(t *testing.T) {
	_, err := rabbitmqclient.ConnectWithRetry(config.RabbitMQConfig{}, nil)
	require.ErrorContains(t, err, "url")
}
func TestRabbitMQQueueRequiresInjectedClient(t *testing.T) {
	_, err := rabbitmq.New(queue.Config{})
	require.ErrorContains(t, err, "rabbitmq client")
}
func TestRabbitMQQueueUsesInjectedChannel(t *testing.T) {
	// fake channel implementing RabbitMQChannel; assert QueueDeclare/Consume/Publish/Ack paths
}
func TestRabbitMQClientClosesChannelsAndConnection(t *testing.T) {
	// Client tracks opened channels; Close closes each channel once then connection
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/platform/rabbitmqclient ./internal/capabilities/queue/rabbitmq ./internal/app ./internal/assembly -run Rabbit -v`
Expected: FAIL.

- [ ] **Step 3: Implement RabbitMQ client/state/context, queue adapter, generator wiring**

Mirror Task 4; track opened channels in `rabbitmqclient.Client` (mutex-protected), close all channels then connection on `Close()`; `Ping` checks connection health without consuming messages.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/platform/rabbitmqclient ./internal/app ./internal/assembly ./internal/capabilities/queue/... ./tools/generator/frameworkmanifest`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/platform/rabbitmqclient internal/app internal/assembly internal/capabilities/queue tools/generator/frameworkmanifest
git commit -m "feat(kernel): move RabbitMQ client into base service"
```

---

### Task 6: Kernel S3 client and storage:s3 adapter

**Files:**
- Create: `internal/platform/s3client/client.go`, `client_test.go`
- Create: `internal/app/container_s3*.go`, `bootstrap_s3*.go`, `internal/assembly/context_s3*.go`
- Modify: `internal/capabilities/storage/factory.go`, `config.go`, `wire.go`, `storage/s3/s3.go`, tests
- Modify: `internal/app/container.go`, `internal/assembly/context*.go`, generator actions

**Interfaces:**
```go
package s3client

func ConnectWithRetry(cfg config.S3Config, log *logger.Logger) (*Client, error)
type Client struct { /* wraps *s3.Client + bucket/baseURL */ }
func (c *Client) Ping(ctx context.Context) error
func (c *Client) Close() error
// Object operations required by contract storage.Storage:
// Upload(ctx,key,reader,size,contentType) error
// Download(ctx,key) (io.ReadCloser, error)
// Delete(ctx,key) error
// Exists(ctx,key) (bool, error)
// Size(ctx,key) (int64, error)
// URL(key) string
// PresignedURL(key,expiry) (string,error)
// PresignedUploadURL(key,expiry,contentType) (string,error)
```
- `storage.Config` keeps `Type` (local/s3/minio/oss), `BaseDir`, `BaseURL`; remove S3 connection fields (`Endpoint`/`Region`/`Bucket`/`AccessKey`/`SecretKey`/`PathStyle`); `storage.Wire` passes kernel `ctx.S3()` to Config; `storage:s3` factory requires non-nil kernel S3 client, wraps it as `storage.Storage`. `storage:local` must not require S3 client.
- `MinIO/OSS` types in same `storage/s3` driver use kernel client; path style comes from `config.S3Config.PathStyle` (templates default true for MinIO/OSS); preserve existing URL/Presigned behavior where possible; if `BaseURL` needed for storage URL keep it in storage.Config.
- `Container.S3Client() *s3client.Client`, `Context.S3() *s3client.Client` (empty build returns `any(nil)`); build tag `jimu_nos3`; health Ping; Stop Close (no-op acceptable if AWS client has no close but close idle connections if implemented).
- Generator actions: s3 base service file pruning/tag rewrite; `optionalKernelFiles` prunes storage S3 driver when driver not selected as today; ensure AWS SDK not in no-s3 closures.

- [ ] **Step 1: Write failing tests**

```go
func TestS3ClientRejectsEmptyBucket(t *testing.T) {
	_, err := s3client.ConnectWithRetry(config.S3Config{}, nil)
	require.ErrorContains(t, err, "bucket")
}
func TestStorageS3RequiresKernelClient(t *testing.T) {
	_, err := storage.NewConfigFactory()(storage.Config{Type: storage.StorageTypeS3}) // via package factory
	require.ErrorContains(t, err, "s3 client")
}
func TestStorageLocalDoesNotNeedS3(t *testing.T) {
	st, err := storage.NewWithContext(contextWithNoS3(), storage.Config{Type: storage.StorageTypeLocal, BaseDir: t.TempDir()})
	require.NoError(t, err); require.NotNil(t, st)
}
func TestS3ClientObjectContract(t *testing.T) {
	// fake aws s3 API interface: Upload/Download/Delete/Exists/Size/URL/Presigned* wired through Client
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/platform/s3client ./internal/capabilities/storage/... ./internal/app ./internal/assembly -run 'S3|Storage' -v`
Expected: FAIL.

- [ ] **Step 3: Implement S3 client/state/context, storage adapter, generator wiring**

Use `awsconfig.LoadDefaultConfig` + static credentials/region options exactly as current `storage/s3`; apply endpoint and `UsePathStyle` from config; support `Ping` via `HeadBucket`; track no heavy extra state; expose object methods matching `storage.Storage`.
Refactor `storage.Wire` to inject client (similar to queue); update `storage.Config` JSON/YAML template source `configs/app.yaml` storage section removing connection keys (Task 3 added top-level s3); update generator `rewriteActions` patches for storage driver type (no endpoint patch needed).
Ensure `tools/checkcapabilities` heavydeps core closure allows AWS SDK only in `internal/platform/s3client`/storage adapter as appropriate.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/platform/s3client ./internal/capabilities/storage/... ./internal/app ./internal/assembly ./tools/generator/frameworkmanifest ./tools/checkcapabilities`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/platform/s3client internal/app internal/assembly internal/capabilities/storage configs tools/generator
git commit -m "feat(kernel): move S3 client into base service"
```

---

### Task 7: Deploy assets and config template parity

**Files:**
- Modify: `tools/generator/render/templates/project/docker-compose.yml.tmpl`
- Modify: deploy templates under `deploy/k8s`, `deploy/helm` and `tools/generator/frameworkmanifest/actions.go` render data (`renderData`, `valuesSections`, asset selection)
- Test: `tools/generator/frameworkmanifest/*_test.go`, generated project template tests (dry-run/template render)

**Interfaces:**
- Render flags: `HasKafka`, `HasRabbitMQ`, `HasS3` derived from `selectionBaseServices`.
- Compose: when `HasKafka` add Kafka KRaft service + healthcheck + `KAFKA_BROKERS` env; when `HasRabbitMQ` add RabbitMQ management service + healthcheck + `RABBITMQ_URL` env; when `HasS3` add MinIO service + bucket-init service + `S3_*` env; use existing secrets/env conventions and compose profile/network style.
- K8s/Helm values/config: add external broker/S3 connection env keys when services enabled; do not embed broker manifests.

- [ ] **Step 1: Write failing template tests**

```go
func TestComposeRendersKafkaRabbitMQS3OnlyWhenSelected(t *testing.T) {
	sel := baseSelection(contract.BaseServiceKafka, contract.BaseServiceRabbitMQ, contract.BaseServiceS3)
	got := renderCompose(t, sel)
	for _, want := range []string{"kafka", "rabbitmq", "minio", "KAFKA_BROKERS", "RABBITMQ_URL", "S3_ENDPOINT"} {
		require.Contains(t, got, want)
	}
	minimal := renderCompose(t, baseSelection())
	for _, forbidden := range []string{"kafka", "rabbitmq", "minio", "KAFKA_BROKERS"} {
		require.NotContains(t, minimal, forbidden)
	}
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator/frameworkmanifest -run 'ComposeRenders' -v`
Expected: FAIL.

- [ ] **Step 3: Implement compose/Helm/K8s assets and render data**

Add template conditionals and service definitions; ensure generated project for `--with=queue:kafka`, `--with=storage:s3` includes corresponding assets; no assets for absent services; update golden/budget tests after verifying counts.

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator/frameworkmanifest ./tools/generator -run 'Compose|Helm|K8s|Template'`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator deploy
git commit -m "feat(deploy): render kafka, rabbitmq and s3 assets from base services"
```
