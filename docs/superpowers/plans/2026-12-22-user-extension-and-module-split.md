# User Extension Entry and Multi-Module Split Implementation Plans

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Provide every generated project a user-owned `internal/business` extension hook that upgrades never overwrite, then split the framework repository into `jimu` and `jimu/tools` Go modules without changing generated project behavior.

**Architecture:** `assembly.Assembly` gains an optional `Extension` hook invoked after capability wiring and before Seed/Bootstrap; generated profiles wire `business.Register`; manifest v5 `user_owned` paths are seeded but excluded from managed digests and upgrade writes. After that, move CLI/generator/tooling into `tools/go.mod` (`jimu/tools`) with a build-time template-bundle archive, module-aware generator copy rules and module-aware Makefile/CI scripts.

**Tech Stack:** Go 1.27 modules, build tags, deterministically generated template archive, existing manifest/workspace transaction and CI shard scripts.

**Spec:** `docs/superpowers/specs/2026-12-22-selection-request-and-multi-module-design.md` (§5, §6)

## Prerequisite

- Plans `2026-12-22-base-services-and-kernel-clients.md` and `2026-12-22-selection-model-and-manifest-v5.md` are complete (manifest v5 with `user_owned` field, unified request replay).

## Global Constraints

- Do not run `git commit`/`git push` unless the user explicitly asks.
- `internal/business/` is user-owned: never included in managed file digests, never overwritten/deleted by upgrade/add; seed only when absent; non-regular file conflicts fail closed.
- Extension module descriptor is `MountSelfManaged` (or `MountPublic`); it must not require a framework protected middleware provider and must not enter catalog/resolution/`capabilities.enabled`/`/capabilities`/permissions/migrations/support matching.
- Generated projects remain single Go module; nested module files (`go.mod`/`go.sum`) are never copied into generated projects.
- Dependency direction only `jimu/tools → jimu`; root module must not import `jimu/tools/...`.
- No `go:embed` across module boundaries; template bundle uses a generated archive embedded inside the tools module behind the release build tag; dev/external source path keeps working.
- Root module `go test ./...` excludes tools/CLI/generator tests while `make check` still covers both modules.
- Chinese docs/comments match existing repository style; update README/Makefile/CI/docs/release notes when behavior or commands change.

## Review Focus

- `internal/business` route mounted with custom JWT middleware starts and serves without auth/apikey; extension errors fail startup.
- Upgrade with user-modified `business.go` and extra files under `internal/business/` produces no conflict and preserves contents; deleting seed is healed only when missing; path occupied by a directory/file conflict fails and rolls back.
- Generated project without enabled Kafka/RabbitMQ/S3 still omits those packages/deps; full/auth/minimal output parity preserved after moving CLI/generator into tools module.
- Release CLI built from `tools` module embeds the generated archive and lists the same bundle content as checkout; dev build without archive still works through external source.
- Running `go test ./...` in root does not exercise tools module packages; `scripts/test_shards.sh` verify covers every package in both modules once.
- `frameworkRoot()` and copy/template actions still find source files after moving `cmd/jimu`, `cmd/cli`, `internal/cli`, `internal/templatesource`, and bundle code.

## File Structure — Part A (User Extension)

**Create**

- `tools/generator/render/templates/project/business.go.tmpl` — user-owned seed.
- `internal/assembly/extension_test.go` — hook order/failure tests.
- `tools/generator/extension_test.go` — generated project route/upgrade preservation tests.

**Modify**

- `internal/assembly/assembly.go` — `Extension func(*Context) error`; invoke in `Run`.
- `tools/generator/frameworkmanifest/{export,actions}.go` — profile template hook, business template action, `UserOwned` field population.
- `tools/generator/render/templates/project/assembly.go.tmpl` — import `jimu/internal/business`, `Extension: business.Register`.
- `tools/generator/workspace/{stage,create,upgrade}.go` and `tools/generator/manifest/{model,validate,decode}.go` — user-owned digest/check/upgrade exclusions and seed healing.
- `tools/generator/{check,upgrade,add}.go` — ignore user-owned paths; seed when missing.

## File Structure — Part B (Multi-Module)

**Create**

- `tools/go.mod`, `tools/go.sum` — module `jimu/tools`, `require jimu v0.0.0`, `replace jimu => ..`.
- `tools/internal/templatebundle/{bundle.go,bundle_release.go}` — archive embed behind `release` build tag + unpack/materialize; move bundle roots/list.
- `tools/cmd/bundlepack/main.go` (or extend `tools/bundlemeta`) — deterministic archive packer from `BundleRoots`.
- `scripts/check_dependency_direction.sh` and/or Go test — root must not import `jimu/tools`.

**Modify**

- Move `cmd/jimu`, `cmd/cli`, `internal/cli`, `internal/templatesource`, `bundle.go` into `tools/` module paths (`tools/cmd/jimu`, `tools/cmd/cli`, `tools/internal/cli`, `tools/internal/templatesource`, `tools/internal/templatebundle`); update imports/ldflags/tests.
- `tools/generator/frameworkmanifest/actions.go` — remove `cmd/cli` from `kernelDirs`/excludes; skip nested `go.mod`/`go.sum`; synthesize template `go.mod`/`go.sum` from root + tools baselines.
- `tools/generator/layout.go`/`source.go` — `frameworkRoot()` walks past `jimu/tools` to `jimu` root (test from tools dir).
- `Makefile`, `scripts/{test_shards,check_profiles,clean_room_e2e,test_makefile_contract}.sh`, `.github/workflows/{ci,ci-scaffold,release}.yml`, `.golangci.yml`, `.air.toml`, `githooks`, `.github/dependabot.yml` — module-aware commands/caches/coverage/sharding/release.
- `README.md`, `docs/CONTRIBUTING.md`, `docs/design/profiles-and-project-generation.md`, `docs/releases/<version>.md`, `skills/jimu` — module dev commands and layout.

---

## Part A — User Extension

### Task A1: `assembly.Assembly.Extension` hook

**Files:**
- Modify: `internal/assembly/assembly.go`
- Create: `internal/assembly/extension_test.go`
- Test: `internal/assembly/extension_test.go`, `internal/assembly/wirefor_test.go`

**Interfaces:**
```go
type Assembly struct {
	// ... existing fields ...
	Extension func(*Context) error // nil = no extension
}
```
- `Run` calls `a.Extension(ctx)` after `WireFor` succeeds and before `a.Seed`/`Bootstrap`; wraps error as `extension: %w`; extension may call `ctx.Register`, `ctx.RegisterComponent`, `ctx.RegisterJob`, `ctx.Provide` before Bootstrap sees them.
- `WireFor`, `ProbeAssemblyAt`, `Resolve` do not invoke Extension (only `Run`).

- [ ] **Step 1: Write failing tests**

```go
func TestRunCallsExtensionBeforeSeedAndBootstrap(t *testing.T) {
	// assembly with empty capabilities; Extension sets a flag; Seed asserts flag; use testable Run pieces/seam
	// and a failing Extension returns error containing "extension".
}
func TestWireForDoesNotInvokeExtension(t *testing.T) {
	called := false
	_, _, err := WireFor(testContainer(t), testSections(t), nil, Assembly{Extension: func(*Context) error { called = true; return nil }}, nil)
	require.NoError(t, err); require.False(t, called)
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/assembly -run Extension -v`
Expected: FAIL because `Extension` field does not exist.

- [ ] **Step 3: Implement hook invocation and error wrapping**

Add field and call sequence; update any `Assembly` literals in tests if needed; ensure nil extension is no-op. Update generated `assembly.go.tmpl` in Task A2.

- [ ] **Step 4: Run focused tests**

Run: `go test ./internal/assembly`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add internal/assembly
git commit -m "feat(assembly): add optional extension hook before seed and bootstrap"
```

---

### Task A2: Generated `internal/business` seed and profile template hook

**Files:**
- Create: `tools/generator/render/templates/project/business.go.tmpl`
- Modify: `tools/generator/render/templates/project/assembly.go.tmpl`
- Modify: `tools/generator/frameworkmanifest/actions.go`, `export.go`
- Test: `tools/generator/extension_test.go`, template/golden tests

**Interfaces:**
- Seed file `internal/business/business.go` (template imports `jimu/internal/assembly` and `jimu/internal/contract`; module rewrite action converts `jimu`→target module):
  - `type Module struct { ctx *assembly.Context }`, `NewModule`, `Name() string` returns `"business"`, `Descriptor() contract.Descriptor` returns `{Name:"business", Mount: contract.MountSelfManaged}`, `RegisterHTTP(contract.Router)`, `RegisterJobs(contract.JobRegistry)`, `RegisterEvents(contract.EventBus)`, `Register(ctx *assembly.Context) error { return ctx.Register(NewModule(ctx)) }`.
- Profile template adds import `"jimu/internal/business"` and field `Extension: business.Register`.
- Manifest v5 `user_owned` set to `["internal/business/"]` for all templates; seed is written by a `TemplateAction` to `internal/business/business.go`; export/manifest validation accepts it.

- [ ] **Step 1: Write failing generation test**

```go
func TestGeneratedProjectHasBusinessSeedAndExtension(t *testing.T) {
	dir := generateProject(t, Request{Template:"minimal", Root: repoRoot})
	require.FileExists(t, filepath.Join(dir, "internal/business/business.go"))
	prof := readFile(t, dir, "internal/profiles/minimal/assembly.go")
	require.Contains(t, prof, "Extension: business.Register")
	require.Contains(t, prof, `"example.com/app/internal/business"`)
	m := mustLoadManifest(t, dir)
	require.Contains(t, m.UserOwned, "internal/business/")
	require.NotContains(t, m.GeneratedFileSHA256, "internal/business/business.go")
}
```

- [ ] **Step 2: Run test to verify failure**

Run: `go test ./tools/generator -run GeneratedProjectHasBusinessSeed -v`
Expected: FAIL.

- [ ] **Step 3: Implement template, actions, user_owned manifest population**

Add template file with Chinese comments; add TemplateAction in `buildDocument`/actions for every shape; update profile template; set `manifest.UserOwned`; ensure template/render module rewrite handles imports; update budgets/goldens after verifying builds.

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator -run 'GeneratedProjectHasBusinessSeed|Preset|Template'`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator
git commit -m "feat(generator): seed user-owned business extension package"
```

---

### Task A3: User-owned exclusion, upgrade preservation and seed healing

**Files:**
- Modify: `tools/generator/manifest/{validate,decode}.go` — `user_owned` validation (already modelled in selection plan if present; ensure path rules).
- Modify: `tools/generator/workspace/{stage,create,upgrade}.go`, `tools/generator/{check,upgrade,add}.go`
- Test: `tools/generator/upgrade_test.go`, `upgrade_fixture_test.go`, `check_test.go`, `add_test.go`

**Interfaces:**
- `manifest.IsUserOwned(path string, prefixes []string) bool` — clean path prefix check (`internal/business/`).
- Workspace create/upgrade excludes user-owned paths from `GeneratedFiles`/`GeneratedFileSHA256`; check ignores drift under them; upgrade plan skips them entirely.
- Upgrade/add: if target manifest/profile expects `internal/business/business.go` and path missing, add seed render (through normal transaction); if path exists as non-regular file or directory conflict, fail with `conflict`; if file exists, never modify; build/test failure rolls back transaction including newly healed seed.
- v4/v5 old project upgrade: add `internal/business/` seed when missing; existing files untouched. `jimu check` reports missing seed for projects whose profile template references `business.Register` (or upgrades fail build with clear error); plan choice: seed on upgrade before build.

- [ ] **Step 1: Write failing tests**

```go
func TestUpgradePreservesUserBusinessFiles(t *testing.T) {
	dir := generateProject(...)
	writeFile(dir, "internal/business/business.go", "package business\n// user edit\n")
	writeFile(dir, "internal/business/jwt.go", "package business\n// custom\n")
	require.NoError(t, runUpgrade(dir, ...))
	require.Contains(t, readFile(dir, "internal/business/business.go"), "user edit")
	require.FileExists(t, filepath.Join(dir, "internal/business/jwt.go"))
}
func TestUpgradeHealsMissingBusinessSeed(t *testing.T) {
	dir := generateProject(...)
	os.Remove(filepath.Join(dir, "internal/business/business.go"))
	require.NoError(t, runUpgrade(dir, ...))
	require.FileExists(t, filepath.Join(dir, "internal/business/business.go"))
}
func TestCheckIgnoresUserOwnedDrift(t *testing.T) {
	dir := generateProject(...)
	writeFile(dir, "internal/business/business.go", "package business\n// edited\n")
	res := runCheck(dir)
	require.Empty(t, res.ConflictPathsForUserOwned())
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator -run 'UserBusiness|HealsMissing|IgnoresUserOwned' -v`
Expected: FAIL.

- [ ] **Step 3: Implement exclusion and healing**

Add `IsUserOwned` helper/validation; filter generated files before digest; skip user-owned paths in drift and upgrade plans; inject seed action only when missing in upgrade/add; preserve non-regular conflict behavior; update fixture tests.

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator ./tools/generator/workspace ./tools/generator/manifest`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator
git commit -m "fix(generator): preserve user-owned business files across upgrades"
```

---

### Task A4: Generated extension route smoke and docs

**Files:**
- Test: `tools/generator/extension_test.go` (or scaffold test) generated project route test
- Modify: `README.md`, `docs/design/profiles-and-project-generation.md`, `docs/templates/v1/README.md`/budgets if needed, `docs/releases/<version>.md`

**Interfaces:** docs and test only.

- [ ] **Step 1: Add generated-project smoke test**

Generate a `--with=db:mysql --services=redis` (or `minimal --services=db:mysql,redis`) project; rewrite `internal/business/business.go` in test temp copy to add a custom JWT middleware + `GET /api/v1/business/ping` using `ctx.Redis()`/`ctx.DB()`; run `go build ./...` and a generated Go test hitting the route with `httptest`, asserting 200 and no auth/apikey required. Use existing generator test helpers and avoid network/DB if possible (or use sqlite/in-memory test container patterns already in repo).

- [ ] **Step 2: Run test and verify**

Run: `go test ./tools/generator -run 'BusinessExtensionSmoke' -v`
Expected: PASS after adding test setup; if reusing existing template test helpers, keep runtime under a few seconds.

- [ ] **Step 3: Update docs/budgets**

Document `internal/business` layout, hook contract, `user_owned` semantics, code style/tooling (gofmt/golangci-lint/logcheck/tenant/response rules), and upgrade behavior. Update template budgets/test expectations; `make check-templates`.

- [ ] **Step 4: Commit (if permitted)**

```bash
git add tools/generator README.md docs
git commit -m "test(generator): verify user business extension route and document contract"
```

---

## Part B — Same-Repo Multi-Module Split

Execution note: land Part A first; Part B has no generated-project behavior change beyond Part A.

### Task B1: Create `tools` module and move CLI/tooling packages

**Files:**
- Create: `tools/go.mod` (`module jimu/tools`), `tools/go.sum`
- Move: `cmd/jimu` → `tools/cmd/jimu`; `cmd/cli` → `tools/cmd/cli`; `internal/cli` → `tools/internal/cli`; `internal/templatesource` → `tools/internal/templatesource`; `bundle.go`/`bundle_test.go` → `tools/internal/templatebundle/` (temporary direct embed still works because archive not yet; move bundle roots)
- Modify: imports/tests in moved packages; `Makefile` build targets; `scripts/clean_room_e2e.sh`; `.github/workflows/*`; `cmd/jimu` ldflags paths; root `go.mod`/`go.sum` tidy; root `tools` references (`internal/templatesource` references moved)
- Test: root/tools module tests; dependency gate

**Interfaces:**
- `tools/go.mod`:
```
module jimu/tools
go 1.27
require jimu v0.0.0
replace jimu => ..
```
- Root module must not import `jimu/tools/...`; tools module imports `jimu/internal/...` allowed by Go internal rule (`jimu/tools` shares `jimu` prefix).
- `tools/generator` import paths remain `jimu/tools/...`; moved CLI imports update from `jimu/internal/cli/...` to `jimu/tools/internal/cli/...`; templatesource from `jimu/internal/templatesource` to `jimu/tools/internal/templatesource`.
- Add check (Go test or script) asserting `go list -deps ./...` in root has no `jimu/tools` prefix.

- [ ] **Step 1: Baseline tests and move**

Run before move: `go test ./cmd/... ./internal/cli/... ./tools/...` (record baseline). Create `tools/go.mod`, move files with `git mv` (or `mv` if git commands not permitted), update imports and Makefile/workflow package paths (`go -C tools build ./cmd/jimu`, `go -C tools build ./cmd/cli`, etc.), run `go mod tidy` in root and tools separately, and verify `frameworkRoot()` finds root `jimu` module from tools dir (add unit test in `tools/generator/layout_test.go`).

- [ ] **Step 2: Run module tests and dependency gate**

Run:
`go test ./...` (root; must exclude tools packages)
`go -C tools test ./...`
`make build-server && make build-cli`
Expected: PASS; `go list ./...` root has no `tools/...`.

- [ ] **Step 3: Commit (if permitted)**

```bash
git add -A cmd internal tools Makefile scripts .github go.mod go.sum
git commit -m "refactor(repo): split CLI and tooling into jimu/tools module"
```

---

### Task B2: Template bundle archive and release build tag

**Files:**
- Create: `tools/internal/templatebundle/{bundle.go,bundle_release.go,bundle_test.go}`, packer `tools/cmd/bundlepack/main.go` (or `tools/internal/templatebundle/pack`)
- Move/modify `BundleRoots`/materialize logic; modify `tools/internal/templatesource` if separate; modify release workflows/Makefile (`bundle-pack`, `release-check`, `bundle-check`), `tools/generator/frameworkmanifest/actions.go` if bundle metadata references paths.

**Interfaces:**
- Packer reads `BundleRoots` from repo checkout (works from tools module; resolves repo root by module `jimu`), produces deterministic tar/zip archive (`tools/internal/templatebundle/assets/template-bundle.tar.gz` or build output), includes files in nested module trees, excludes volatile artifacts (`.git`, `bin`, cache/logs/secrets/backups) and preserves relative paths.
- `bundle_release.go` (`//go:build release`) embeds archive; `bundle.go` (`//go:build !release`) returns `templatesource.External`/checkout resolution (no embed file requirement). Dev/test build without archive compiles; release build workflow runs packer then `go -C tools build -tags release`.
- `templatesource` materialization unpacks archive to temp root with same layout; `jimu version` reports bundle metadata from new package; `bundle-check` validates archive file set/hash vs packer output; `bundle-meta`/`template-bundle.json` source paths updated.
- No `go:embed` re-exported to root module (root must not require templatebundle).

- [ ] **Step 1: Write failing archive tests**

```go
func TestBundleArchiveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, Pack(repoRoot, filepath.Join(dir, "bundle.tar.gz")))
	files := ListArchive(t, filepath.Join(dir, "bundle.tar.gz"))
	require.Contains(t, files, "internal/capabilities/user/module.go")
	require.Contains(t, files, "tools/checkcapabilities/main.go")
	require.NotContains(t, files, "tools/go.mod")
	require.Equal(t, files, ListGitTrackedBundleRoots(t, repoRoot))
}
func TestDevBuildResolvesCheckout(t *testing.T) { /* no release tag, no archive file */ }
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go -C tools test ./internal/templatebundle -run BundleArchive -v`
Expected: FAIL.

- [ ] **Step 3: Implement packer/archive embed/materialize and release workflow**

Implement deterministic packing (sorted paths, fixed mtime/mode), embed behind `release` tag, update `templatesource` resolution, version/ldflags package paths, release workflow steps, `bundle-check`/`bundle-sync` Make targets. Ensure `go test ./...` root and `go -C tools test ./...` (dev, no release tag) pass; add release-tag build check in CI/release script.

- [ ] **Step 4: Run focused tests**

Run: `go -C tools test ./internal/templatebundle ./internal/templatesource ./cmd/jimu` and `make bundle-check`
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools Makefile scripts .github
git commit -m "build(tools): embed template bundle from generated archive"
```

---

### Task B3: Generator copy rules, go.mod baseline and source-root parity

**Files:**
- Modify: `tools/generator/frameworkmanifest/actions.go` (`kernelDirs` remove `cmd/cli`, skip nested `go.mod`/`go.sum`; tool source copies; `kernelFiles`/exclude cleanup)
- Modify: `tools/generator/layout.go`/`source.go` if source resolution needs tools-module awareness; `tools/generator/workspace/*` for go.mod synthesis/pruning
- Test: `tools/generator/*_test.go`, `frameworkmanifest/actions_test.go`, generated budget/parity tests

**Interfaces:**
- `copyActions`/`copyTree` skip any nested module marker files (`go.mod`, `go.sum`) under copied subtrees except the root module baseline intentionally consumed for generated project.
- Template `go.mod`/`go.sum` synthesis: merge requirements from root `go.mod` and tools `go.mod` (versions from repo; same-version conflict resolution deterministic), rewrite module path; then existing `go mod tidy`/prune trims unused. Generated projects keep tool deps required by copied `tools/checkcapabilities`/`tools/logcheck`/`tools/internal/*` and template TUI deps (e.g., bubbletea) when selected.
- `kernelDirs` removes `cmd/cli` (all generated `cmd/cli` files come from templates); remove dead `kernelExcludes` entries. Tool copy sources remain `tools/checkcapabilities`, `tools/logcheck`, `tools/internal/heavydeps`, `tools/internal/profileassets`.
- Generated project output parity: compare generated minimal/auth/full snapshots (excluding intended A/C changes) before/after split; budgets unchanged.

- [ ] **Step 1: Write failing tests**

```go
func TestGeneratedProjectDoesNotCopyNestedModuleFiles(t *testing.T) {
	dir := generateProject(t, Request{Template:"auth", Root: repoRoot})
	require.NoFileExists(t, filepath.Join(dir, "tools/go.mod"))
	require.FileExists(t, filepath.Join(dir, "go.mod"))
	require.Contains(t, readFile(dir, "go.mod"), "module example.com/app")
	require.NotContains(t, readFile(dir, "go.mod"), "replace jimu")
}
func TestGeneratedGoModKeepsCheckcapabilitiesDeps(t *testing.T) {
	dir := generateProject(t, Request{Template:"auth", Root: repoRoot})
	require.Contains(t, readFile(dir, "go.mod"), "golang.org/x/tools")
}
func TestGeneratedCLIComesFromTemplatesOnly(t *testing.T) { /* no missing cmd/cli source copy error */ }
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./tools/generator -run 'NestedModule|CheckcapabilitiesDeps|CLIComesFromTemplates' -v`
Expected: FAIL.

- [ ] **Step 3: Implement copy exclusion, baseline merge, template source cleanup**

Update generator actions/copy/rewrite; synthesize go.mod/go.sum; update frameworkmanifest source root handling if needed; add tests for `frameworkRoot()` from `tools/`; re-run budget/parity tests.

- [ ] **Step 4: Run focused tests**

Run: `go test ./tools/generator/... ./tools/generator/frameworkmanifest/...` (from tools module: `go -C tools test ./generator/...` or moved package path)
Expected: PASS.

- [ ] **Step 5: Commit (if permitted)**

```bash
git add tools/generator
git commit -m "fix(generator): adapt copy and go.mod synthesis to multi-module repo"
```

---

### Task B4: Module-aware Makefile, scripts, CI and docs

**Files:**
- Modify: `Makefile`, `scripts/test_shards.sh`, `scripts/check_profiles.sh`, `scripts/clean_room_e2e.sh`, `scripts/test_makefile_contract.sh`, `.github/workflows/{ci,ci-scaffold,release}.yml`, `.golangci.yml` usage, `.air.toml`, `githooks`, `.github/dependabot.yml`, `README.md`, `docs/CONTRIBUTING.md`, `docs/design/profiles-and-project-generation.md`, `docs/releases/<version>.md`, `skills/jimu` if needed
- Test: run all make targets/gates relevant; shard coverage verify.

**Interfaces / commands:**
- Root module commands run from repo root: `go test ./...`, `go build ./cmd/server`, `make build-server`, `make dev`, root shards.
- Tools module commands: `go -C tools test ./...`, `go -C tools build ./cmd/jimu`, `go -C tools run ./profileoverlay ...`, `go -C tools run ./...`; profile overlay still passes to root `go build -overlay`; scripts resolve repo root explicitly.
- `make test`/`make check` cover both modules; `make check-capabilities`, `profiles-check`, `compose-report`, `bundle-*`, `release-check`, `clean-room-e2e`, `test-scaffold-*`, `swagger`, `vet`, `fmt`, `lint`, `govulncheck` work per module; CI shards separate module package sets and merge coverage with module-path normalized prefixes; `verify` union guard covers every package/test exactly once; shard weights file path/module handled.
- Dependabot covers `/` and `/tools`; release workflow builds CLI in tools module with bundle archive + release tag; docs updated.

- [ ] **Step 1: Update Makefile and scripts**

Add module helper variables/targets (`ROOT_GO`, `TOOLS_GO`); update targets one by one; refactor `scripts/test_shards.sh` to enumerate modules (`go list ./...` in root and `go -C tools list ./...` in tools), normalize coverage/package names, keep shard weight balancing and verify guard; update `check_profiles.sh` to call tools binaries via module command while keeping artifact paths identical.

- [ ] **Step 2: Update workflows/configs/docs**

CI: cache keys include module; matrix/shard jobs run per module; release job runs bundle pack then tools build with `-tags release`, verifies archive, builds template-bundle.json; `.golangci.yml` invocation per module (root config path explicit); `.air.toml` stays root server; dependabot `/tools`.

- [ ] **Step 3: Run module-aware verification**

Run:
- `make check`
- `make check-capabilities`
- `make profiles-check`
- `make bundle-check`
- `bash scripts/test_shards.sh verify`
- `go test ./...` (root) and `go -C tools test ./...`
- build release CLI with release tag + archive and smoke `jimu version`/`jimu new --dry-run`
Expected: PASS; root `go test ./...` output contains no tools module packages.

- [ ] **Step 4: Commit (if permitted)**

```bash
git add Makefile scripts .github .air.toml githooks README.md docs skills
git commit -m "build(repo): make tooling, CI and docs module-aware"
```
