package generator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"jimu/tools/generator/frameworkmanifest"
	"jimu/tools/generator/manifest"
	"jimu/tools/generator/plan"
	"jimu/tools/generator/preflight"
	"jimu/tools/generator/render"
	upgradeplan "jimu/tools/generator/upgrade"
	"jimu/tools/generator/workspace"
)

// UpgradeOptions controls an explicit upgrade. Dir is the generated project;
// From optionally overrides framework source discovery.
type UpgradeOptions struct {
	Dir       string
	From      string
	NoTidy    bool
	Framework *manifest.Framework
	// IncludeDiff adds local-to-target text diffs to the read-only report.
	IncludeDiff bool
}

// UpgradeResult is the planner output. Applying it is the responsibility of
// ApplyUpgrade; the plan itself never mutates the project.
type UpgradeResult struct {
	Dir         string
	Module      string
	Resolution  frameworkmanifest.Resolution
	Previous    manifest.Document
	Target      manifest.Document
	Report      upgradeplan.Report
	Diagnostics []CheckDiagnostic
}

// UpgradeApplyResult is the committed transaction result. It embeds the plan
// that was applied so callers can print conflicts or a summary.
type UpgradeApplyResult struct {
	*UpgradeResult
	Changed         []string
	ManifestUpdated bool
	Verified        bool
}

// ErrUpgradeConflicts marks a plan that cannot be applied without manual
// resolution.
var ErrUpgradeConflicts = errors.New("upgrade plan has conflicts")

// ErrRetiredTemplate 表示项目由已退役的模板生成，无法再重建目标树。
// 旧模板的渲染路径已删除（v0.10.0），保留只读副本会长期维护死代码。
var ErrRetiredTemplate = errors.New("template is retired")

// upgradeVerify is replaceable in package tests; the CLI always uses the
// workspace build/test gate.
var upgradeVerify = workspace.Verify

type plannedUpgrade struct {
	UpgradeResult
	staging string
}

// PlanUpgrade renders the target template into a temporary directory and
// classifies every managed path against the manifest baseline and current
// project content. It never writes to the project directory.
func PlanUpgrade(opts UpgradeOptions) (*UpgradeResult, error) {
	planned, err := planUpgrade(opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(planned.staging) }()
	return &planned.UpgradeResult, nil
}

// ApplyUpgrade plans and commits an explicit upgrade. It refuses conflicts
// before writing, backs up every touched file, installs changed files, verifies
// the upgraded project, and updates the manifest as one transaction.
func ApplyUpgrade(opts UpgradeOptions) (*UpgradeApplyResult, error) {
	planned, err := planUpgrade(opts)
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(planned.staging) }()
	result := &UpgradeApplyResult{UpgradeResult: &planned.UpgradeResult}
	if planned.Report.HasConflicts() {
		return result, fmt.Errorf("%w: %d", ErrUpgradeConflicts, planned.Report.Count(upgradeplan.Conflict))
	}
	if err := planned.Report.VerifyLocal(planned.Dir); err != nil {
		return result, err
	}
	applied, err := workspace.ApplyUpgrade(workspace.UpgradeApplyOptions{
		ProjectRoot: planned.Dir,
		StagingRoot: planned.staging,
		Install:     upgradeInstallPaths(planned.Report),
		Target:      planned.Target,
		Verify:      upgradeVerify,
	})
	if err != nil {
		return result, err
	}
	result.Changed = applied.Changed
	result.ManifestUpdated = applied.ManifestUpdated
	result.Verified = applied.Verified
	return result, nil
}

func planUpgrade(opts UpgradeOptions) (*plannedUpgrade, error) {
	dir := absPath(opts.Dir)
	previous, err := workspace.LoadProjectManifest(dir)
	if err != nil {
		return nil, err
	}
	root, err := resolveSourceRoot(opts.From)
	if err != nil {
		return nil, err
	}
	request, err := upgradeRequest(previous, root, dir, opts.Framework)
	if err != nil {
		return nil, err
	}
	target, resolution, err := frameworkmanifest.ExportDetailed(request)
	if err != nil {
		return nil, err
	}
	if err := manifest.Validate(target); err != nil {
		return nil, fmt.Errorf("validate target manifest: %w", err)
	}
	if err := preflight.ValidateWithOverlay(target, frameworkmanifest.CompositionDescriptors()); err != nil {
		return nil, fmt.Errorf("target composition invalid: %w", err)
	}
	executionPlan, err := plan.Build(target)
	if err != nil {
		return nil, fmt.Errorf("build target plan: %w", err)
	}
	staging, err := os.MkdirTemp("", "jimu-upgrade-plan-")
	if err != nil {
		return nil, fmt.Errorf("create upgrade staging directory: %w", err)
	}
	keepStaging := false
	defer func() {
		if !keepStaging {
			_ = os.RemoveAll(staging)
		}
	}()
	rendered, err := render.Execute(render.Context{
		SourceRoot:  root,
		Destination: staging,
		Module:      request.Module,
		Plan:        executionPlan,
	})
	if err != nil {
		return nil, fmt.Errorf("render target template: %w", err)
	}
	if target.Generation.RuntimeClosure {
		if _, statErr := os.Stat(filepath.Join(staging, "go.mod")); statErr == nil {
			if err := workspace.TidyForClosure(staging); err != nil {
				return nil, fmt.Errorf("target go mod tidy before closure: %w", err)
			}
			if err := workspace.PruneRuntime(staging, workspace.RuntimePrune{
				Enabled: true, Module: request.Module, Roots: runtimeRoots(request.Module, target.Generation),
				Platforms: defaultClosurePlatforms, Tests: target.Generation.Tests,
			}); err != nil {
				return nil, fmt.Errorf("target runtime closure: %w", err)
			}
			rendered = workspace.Files(staging)
		} else if !os.IsNotExist(statErr) {
			return nil, fmt.Errorf("inspect staged go.mod: %w", statErr)
		}
	}
	if !opts.NoTidy {
		if _, statErr := os.Stat(filepath.Join(staging, "go.mod")); statErr == nil {
			if err := workspace.Tidy(staging); err != nil {
				return nil, fmt.Errorf("target go mod tidy: %w", err)
			}
		} else if !os.IsNotExist(statErr) {
			return nil, fmt.Errorf("inspect staged go.mod: %w", statErr)
		}
	}
	if err := workspace.MergeConfigs(dir, staging, target.Merges); err != nil {
		return nil, fmt.Errorf("merge target config: %w", err)
	}
	previousForClassify := previous
	targetFiles := workspace.FilterUserOwned(slices.Clone(rendered), target.UserOwned)
	_, reportErr := os.Stat(filepath.Join(dir, filepath.FromSlash(reportRelPath)))
	switch {
	case reportErr == nil:
		if err := workspace.WriteReport(staging, request.Module, target); err != nil {
			return nil, fmt.Errorf("refresh generated report: %w", err)
		}
		reportHashes, err := manifest.HashFiles(dir, []string{reportRelPath})
		if err != nil {
			return nil, fmt.Errorf("hash generated report: %w", err)
		}
		previousForClassify.GeneratedFiles = append(slices.Clone(previous.GeneratedFiles), reportRelPath)
		previousForClassify.GeneratedFileSHA256 = make(map[string]string, len(previous.GeneratedFileSHA256)+1)
		for path, hash := range previous.GeneratedFileSHA256 {
			previousForClassify.GeneratedFileSHA256[path] = hash
		}
		previousForClassify.GeneratedFileSHA256[reportRelPath] = reportHashes[reportRelPath]
		targetFiles = append(targetFiles, reportRelPath)
	case !os.IsNotExist(reportErr):
		return nil, fmt.Errorf("inspect generated report: %w", reportErr)
	}
	ownedPrefixes := slices.Concat(previous.UserOwned, target.UserOwned)
	previousForClassify.GeneratedFiles = workspace.FilterUserOwned(previousForClassify.GeneratedFiles, ownedPrefixes)
	baselineHashes := make(map[string]string, len(previousForClassify.GeneratedFiles))
	for _, rel := range previousForClassify.GeneratedFiles {
		if hash, ok := previousForClassify.GeneratedFileSHA256[rel]; ok {
			baselineHashes[rel] = hash
		}
	}
	previousForClassify.GeneratedFileSHA256 = baselineHashes
	planReport, err := upgradeplan.Classify(upgradeplan.Options{
		ProjectRoot: dir,
		Previous:    previousForClassify,
		TargetRoot:  staging,
		TargetFiles: targetFiles,
		Merged:      upgradeMergeDestinations(target.Merges),
		IncludeDiff: opts.IncludeDiff,
	})
	if err != nil {
		return nil, err
	}
	if err := classifyUserOwnedSeeds(&planReport, dir, staging, rendered, target.UserOwned); err != nil {
		return nil, err
	}
	target.GeneratedFiles = workspace.FilterUserOwned(slices.Clone(rendered), target.UserOwned)
	target.GeneratedFileSHA256, err = manifest.HashFiles(staging, target.GeneratedFiles)
	if err != nil {
		return nil, err
	}
	target.Digest = ""
	digest, err := manifest.Digest(target)
	if err != nil {
		return nil, err
	}
	target.Digest = digest
	keepStaging = true
	return &plannedUpgrade{UpgradeResult: UpgradeResult{
		Dir:         dir,
		Module:      request.Module,
		Resolution:  resolution,
		Previous:    previous,
		Target:      target,
		Report:      planReport,
		Diagnostics: legacyConfigDiagnostics(dir),
	}, staging: staging}, nil
}

// classifyUserOwnedSeeds appends seed entries for rendered user-owned files
// the upgrade plan would touch. Existing regular files are skipped entirely,
// missing seeds are installed, and non-regular paths fail closed as conflicts.
func classifyUserOwnedSeeds(report *upgradeplan.Report, projectRoot, targetRoot string, rendered, prefixes []string) error {
	if len(prefixes) == 0 {
		return nil
	}
	seeds := make([]string, 0, 1)
	for _, rel := range rendered {
		if manifest.IsUserOwned(rel, prefixes) {
			seeds = append(seeds, rel)
		}
	}
	if len(seeds) == 0 {
		return nil
	}
	hashes, err := manifest.HashFiles(targetRoot, seeds)
	if err != nil {
		return err
	}
	for _, rel := range seeds {
		path := filepath.Join(projectRoot, filepath.FromSlash(rel))
		info, statErr := os.Lstat(path)
		switch {
		case statErr == nil:
			if info.Mode().IsRegular() {
				continue
			}
			report.Entries = append(report.Entries, upgradeplan.Entry{
				Path: rel, Category: upgradeplan.Conflict, Action: upgradeplan.ActionKeep,
				Reason:       "user-owned path exists locally but is not a regular file",
				LocalExists:  true,
				TargetExists: true,
				TargetSHA256: hashes[rel],
			})
			report.Counts[upgradeplan.Conflict]++
		case os.IsNotExist(statErr):
			report.Entries = append(report.Entries, upgradeplan.Entry{
				Path: rel, Category: upgradeplan.New, Action: upgradeplan.ActionInstall,
				Reason:       "user-owned seed is missing locally; the upgrade restores it",
				TargetExists: true,
				TargetSHA256: hashes[rel],
			})
			report.Counts[upgradeplan.New]++
		default:
			report.Entries = append(report.Entries, upgradeplan.Entry{
				Path: rel, Category: upgradeplan.Conflict, Action: upgradeplan.ActionKeep,
				Reason:       "user-owned seed path is blocked by a non-directory parent",
				LocalExists:  true,
				TargetExists: true,
				TargetSHA256: hashes[rel],
			})
			report.Counts[upgradeplan.Conflict]++
		}
	}
	order := upgradeplan.CategoryOrder()
	rank := func(category upgradeplan.Category) int {
		if index := slices.Index(order, category); index >= 0 {
			return index
		}
		return len(order)
	}
	sort.SliceStable(report.Entries, func(i, j int) bool {
		ri, rj := rank(report.Entries[i].Category), rank(report.Entries[j].Category)
		if ri != rj {
			return ri < rj
		}
		return report.Entries[i].Path < report.Entries[j].Path
	})
	return nil
}

func upgradeMergeDestinations(actions []manifest.MergeAction) []string {
	var out []string
	for _, action := range actions {
		if action.Strategy == "sections" {
			out = append(out, action.Destination)
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}

func upgradeInstallPaths(report upgradeplan.Report) []string {
	var out []string
	for _, entry := range report.Entries {
		if entry.Action == upgradeplan.ActionInstall {
			out = append(out, entry.Path)
		}
	}
	sort.Strings(out)
	return out
}

func upgradeRequest(previous manifest.Document, root, projectDir string, framework *manifest.Framework) (frameworkmanifest.Request, error) {
	switch previous.Selection.Template {
	case "basic-api", "auth-api":
		return frameworkmanifest.Request{}, fmt.Errorf(
			"%w: project was generated with retired template %q and cannot be upgraded. "+
				"Regenerate with --profile=minimal|auth|full (or --with) and merge your application code",
			ErrRetiredTemplate, previous.Selection.Template)
	}
	module := moduleFromManifest(previous)
	if module == "" {
		module, _ = moduleOf(filepath.Join(projectDir, "go.mod"))
	}
	if module == "" {
		return frameworkmanifest.Request{}, fmt.Errorf("cannot determine project module: manifest has no module rewrite and go.mod is unreadable")
	}
	request := frameworkmanifest.Request{
		Root:      root,
		Module:    module,
		Shape:     previous.Selection.Shape,
		Framework: framework,
	}
	if previous.Generation != nil {
		generation := *previous.Generation
		generation.ToolsResolved = slices.Clone(previous.Generation.ToolsResolved)
		generation.Deploy = slices.Clone(previous.Generation.Deploy)
		request.Generation = &generation
	}
	if previous.Composition == nil {
		return frameworkmanifest.Request{}, fmt.Errorf("manifest has no reproducible selection (composition is missing)")
	}
	// 升级按 manifest 的生效请求重建：composition.requested、驱动、显式基础
	// 服务和 generation。模板只是精确匹配时的标识，不再作为唯一重放来源。
	request.With = strings.Join(previous.Composition.Requested, ",")
	request.Drivers = cloneSelectedDrivers(previous.Composition.Drivers)
	request.Services = strings.Join(previous.Selection.Services, ",")
	return request, nil
}

func cloneSelectedDrivers(drivers map[string][]string) map[string][]string {
	if len(drivers) == 0 {
		return nil
	}
	out := make(map[string][]string, len(drivers))
	for name, values := range drivers {
		out[name] = slices.Clone(values)
	}
	return out
}
