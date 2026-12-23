// Package workspace owns the filesystem transaction around manifest execution.
package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"jimu/tools/generator/manifest"
	"jimu/tools/generator/plan"
	"jimu/tools/generator/render"
	"jimu/tools/generator/report"
	"jimu/tools/internal/projectmetrics"
)

const manifestRel = ".jimu/manifest.json"

type RuntimePrune struct {
	Enabled   bool
	Module    string
	Roots     []string
	Platforms []Platform
	Tests     string
}

type CreateOptions struct {
	Target     string
	SourceRoot string
	Module     string
	Force      bool
	NoTidy     bool
	DryRun     bool
	Report     bool
	Prune      RuntimePrune

	// NoSelfCheck is reserved for package-level tests and callers that provide
	// their own verification. The CLI keeps the default fail-closed behavior.
	NoSelfCheck bool
}

type UpdateOptions struct {
	ProjectRoot string
	SourceRoot  string
	Module      string
	Force       bool
	DryRun      bool
	NoTidy      bool
	NoSelfCheck bool
	Report      bool
	Prune       RuntimePrune
}

type Result struct {
	Target    string
	Module    string
	Shape     string
	Files     []string
	Changed   []string
	Removed   []string
	FileCount int
}

func Create(doc manifest.Document, opts CreateOptions) (Result, error) {
	executionPlan, err := plan.Build(doc)
	if err != nil {
		return Result{}, err
	}
	if opts.SourceRoot == "" || opts.Target == "" {
		return Result{}, fmt.Errorf("source root and target are required")
	}
	module := moduleFromDocument(doc, opts.Module)
	if module == "" {
		return Result{}, fmt.Errorf("module is required")
	}
	target, err := filepath.Abs(opts.Target)
	if err != nil {
		return Result{}, fmt.Errorf("resolve target: %w", err)
	}
	files := append(FilterUserOwned(slices.Clone(executionPlan.GeneratedFiles), doc.UserOwned), manifestRel)
	sort.Strings(files)
	result := Result{Target: target, Module: module, Shape: doc.Selection.Shape, Files: files, FileCount: len(files)}
	if opts.DryRun {
		return result, nil
	}
	if err := validateCreateTarget(target, opts.Force); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return Result{}, fmt.Errorf("create target parent: %w", err)
	}
	staging, err := createStage(target)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	rendered, err := render.Execute(render.Context{
		SourceRoot:  opts.SourceRoot,
		Destination: staging,
		Module:      module,
		Plan:        executionPlan,
	})
	if err != nil {
		return Result{}, err
	}
	if opts.Prune.Enabled {
		if err := TidyForClosure(staging); err != nil {
			return Result{}, fmt.Errorf("go mod tidy before closure: %w", err)
		}
		if err := pruneStage(staging, opts.Prune); err != nil {
			return Result{}, err
		}
		doc.GeneratedFiles = FilterUserOwned(listFiles(staging), doc.UserOwned)
	} else {
		doc.GeneratedFiles = FilterUserOwned(slices.Clone(rendered), doc.UserOwned)
	}
	if !opts.NoTidy {
		if err := TidyForClosure(staging); err != nil {
			return Result{}, fmt.Errorf("go mod tidy: %w", err)
		}
	}
	if !opts.NoSelfCheck {
		if err := SelfCheck(staging); err != nil {
			return Result{}, fmt.Errorf("self check: %w", err)
		}
	}
	doc.GeneratedFileSHA256, err = manifest.HashFiles(staging, doc.GeneratedFiles)
	if err != nil {
		return Result{}, err
	}
	if err := manifest.Write(filepath.Join(staging, manifestRel), doc); err != nil {
		return Result{}, err
	}
	if opts.Report {
		if err := WriteReport(staging, module, doc); err != nil {
			return Result{}, err
		}
	}
	if err := replaceDirectory(target, staging); err != nil {
		return Result{}, err
	}
	result.Files = append(slices.Clone(doc.GeneratedFiles), manifestRel)
	sort.Strings(result.Files)
	result.FileCount = len(result.Files)
	return result, nil
}

func Update(previous manifest.Document, next manifest.Document, opts UpdateOptions) (Result, error) {
	if err := manifest.Validate(previous); err != nil {
		return Result{}, fmt.Errorf("validate previous manifest: %w", err)
	}
	executionPlan, err := plan.Build(next)
	if err != nil {
		return Result{}, err
	}
	if opts.ProjectRoot == "" || opts.SourceRoot == "" {
		return Result{}, fmt.Errorf("project root and source root are required")
	}
	projectRoot, err := filepath.Abs(opts.ProjectRoot)
	if err != nil {
		return Result{}, fmt.Errorf("resolve project root: %w", err)
	}
	current, err := LoadProjectManifest(projectRoot)
	if err != nil {
		return Result{}, err
	}
	if !opts.Force && previous.Digest != "" && current.Digest != previous.Digest {
		return Result{}, fmt.Errorf("project manifest changed since it was loaded; pass --force to continue")
	}
	module := moduleFromDocument(next, opts.Module)
	if module == "" {
		return Result{}, fmt.Errorf("module is required")
	}
	staging, err := createStage(projectRoot)
	if err != nil {
		return Result{}, err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if _, err := render.Execute(render.Context{
		SourceRoot:  opts.SourceRoot,
		Destination: staging,
		Module:      module,
		Plan:        executionPlan,
	}); err != nil {
		return Result{}, err
	}
	if opts.Prune.Enabled {
		if err := TidyForClosure(staging); err != nil {
			return Result{}, fmt.Errorf("go mod tidy before closure: %w", err)
		}
		if err := pruneStage(staging, opts.Prune); err != nil {
			return Result{}, err
		}
	}
	rendered := listFiles(staging)
	next.GeneratedFiles = FilterUserOwned(slices.Clone(rendered), next.UserOwned)
	if err := MergeConfigs(projectRoot, staging, next.Merges); err != nil {
		return Result{}, err
	}
	next.GeneratedFileSHA256, err = manifest.HashFiles(staging, next.GeneratedFiles)
	if err != nil {
		return Result{}, err
	}
	if err := manifest.Write(filepath.Join(staging, manifestRel), next); err != nil {
		return Result{}, err
	}
	if opts.Report {
		if err := WriteReport(staging, module, next); err != nil {
			return Result{}, err
		}
	}
	userOwnedSeeds, err := missingUserOwnedFiles(projectRoot, rendered, next.UserOwned)
	if err != nil {
		return Result{}, err
	}
	managedFiles := append(slices.Clone(next.GeneratedFiles), userOwnedSeeds...)
	managedFiles = append(managedFiles, manifestRel)
	if opts.Report {
		managedFiles = append(managedFiles, report.ReportPath)
	}
	previousManaged := FilterUserOwned(slices.Clone(previous.GeneratedFiles), next.UserOwned)
	changed, removed, err := diffGenerated(projectRoot, staging, previousManaged, managedFiles)
	if err != nil {
		return Result{}, err
	}
	result := Result{
		Target:    projectRoot,
		Module:    module,
		Shape:     next.Selection.Shape,
		Changed:   changed,
		Removed:   removed,
		FileCount: len(changed),
	}
	result.Files = append(slices.Clone(next.GeneratedFiles), manifestRel)
	sort.Strings(result.Files)
	if opts.DryRun {
		return result, nil
	}
	install := make([]string, 0, len(changed))
	for _, rel := range changed {
		if rel == manifestRel {
			continue
		}
		install = append(install, rel)
	}
	if _, err := ApplyTransaction(TransactionOptions{
		ProjectRoot: projectRoot,
		StagingRoot: staging,
		Install:     install,
		Remove:      removed,
		Manifest:    &next,
	}); err != nil {
		return Result{}, err
	}
	return result, nil
}

func pruneStage(dir string, opts RuntimePrune) error {
	module := opts.Module
	if module == "" {
		return fmt.Errorf("runtime prune module is empty")
	}
	tests := opts.Tests
	if tests == "" {
		tests = "selected"
	}
	closure, err := ComputePackageClosure(context.Background(), dir, ClosureOptions{
		Roots: opts.Roots, Module: module, Platforms: opts.Platforms,
	})
	if err != nil {
		return fmt.Errorf("compute runtime closure: %w", err)
	}
	if _, err := PrunePackages(dir, PruneOptions{
		Module: module, Tests: tests, Runtime: closure.Runtime, TestDeps: closure.Tests,
	}); err != nil {
		return fmt.Errorf("prune runtime closure: %w", err)
	}
	return nil
}

// PruneRuntime applies the generation policy's runtime closure to a staged
// project. Callers own the surrounding tidy steps.
func PruneRuntime(dir string, opts RuntimePrune) error {
	return pruneStage(dir, opts)
}

// FilterUserOwned removes user-owned paths from the generated-file baseline so
// seeds such as internal/business/business.go are written but not managed.
func FilterUserOwned(files, prefixes []string) []string {
	if len(prefixes) == 0 {
		return files
	}
	out := make([]string, 0, len(files))
	for _, rel := range files {
		if !manifest.IsUserOwned(rel, prefixes) {
			out = append(out, rel)
		}
	}
	return out
}

// missingUserOwnedFiles reports rendered user-owned files that are absent from
// the project so callers can seed them once. Existing regular files are never
// overwritten; a non-regular path or blocked parent fails closed as a conflict.
func missingUserOwnedFiles(projectRoot string, rendered, prefixes []string) ([]string, error) {
	if len(prefixes) == 0 {
		return nil, nil
	}
	var missing []string
	for _, rel := range rendered {
		if !manifest.IsUserOwned(rel, prefixes) {
			continue
		}
		info, err := os.Lstat(filepath.Join(projectRoot, filepath.FromSlash(rel)))
		switch {
		case err == nil:
			if !info.Mode().IsRegular() {
				return nil, fmt.Errorf("conflict: user-owned path %s is not a regular file", rel)
			}
		case os.IsNotExist(err):
			missing = append(missing, rel)
		default:
			return nil, fmt.Errorf("conflict: user-owned path %s is blocked: %w", rel, err)
		}
	}
	sort.Strings(missing)
	return missing, nil
}

func listFiles(root string) []string {
	var files []string
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err == nil {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(files)
	return files
}

// Files returns the relative file list of a staged project.
func Files(root string) []string {
	return listFiles(root)
}

func moduleFromDocument(doc manifest.Document, override string) string {
	if override != "" {
		return override
	}
	for _, action := range doc.Rewrites {
		if action.Kind == "module" && action.To != "" {
			return action.To
		}
	}
	return ""
}

func validateCreateTarget(target string, force bool) error {
	info, err := os.Lstat(target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect target: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("target %s is not a directory", target)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return fmt.Errorf("read target: %w", err)
	}
	if len(entries) > 0 && !force {
		return fmt.Errorf("target directory %s is not empty; pass --force to replace it", target)
	}
	if len(entries) > 0 && force {
		if _, err := LoadProjectManifest(target); err != nil {
			return fmt.Errorf("target directory %s is not a generated project: --force requires %s: %w", target, manifestRel, err)
		}
	}
	return nil
}

func createStage(target string) (string, error) {
	stage, err := os.MkdirTemp(filepath.Dir(target), filepath.Base(target)+".tmp-")
	if err != nil {
		return "", fmt.Errorf("create staging directory: %w", err)
	}
	return stage, nil
}

// WriteReport measures the rendered tree and writes the optional project report.
// Callers stage the tree before committing, so a measurement failure never
// leaves a partial report in the project.
func WriteReport(root, module string, doc manifest.Document) error {
	spec := projectmetrics.ReportSpec{
		Name:         doc.Selection.Shape,
		Capabilities: doc.Report.Capabilities,
		Routes:       doc.Report.Routes,
		Migrations:   len(doc.Report.Migrations),
		Tables:       len(doc.Report.Tables),
	}
	metrics, err := report.Measure(root, module, spec, nil)
	if err != nil {
		return fmt.Errorf("measure generated report: %w", err)
	}
	metadata := report.Metadata{
		Module:        module,
		Shape:         doc.Selection.Shape,
		Capabilities:  slices.Clone(doc.Selection.Capabilities),
		MigrationOnly: capabilityNames(doc, true, false),
		DomainOnly:    capabilityNames(doc, false, true),
		Drivers:       report.FormatDrivers(doc.Selection.Drivers),
		Assets:        assetNames(doc),
	}
	_, err = report.Write(root, metrics, metadata, assetRoots(doc))
	return err
}

func capabilityNames(doc manifest.Document, migrationOnly, domainOnly bool) []string {
	values := make([]string, 0)
	for _, capability := range doc.Capabilities {
		if capability.MigrationOnly == migrationOnly && capability.DomainOnly == domainOnly {
			if migrationOnly || domainOnly {
				values = append(values, capability.Name)
			}
		}
	}
	sort.Strings(values)
	return values
}

func assetNames(doc manifest.Document) []string {
	names := make([]string, 0, len(doc.Assets))
	for _, asset := range doc.Assets {
		names = append(names, asset.Destination)
	}
	sort.Strings(names)
	return names
}

func assetRoots(doc manifest.Document) []string {
	seen := map[string]bool{}
	var roots []string
	for _, asset := range doc.Assets {
		root := strings.SplitN(asset.Destination, "/", 2)[0]
		if !seen[root] {
			seen[root] = true
			roots = append(roots, root)
		}
	}
	sort.Strings(roots)
	return roots
}
