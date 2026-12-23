# Selection Request Model, MountNone and Manifest v5 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make `jimu new` a unified request model (`--preset`, additive `--with`, `--services`, `--db` alias), fix route-less capability preflight and probe noise, persist the effective request in manifest v5, and replay it for `check`/`upgrade`/`capability add`.

**Architecture:** Resolve preset expansion + additions + explicit base services into one effective selection; derive generation defaults and support by matching a registry key (capabilities + drivers + base services + db dialect). MountNone separates route-less capabilities from protected HTTP mounts; probe uses a silent logger. Manifest v5 persists explicit `selection.services`, `composition.base_services` and renames capability facts to `base_services`, with v2–v4 read-only conversion.

**Tech Stack:** Go 1.27, Cobra, existing frameworkmanifest/preflight/manifest/workspace pipeline.

**Spec:** `docs/superpowers/specs/2026-12-22-selection-request-and-multi-module-design.md` (§4.1–§4.6)

## Prerequisite

- Plan `docs/superpowers/plans/2026-12-22-base-services-and-kernel-clients.md` is complete (`BaseService` contract, kernel clients, config/deploy assets).

## Global Constraints

- Do not run `git commit`/`git push` unless the user explicitly asks.
- `--services` accepts only `BaseService` specs: `db`, `db:mysql`, `db:postgres`, `redis`, `kafka`, `rabbitmq`, `s3`; canonical persisted specs are sorted/unique (`db:mysql` default; bare `db`→`db:mysql`).
- `selection.services` stores **explicit** services only; `composition.base_services` stores the effective sorted abstract set = explicit ∪ capability BaseServices ∪ selected-driver BaseServices.
- `--profile`/`--with` are no longer mutually exclusive; `--profile` is a hidden alias for `--preset`.
- Support match key = resolved capabilities (sorted) + final drivers map + effective base services (sorted) + effective db dialect (explicit else `mysql`); generation options do not affect support.
- `selection.template`/`template_version` are filled only when the match key equals an official template entry; extended/custom combos leave them empty.
- Writer writes schema v5 only; v2/v3/v4 are read-only in-memory conversion; v1 fail-closed; retired-template hard failure preserved.
- Existing `minimal`/`auth`/`full` default generation budgets and support levels must not regress (full includes s3 per spec).

## Review Focus

- `--preset=auth --with=mfa` and `--with=cache:redis,storage:local --services=db:mysql` produce correct support/template and generation defaults.
- `--preset=auth --services=redis` / `--db=mysql` remain matched to auth; `--preset=auth --services=db:postgres` downgrades to experimental.
- `--services=kafka,rabbitmq,s3` with zero capabilities generates real clients/config/compose and no capability tables/routes.
- `--with=cache:redis,storage:local` passes preflight without auth/apikey while a capability with real `RegisterHTTP` protected routes still requires a provider.
- v4 postgres project upgrade infers `db:postgres` from managed files and never turns a no-DB project into DB; v4 manifests with `mysql` map to `db`.
- `jimu upgrade`/`check`/`capability add` preserve explicit services, db dialect and generation for custom/extended-preset compositions.
- Probe/dry-run output has no `cache driver redis ... falling back to memory` warning.

## File Structure

**Create**

- `tools/generator/frameworkmanifest/services.go`, `services_test.go` — service registry, parsing, effective base services.
- `tools/generator/frameworkmanifest/support.go`, `support_test.go` — support/template match key registry.
- `tools/checkcapabilities/mount.go`, `mount_test.go` — MountNone descriptor/RegisterHTTP truthfulness gate.
- `tools/generator/manifest/schema_v5_test.go` — v5 model/validation/conversion tests.
- `internal/assembly/logger.go` or equivalent no-op probe logger if absent.

**Modify**

- `internal/contract/capability.go` — `MountNone`, `Normalized`.
- `internal/capabilities/{breach,cache,encryption,grpc,notification,outbox,search,storage,ws}/**` — `Mount: MountNone`.
- `tools/generator/preflight/preflight.go` — middleware + runtime config diagnostics.
- `internal/assembly/{assembly,portflow}.go` — silent probe logger.
- `tools/generator/frameworkmanifest/{export,generation,actions}.go`, `presets.go` — request model/services/support.
- `internal/cli/{actions/new.go,scaffold/new.go,scaffold/tui.go,tui/*}` — flags/input.
- `tools/generator/{manifest/model.go,manifest/decode.go,manifest/validate.go,manifest/hash.go}`, `tools/generator/{new,upgrade,add,check}.go` — schema v5/replay.
- `tools/generator/render/templates/project/{catalog.go.tmpl,catalog_migration.go.tmpl,cli_main*.go.tmpl,assembly.go.tmpl}` as needed — zero-cap DB/CLI wiring.
- `internal/app/{container.go,bootstrap.go}`, `internal/assembly/context.go`, generated profile templates — `BaseServices` wiring.
- `tools/generator/render/templates/project/docker-compose.yml.tmpl` and deploy templates as needed for service-only assets.

---

### Task 1: `MountNone` and truthful route-less capabilities

**Files:**
- Modify: `internal/contract/capability.go`
- Modify: 9 capability descriptors listed in spec §4.4
- Modify: `tools/generator/preflight/preflight.go`
- Create/Modify: `tools/checkcapabilities/mount.go`, tests
- Test: `internal/contract`, `internal/capability`, `tools/generator/preflight/preflight_test.go`, `tools/checkcapabilities/mount_test.go`

**Interfaces:**
- `const MountNone MountPoint = "none"`; `Normalized()` returns `MountNone` only for explicit `MountNone`; empty/unknown still `MountProtected`.
- Preflight `middlewareDiagnostics` sets `hasProtectedRoutes` only for `Normalized()==MountProtected`.
- Gate: descriptor with `MountNone` must not implement `RegisterHTTP`; descriptor implementing `RegisterHTTP` must not declare `MountNone` (static AST check in `tools/checkcapabilities/mount.go`).

- [ ] **Step 1: Write failing tests**

```go
func TestMountNoneNormalization(t *testing.T) {
	require.Equal(t, contract.MountNone, (contract.Descriptor{Mount: contract.MountNone}).Normalized())
	require.Equal(t, contract.MountProtected, (contract.Descriptor{}).Normalized())
}
func TestRouteLessCapabilitiesDoNotRequireMiddleware(t *testing.T) {
	caps := []capability.Descriptor{{Name:"cache", Mount: capability.MountNone},{Name:"storage", Mount: capability.MountNone}}
	require.Empty(t, middlewareDiagnostics(caps, nil))
}
func TestProtectedCapabilityStillRequiresMiddleware(t *testing.T) {
	caps := []capability.Descriptor{{Name:"user", Mount: capability.MountProtected}}
	require.Contains(t, diagCodes(middlewareDiagnostics(caps, nil)), capability.CodeMiddlewareProviderMissing)
}
func TestMountGateRejectsRegisterHTTPWithNone(t *testing.T) {
	require.ErrorContains(t, checkMountNone(t, fixtureCapabilityWithRegisterHTTP), "MountNone")
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/contract ./tools/generator/preflight ./tools/checkcapabilities -run 'Mount|Middleware|RouteLess' -v`
Expected: FAIL.

- [ ] **Step 3: Implement MountNone, set 9 descriptors, update preflight/gate**

- Add constant, update `Normalized` switch.
- Set `Mount: contract.MountNone` in the 9 descriptors (`breach`, `cache`, `encryption`, `grpc`, `notification`, `outbox`, `search`, `storage`, `ws`); leave capabilities with HTTP routes unchanged.
- Update `preflight.middlewareDiagnostics`; ensure runtime `app/bootstrap.go` still requires protected provider for protected modules (no change expected beyond descriptor values).
- Add gate scanning capability packages for `RegisterHTTP` and descriptors for `MountNone`; register it in `tools/checkcapabilities/main.go`.
- Add preflight test for `--with=cache:redis,storage:local` succeeding.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/contract ./internal/capability ./tools/generator/preflight ./tools/checkcapabilities && make check-capabilities`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/contract internal/capabilities tools/generator/preflight tools/checkcapabilities
git commit -m "fix(capabilities): declare route-less capabilities as MountNone"
```

---

### Task 2: Silence probe degradation warnings

**Files:**
- Modify: `internal/platform/logger` (add no-op/disard constructor if absent)
- Modify: `internal/assembly/portflow.go`, `internal/assembly/assembly.go` (`ProbeAssemblyAt`)
- Test: `internal/assembly/portflow_test.go`

**Interfaces:**
- `logger.Nop() *logger.Logger` (or reuse existing discard constructor; do not add a new logging abstraction).
- `ProbeAssemblyAt` constructs its probe container with `logger.Nop()`; real `Wire` errors still return.

- [ ] **Step 1: Write failing test**

```go
func TestProbeAssemblyEmitsNoDegradationWarnings(t *testing.T) {
	// capture stdout/stderr or logger writer; probe with cache:redis selected
	// assert output does not contain "falling back to memory" / "no redis client"
}
```

- [ ] **Step 2: Run test to verify failure**

Run: `go test ./internal/assembly -run ProbeAssemblyEmitsNo -v`
Expected: FAIL (warning printed).

- [ ] **Step 3: Implement silent probe logger**

Add a discard logger (e.g., `logger.Nop()` using `zap.NewNop()` wrapped in the existing `Logger` type) and use it only in the probe container; keep production/ProbeAssembly error propagation unchanged.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/assembly ./tools/generator/frameworkmanifest`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/platform/logger internal/assembly
git commit -m "fix(assembly): use silent logger for assembly probes"
```

---

### Task 3: Additive preset/with selection and support registry

**Files:**
- Modify: `tools/generator/frameworkmanifest/export.go`, `presets.go`, `generation.go`
- Create: `tools/generator/frameworkmanifest/support.go`, `support_test.go`
- Modify: `internal/cli/actions/new.go`, `internal/cli/scaffold/new.go`, `internal/cli/scaffold/tui.go`, `internal/cli/tui/*`
- Modify: `tools/generator/new.go` options as needed
- Test: `tools/generator/frameworkmanifest/*_test.go`, `tools/generator/new_test.go`, `cmd/cli/new_test.go`

**Interfaces:**
- Request/NewOptions carry `Preset` (mapped from `--preset`; `--profile` hidden alias), `With` additive, `Services`, `DB` alias. Keep internal `Template` meaning resolved preset name for compatibility.
- Selection resolution:
  - no `--preset` & no `--with` → expand `minimal`;
  - `--preset` alone → expand preset;
  - `--with` alone → expert defaults (`deploy=all`, `cli=both`, `tools=all`, `tests=runtime`) as today;
  - `--preset` + `--with` → expand preset then add/replace capabilities per spec §4.2 (duplicate capability token in `--with` errors; unknown driver/capability errors).
- `--shape`: explicit or preset name when `--preset` given, else `app`; remove "shape only with --with" restriction; reject reserved/unsafe names.
- Support registry:
```go
type supportKey struct { Capabilities []string; Drivers map[string][]string; BaseServices []string; DBDialect string }
func MatchSupport(key supportKey) (support string, template, templateVersion string)
```
- Key matching includes capabilities resolved set, sorted drivers, sorted effective base services, effective db dialect; excludes generation. Official `minimal`/`auth`/`full` entries produce existing support levels and template names; anything else `experimental`, template empty.
- `selection.template`/`template_version` and `selection.support`/`composition.support` and `manifest.Selection.Support` set from match result.

- [ ] **Step 1: Write failing tests**

```go
func TestPresetWithIsAdditive(t *testing.T) {
	doc, plan := exportFor(t, Request{Template:"auth", With:"mfa", Module:"example.com/app"})
	require.Contains(t, doc.Selection.Capabilities, "mfa")
	require.Empty(t, doc.Selection.Template) // extended preset is not an exact certified template
	require.Equal(t, "experimental", plan.Support)
}
func TestEquivalentWithMatchesOfficialSupport(t *testing.T) {
	doc, plan := exportFor(t, Request{With:"user,access,auth", Module:"example.com/app"})
	require.Equal(t, "auth", doc.Selection.Template)
	require.NotEqual(t, "experimental", plan.Support)
}
func TestDuplicateCapabilityInWithIsRejected(t *testing.T) {
	_, err := Export(Request{With:"cache:redis,cache:memory", Module:"example.com/app", Root: repoRoot})
	require.ErrorContains(t, err, "duplicate")
}
func TestAuthGenerationDefaultsStayAuthLike(t *testing.T) {
	gen := ResolveGenerationFor(t, Request{Preset:"auth", With:"mfa"})
	require.Equal(t, []string{"compose"}, gen.Deploy)
	require.Equal(t, manifest.GenerationCLIUIBoth, gen.CLIUI)
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator/frameworkmanifest ./internal/cli/... -run 'Preset|With|Support|Shape' -v`
Expected: FAIL.

- [ ] **Step 3: Implement selection resolution, defaults, support matching, CLI/TUI flags**

- Remove mutual-exclusion errors `ErrProfileWithMutuallyExclusive`/`ErrShapeRequiresWith`; add unknown/duplicate validation.
- Adjust `ResolveGeneration` to take base preset presence & effective capabilities; runtime defaults standard if capabilities non-empty else lean (with existing observability promotion); `--preset=minimal --with=cache:redis` becomes standard automatically.
- Implement `support.go` matching; update `selection.template`/`support` and manifest/composition assignment.
- CLI: add `--preset` (visible), keep `--profile` hidden alias; update help text; add `--services`/`--db` parsing in Task 4; TUI input updated to use same `actions.NewInput`.
- Keep `cmd/cli/new_test.go` updated for additive behavior.

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator/frameworkmanifest ./internal/cli/... ./cmd/cli ./tools/generator -run 'Preset|With|Support|New'`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator/frameworkmanifest internal/cli cmd/cli tools/generator
git commit -m "feat(generator): make presets additive with --with and support registry matching"
```

---

### Task 4: `--services`, `--db` alias, service registry and dry-run output

**Files:**
- Create: `tools/generator/frameworkmanifest/services.go`, `services_test.go`
- Modify: `tools/generator/frameworkmanifest/export.go`, `actions.go`, `generation.go`
- Modify: `internal/cli/actions/new.go`, `internal/cli/scaffold/new.go`, `internal/cli/tui/*`, `cmd/cli/new_test.go`
- Modify: `internal/cli/actions/actions_test.go`, `tools/generator/dry_run` output (`frameworkmanifest.Resolution`, `generator.Result`, scaffold print)
- Test: above + `tools/generator/frameworkmanifest/*_test.go`

**Interfaces:**
```go
// Canonical spec syntax: "db:mysql", "db:postgres", "redis", "kafka", "rabbitmq", "s3"
type ServiceSelection struct {
	Explicit []string                  // sorted unique canonical specs
	Base     map[contract.BaseService]bool // effective base services (incl. caps/drivers)
	DBDialect string                   // effective dialect: explicit db variant else "mysql"
}
func ParseServices(raw, dbAlias string) (explicit []string, err error)
func resolveServices(sel selection, req Request) (ServiceSelection, error)

func effectiveBaseServices(sel selection) map[contract.BaseService]bool // union explicit + caps/drivers
```
- CLI flags: `--services` string; `--db` hidden/deprecated alias, default now `""` (not `"mysql"`); `--db=x` conflicts with explicit `--services` db variant; `--db=mariadb|postgresql` normalization preserved.
- `Request.Services`, `NewOptions.Services`, `NewInput.Services` added; `NewInput.DBDriver` kept as alias.
- `selection` struct adds explicit services and resolved base services/dialect; `dbDriver` derived from `DBDialect`.
- `Resolution`/`Result` JSON adds `base_services`, `db_dialect`; CLI dry-run prints `services` (explicit) and `base services`/`db`; update tests/snapshots.
- `selectionRuntimeServices`/`selectionBaseServices` includes explicit services; `includeDatabase` checks `BaseServiceDatabase`; add `includeRedis/Kafka/RabbitMQ/S3` helpers.
- Error messages: unknown service lists valid specs; writing `db`/`redis`/`kafka`/`rabbitmq`/`s3` in `--with` reports unknown capability with hint to use `--services` or `queue:*`/`storage:s3`.

- [ ] **Step 1: Write failing tests**

```go
func TestParseServicesCanonical(t *testing.T) {
	got, err := ParseServices("s3,redis,db:postgres,redis", "")
	require.NoError(t, err)
	require.Equal(t, []string{"db:postgres", "redis", "s3"}, got)
}
func TestDBFlagAliasAndConflict(t *testing.T) {
	explicit, err := ParseServices("", "postgres")
	require.NoError(t, err); require.Equal(t, []string{"db:postgres"}, explicit)
	_, err = ParseServices("db:mysql", "postgres")
	require.ErrorContains(t, err, "db")
}
func TestEffectiveBaseServicesUnion(t *testing.T) {
	got := resolveForTest(t, Request{With:"cache:memory", Services:"redis", Module:"example.com/app"})
	require.Equal(t, map[contract.BaseService]bool{contract.BaseServiceRedis:true}, got.Base)
}
func TestServicesOnlyBaseSelection(t *testing.T) {
	plan := exportFor(t, Request{Services:"db:mysql,redis", Module:"example.com/app"}).Resolution
	require.Equal(t, []string{"db","redis"}, plan.BaseServices)
	require.Equal(t, "mysql", plan.DBDialect)
}
func TestWithDBServiceTokenRejected(t *testing.T) {
	_, err := Export(Request{With:"redis", Module:"example.com/app", Root: repoRoot})
	require.ErrorContains(t, err, "unknown capability")
}
func TestRedundantServiceAndDBDialectKeepPresetSupport(t *testing.T) {
	doc, plan := exportFor(t, Request{Template:"auth", Services:"redis", DBDriver:"mysql", Module:"example.com/app"})
	require.NotEqual(t, "experimental", plan.Support)
	doc2, plan2 := exportFor(t, Request{Template:"auth", Services:"db:postgres", Module:"example.com/app"})
	require.Equal(t, "experimental", plan2.Support)
	require.Equal(t, "auth", doc.Selection.Template)
	require.Empty(t, doc2.Selection.Template)
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator/frameworkmanifest ./internal/cli/... -run 'ParseServices|DBFlag|BaseServices|ServicesOnly' -v`
Expected: FAIL.

- [ ] **Step 3: Implement service registry/parsing, effective union, CLI plumbing and outputs**

Implement `services.go` table (standalone specs + variants + config sections) with canonical sorting and validation. Wire `Request.Services`/`DBDriver` through `ExportDetailed`, `resolveSelection`, `resolvePresetSelection`, `buildDocument`; set `selection.dbDriver = dbDialect`; update `applyDBDriverToSearch`. Add explicit services to `selection` and `resolutionFor`. Update `actions.NewInput`, `scaffold.NewCommand` flags; `--profile` hidden alias via `MarkHidden` (Cobra). Update TUI fields and tests. Update dry-run print and report structs.

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator/frameworkmanifest ./internal/cli/... ./cmd/cli ./tools/generator -run 'Services|DB|New|DryRun'`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator internal/cli cmd/cli
git commit -m "feat(cli): add explicit base services and db alias"
```

---

### Task 5: Manifest schema v5

**Files:**
- Modify: `tools/generator/manifest/{model,decode,validate,hash}.go`
- Create: `tools/generator/manifest/schema_v5_test.go`
- Modify: `tools/generator/manifest/{manifest_test.go,schema_v4_test.go,testdata/*}` as needed
- Modify: `tools/generator/frameworkmanifest/{export,actions}.go` manifest building
- Modify: `tools/generator/preflight/preflight.go` fact mapping/tests
- Test: manifest/frameworkmanifest/preflight tests

**Interfaces:**
- Constants: `LegacySchemaVersion = 2`, `SchemaVersionV3 = 3`, `SchemaVersionV4 = 4`, `CurrentSchemaVersion = 5` (retain existing public names where tests use them).
- Model additions/replacements:
```go
Document.UserOwned []string `json:"user_owned,omitempty"`
Selection.Services []string `json:"services"`
Composition.BaseServices []string `json:"base_services"`
Capability.BaseServices []string `json:"base_services"` // replaces RuntimeServices
```
- v5 validation: `selection.services` canonical sorted allowed specs; `composition.base_services` sorted subset of `{db,redis,kafka,rabbitmq,s3}` and equals explicit service kinds ∪ capability/driver BaseServices; `capability.base_services` sorted; `user_owned` clean relative paths; `selection.template` compatible.
- Decode: v4→v5 maps `capabilities[].runtime_services` `mysql`→`db` (others same; add `s3` for storage s3/minio/oss facts if absent from legacy facts), sets `selection.services=[]`, `composition.base_services` computed/validated, `user_owned=[]`; v3→v4→v5; v2→…; writer only v5; schema JSON files update accordingly.
- `frameworkmanifest.export.go` writes `capabilities[].base_services` with abstract names (`db`, ...), `selection.services` explicit specs, `composition.base_services` effective sorted, `user_owned` empty by default (Plan 3 populates).
- `Values`/dry-run/resolution: `Resolution.BaseServices` (abstract) and `DBDialect`; remove `runtime_services` from new output (v4 fixtures only).

- [ ] **Step 1: Write failing schema tests**

```go
func TestV4ManifestConvertsToV5Services(t *testing.T) {
	doc := loadFixtureRaw(t, "v4-auth.json")
	got, err := decodeV4ToV5(doc)
	require.NoError(t, err)
	require.Equal(t, 5, got.SchemaVersion)
	require.Equal(t, []string{"db","redis"}, got.Composition.BaseServices)
	require.Empty(t, got.Selection.Services)
	require.Equal(t, []string{"db"}, capabilityFactBase(got, "user"))
}
func TestV5RejectsUnknownBaseService(t *testing.T) {
	doc := validV5Document(); doc.Composition.BaseServices = []string{"bogus"}
	require.ErrorContains(t, Validate(doc), "base_services")
}
func TestV5RejectsUnsortedServices(t *testing.T) {
	doc := validV5Document(); doc.Selection.Services = []string{"s3","db:mysql"}
	require.ErrorContains(t, Validate(doc), "selection.services")
}
func TestV5WriterOnly(t *testing.T) { /* encode old schema version fails */ }
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator/manifest -run 'V4Manifest|V5|BaseService' -v`
Expected: FAIL.

- [ ] **Step 3: Implement model/validation/decode/export changes**

Update JSON schema `tools/generator/manifest/schema.json` (and schema-v2 if needed), decode switch to handle v2/v3/v4 read-only conversion, digest functions version-aware, validation helpers; update frameworkmanifest export/preflight facts and tests, including storage:s3 v4 mapping and v4 postgres inference groundwork (dialect stored via selection.services when inferred; full inference in Task 7).

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator/manifest ./tools/generator/frameworkmanifest ./tools/generator/preflight`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator/manifest tools/generator/frameworkmanifest tools/generator/preflight
git commit -m "feat(manifest): add schema v5 with base services request fields"
```

---

### Task 6: Standalone base services generation and runtime wiring

**Files:**
- Modify: `tools/generator/frameworkmanifest/actions.go`, `export.go`, render templates (`catalog.go.tmpl`, `catalog_migration.go.tmpl`, `cli_main*.go.tmpl`, `assembly.go.tmpl`, compose/backup assets)
- Modify: `internal/assembly/assembly.go`, `internal/app/container.go`, `internal/app/bootstrap.go`
- Modify: generated profile template rendering in `frameworkmanifest` (Assembly.BaseServices)
- Test: `tools/generator/*_test.go`, `tools/generator/frameworkmanifest/*_test.go`, `internal/app`/`internal/assembly` tests, generated-project smoke via generator test

**Interfaces:**
- `assembly.Assembly.BaseServices []contract.BaseService`; `assembly.Run` passes `a.BaseServices` to `app.NewContainer(..., a.BaseServices)` or a new `BaseServices` parameter/option; `requiredBaseServices(caps, drivers, base)` unions all; `Container` constructs db/redis/kafka/rabbitmq/s3 states from this union.
- Generator file selection:
  - `includeDatabase(sel)` uses base services; Redis real/empty selection uses `BaseServiceRedis`, not `len(copy)==0`; no-capability + db/redis generates real db/redis files.
  - `optionalKernelFiles`/rewriteActions select kafka/rabbitmq/s3 real/empty from base services; strip tags for selected files.
  - `configSections`: keep `db`/`id`/`ratelimit`/`redis`/`kafka`/`rabbitmq`/`s3` from base services (ratelimit only when redis; db/id only when db).
  - `cmd/cli` uses full migrate/seed template when DB present even with 0 capabilities; `activecaps.go`/catalog/migration templates compile with empty capability set; generated profile template renders `BaseServices`.
  - Compose/backup assets gated by base services.
- Generated projects with 0 capabilities + `--services=db:mysql,redis` must build and `migrate status`/`config check` work.

- [ ] **Step 1: Write failing generator/runtime tests**

```go
func TestServiceOnlyProjectUsesRealDBAndRedis(t *testing.T) {
	dir := generateProject(t, Request{Template:"minimal", Services:"db:mysql,redis", Deploy:"compose", NoTidy:true, Root: repoRoot})
	for _, f := range []string{"internal/app/container_db.go","internal/app/bootstrap_redis.go","internal/assembly/context_redis.go"} {
		require.FileExists(t, filepath.Join(dir, f))
	}
	require.FileExists(t, filepath.Join(dir, "internal/platform/db/postgres.go")) == false
	require.Contains(t, readFile(dir, "configs/app.yaml"), "db:")
	require.Contains(t, readFile(dir, "docker-compose.yml"), "mariadb")
	require.NotContains(t, readFile(dir, "go.mod"), "aws-sdk")
}
func TestAssemblyBaseServicesReachContainer(t *testing.T) {
	// NewContainer/requiredBaseServices test with base=[]contract.BaseService{BaseServiceKafka}
	require.True(t, requiredBaseServices(nil, nil, []contract.BaseService{contract.BaseServiceKafka})[contract.BaseServiceKafka])
}
func TestNoCapabilityRedisServiceDoesNotUseEmptyStub(t *testing.T) {
	sel := selection{declared:nil, copy:nil, baseServices: map[contract.BaseService]bool{contract.BaseServiceRedis:true}}
	require.Contains(t, selectedKernelFile(sel, "container_redis.go"), true)
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator/frameworkmanifest ./tools/generator ./internal/assembly -run 'ServiceOnly|BaseServices|RedisService' -v`
Expected: FAIL.

- [ ] **Step 3: Implement service-driven generation and runtime wiring**

Update `actions.go` file selection/config sections/rewrite tags; update `assembly.Assembly`, `Run`, `NewContainer` signatures/callers/tests; render `BaseServices` in generated profile template (imports/field); ensure zero-cap DB project generates `activecaps.go`/catalog/CLI migrate commands and all templates compile; update backup/compose assets for services. Keep 0-capability minimal default (no services) output unchanged.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/assembly ./internal/app ./tools/generator/frameworkmanifest ./tools/generator -run 'Assembly|ServiceOnly|Redis|Minimal'`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/assembly internal/app tools/generator
git commit -m "feat(generator): generate standalone base services without capabilities"
```

---

### Task 7: Replay upgrades/check/add and v4 dialect inference

**Files:**
- Modify: `tools/generator/upgrade.go`, `tools/generator/upgrade_plan.go`/workspace upgrade, `tools/generator/check.go`, `tools/generator/add.go`, `tools/generator/workspace/*`, `tools/generator/frameworkmanifest/export.go` (`ExportForAdd`/upgrade request)
- Modify: `internal/cli/actions/{add,upgrade,check}.go` if needed
- Test: `tools/generator/upgrade_test.go`, `upgrade_fixture_test.go`, `add_test.go`, `check_test.go`, `tools/generator/frameworkmanifest/*_test.go`

**Interfaces:**
- Upgrade request builder (`upgradeRequest`) uses manifest effective request: `composition.requested` + drivers + `selection.services` + `generation`; never treats `selection.template` as sole source; if `selection.template` set and exact match, capabilities equal template baseline anyway.
- `ExportForAdd` preserves existing `selection.services`, `composition.base_services`, `dbDialect`, generation; updates capabilities/drivers and recomputes effective base services.
- `jimu check` / `jimu upgrade` v4 compatibility: infer `db:postgres` only when effective services include db and project tree contains managed `internal/platform/db/postgres.go`; otherwise default mysql; no DB project keeps `selection.services=[]`.
- Legacy config key diagnostics in `jimu check`/upgrade: detect `queue.kafka.brokers`, `queue.rabbitmq.url`, `storage.endpoint/region/bucket/access_key/secret_key/path_style` in generated configs and report warning/diagnostic without rewriting user config.
- `jimu new` self-check/report/dry-run use v5 output; `capability add` support remains experimental unless exact match; manifest writer v5.

- [ ] **Step 1: Write failing tests**

```go
func TestUpgradeReplaysExtendedPresetAndServices(t *testing.T) {
	dir := generateProject(t, Request{Template:"auth", With:"mfa", Services:"db:postgres", Root: repoRoot})
	doc, err := frameworkmanifest.ExportForUpgrade(dir, ...)
	require.NoError(t, err)
	require.Contains(t, doc.Selection.Services, "db:postgres")
	require.Equal(t, doc.Selection.Capabilities, doc.Composition.Resolved)
}
func TestCapabilityAddPreservesExplicitServices(t *testing.T) {
	dir := generateProject(t, Request{Template:"minimal", Services:"db:mysql,redis", Root: repoRoot})
	doc, err := frameworkmanifest.ExportForAdd(dir, mustLoadManifest(t, dir), []string{"cache:memory"}, "", false, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"db:mysql","redis"}, doc.Selection.Services)
	require.Equal(t, []string{"db","redis"}, doc.Composition.BaseServices)
}
func TestV4PostgresDialectInferred(t *testing.T) {
	// v4 fixture with db capability and internal/platform/db/postgres.go -> db:postgres
	// no-DB fixture with leftover postgres.go -> no db service
}
func TestLegacyConfigKeyDiagnostic(t *testing.T) {
	// project with queue.kafka.brokers gets warning in check/upgrade plan, file unchanged
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator -run 'UpgradeReplays|CapabilityAddPreserves|V4Postgres|LegacyConfig' -v`
Expected: FAIL.

- [ ] **Step 3: Implement effective-request replay and v4 conversion**

Update upgrade/add/check builders to construct `frameworkmanifest.Request` from manifest fields (services, drivers, generation, requested capabilities); map v4 to v5 before replay; infer postgres dialect from managed postgres.go with effective DB check; add legacy config key diagnostics; update fixture tests and expected manifests v5.

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator ./tools/generator/frameworkmanifest ./tools/generator/workspace ./internal/cli/actions`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator internal/cli
git commit -m "feat(generator): replay effective selection for upgrade, check and add"
```

---

### Task 8: Docs, budgets and release notes

**Files:**
- Modify: `README.md` CLI options/examples, `docs/design/{capability-composition,profiles-and-project-generation,configuration-and-data-lifecycle}.md`, `docs/templates/v1/README.md`/`budgets.json` as required, `docs/releases/<version>.md` (current release file per CONTRIBUTING), `skills/jimu` if CLI paths/flags documented.
- Test: docs/gate tests (`make check-templates`, profile/contract checks, budget tests) and `go test ./tools/generator -run 'Budget|Preset|Matrix'`.

**Interfaces:** docs only plus budget values verified by tests.

- [ ] **Step 1: Update docs and budget fixtures**

Document additive presets with `--with`, `--services`/`--db` alias, MountNone/preflight fix, service-only generation, manifest v5/replay, v4 dialect inference, legacy config key diagnostics. Update budgets if full/max minimal seeds change; keep minimal/auth limits.

- [ ] **Step 2: Run verification gates**

Run: `make check-capabilities && make profiles-check && make check-templates && go test ./tools/generator/... ./internal/cli/...`
Expected: PASS.

- [ ] **Step 3: Commit (if permitted)**

```bash
git add README.md docs skills tools/generator/render
git commit -m "docs: document unified selection model and manifest v5"
```
