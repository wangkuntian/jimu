package generator

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"jimu/internal/capability"
	"jimu/tools/generator/frameworkmanifest"
	"jimu/tools/generator/manifest"
	"jimu/tools/generator/plan"
	"jimu/tools/generator/preflight"
	"jimu/tools/generator/workspace"
)

// NewOptions 是 `jimu new` 的全部输入。
type NewOptions struct {
	Dir        string
	Template   string
	Preset     string
	Profile    string
	With       string
	Services   string
	Shape      string
	Module     string
	DB         string
	DBDriver   string
	Tests      string
	Tools      string
	Deploy     string
	CLIUI      string
	Runtime    string
	NoTidy     bool
	DryRun     bool
	Force      bool
	Report     bool
	SourceRoot string
	Framework  *manifest.Framework
	Generation *manifest.Generation

	// NoSelfCheck 只供本仓构建类测试使用；CLI 始终执行自检。
	NoSelfCheck bool
}

// Result 是一次生成或增量更新的摘要。
type Result struct {
	Dir          string
	Module       string
	Template     string
	Support      string
	Shape        string
	Validity     string
	Requested    []string
	Resolved     []string
	AutoAdded    []string
	Services     []string
	BaseServices []string
	DBDialect    string
	Migrations   []string
	Capabilities []string
	CopySet      []string
	Drivers      []string
	Assets       []string
	Files        []string
	FileCount    int
	Lines        int
	Changed      []string
}

// NewProject 是根包 facade；框架事实、动作计划和文件事务分别由职责子包拥有。
func NewProject(opts NewOptions) (*Result, error) {
	root, err := resolveSourceRoot(opts.SourceRoot)
	if err != nil {
		return nil, err
	}
	module, err := resolveModule(opts.Dir, opts.Module)
	if err != nil {
		return nil, err
	}
	if err := validateModule(module); err != nil {
		return nil, err
	}
	doc, resolution, err := frameworkmanifest.ExportDetailed(frameworkmanifest.Request{
		Root: root, Template: opts.Template, Preset: opts.Preset, Profile: opts.Profile, With: opts.With,
		Services: opts.Services, Shape: opts.Shape, Module: module,
		DB:         opts.DB,
		DBDriver:   opts.DBDriver,
		Tests:      opts.Tests,
		Tools:      opts.Tools,
		Deploy:     opts.Deploy,
		CLIUI:      opts.CLIUI,
		Runtime:    opts.Runtime,
		Framework:  opts.Framework,
		Generation: opts.Generation,
	})
	if err != nil {
		return nil, err
	}
	if err := manifest.Validate(doc); err != nil {
		return nil, err
	}
	if err := preflight.ValidateWithOverlay(doc, frameworkmanifest.CompositionDescriptors()); err != nil {
		return nil, fmt.Errorf("preflight: %w", err)
	}
	if _, err := plan.Build(doc); err != nil {
		return nil, &capability.Error{Diagnostics: []capability.Diagnostic{{
			Phase:   capability.PhasePlan,
			Code:    capability.CodeInvalidPlan,
			Path:    "plan",
			Message: err.Error(),
			Fix:     "fix the manifest actions or regenerate the project",
		}}}
	}
	created, err := workspace.Create(doc, workspace.CreateOptions{
		Target: opts.Dir, SourceRoot: root, Module: module, Force: opts.Force,
		NoTidy: opts.NoTidy, DryRun: opts.DryRun, Report: opts.Report, NoSelfCheck: opts.NoSelfCheck,
		Prune: workspace.RuntimePrune{
			Enabled:   doc.Generation != nil && doc.Generation.RuntimeClosure,
			Module:    module,
			Roots:     runtimeRoots(module, doc.Generation),
			Platforms: defaultClosurePlatforms,
			Tests:     generationTests(doc),
		},
	})
	if err != nil {
		return nil, err
	}
	return &Result{
		Dir: created.Target, Module: created.Module, Template: doc.Selection.Template,
		Support: doc.Composition.Support, Shape: doc.Selection.Shape,
		Validity:     resolution.Validity,
		Requested:    slices.Clone(resolution.Requested),
		Resolved:     slices.Clone(resolution.Resolved),
		AutoAdded:    slices.Clone(resolution.AutoAdded),
		Services:     slices.Clone(resolution.Services),
		BaseServices: slices.Clone(resolution.BaseServices),
		DBDialect:    resolution.DBDialect,
		Migrations:   slices.Clone(resolution.Migrations),
		Capabilities: slices.Clone(doc.Selection.Capabilities),
		CopySet:      manifestCapabilityNames(doc), Drivers: flattenDrivers(doc.Selection.Drivers),
		Assets: manifestAssetNames(doc), Files: slices.Clone(created.Files), FileCount: created.FileCount,
	}, nil
}

var defaultClosurePlatforms = []workspace.Platform{
	{GOOS: "linux", GOARCH: "amd64"},
	{GOOS: "linux", GOARCH: "arm64"},
	{GOOS: "darwin", GOARCH: "arm64"},
}

func runtimeRoots(module string, generation *manifest.Generation) []string {
	roots := []string{module + "/cmd/server", module + "/cmd/cli"}
	if generation == nil {
		return roots
	}
	tools := slices.Clone(generation.ToolsResolved)
	if slices.Contains(tools, "checkcapabilities") {
		for _, support := range []string{"heavydeps", "profileassets"} {
			if !slices.Contains(tools, support) {
				tools = append(tools, support)
			}
		}
	}
	for _, tool := range tools {
		switch tool {
		case "profileassets":
			roots = append(roots, module+"/tools/internal/profileassets")
		case "heavydeps":
			roots = append(roots, module+"/tools/internal/heavydeps")
		case "checkcapabilities":
			roots = append(roots, module+"/tools/checkcapabilities")
		case "logcheck":
			roots = append(roots, module+"/tools/logcheck")
		}
	}
	return roots
}

func generationTests(doc manifest.Document) string {
	if doc.Generation != nil {
		return doc.Generation.Tests
	}
	return "selected"
}

func manifestCapabilityNames(doc manifest.Document) []string {
	values := make([]string, 0, len(doc.Capabilities))
	for _, capability := range doc.Capabilities {
		values = append(values, capability.Name)
	}
	slices.Sort(values)
	return slices.Compact(values)
}

func manifestAssetNames(doc manifest.Document) []string {
	values := make([]string, 0, len(doc.Assets))
	for _, asset := range doc.Assets {
		values = append(values, asset.Destination)
	}
	slices.Sort(values)
	return slices.Compact(values)
}

func resolveModule(dir, module string) (string, error) {
	if module != "" {
		return module, nil
	}
	base := filepath.Base(absPath(dir))
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "", fmt.Errorf("cannot derive module path from %q; pass --module", dir)
	}
	return base, nil
}

func validateModule(module string) error {
	if module == "" {
		return fmt.Errorf("--module 不得为空")
	}
	if strings.Contains(module, "jimu/") || strings.HasSuffix(module, "/jimu") {
		return fmt.Errorf("invalid --module %q: 不得包含 jimu module path", module)
	}
	return nil
}

func swapIntoPlace(target, staging string) error {
	old := ""
	if _, err := os.Lstat(target); err == nil {
		suffix, err := randomSuffix()
		if err != nil {
			return err
		}
		old = target + ".old-" + suffix
		if err := os.Rename(target, old); err != nil {
			return fmt.Errorf("move existing target aside: %w", err)
		}
		defer func() { _ = os.RemoveAll(old) }()
	}
	if err := os.Rename(staging, target); err != nil {
		if old != "" {
			if restoreErr := os.Rename(old, target); restoreErr != nil {
				return fmt.Errorf("install new product: %w (also failed to restore previous target: %v)", err, restoreErr)
			}
		}
		return fmt.Errorf("install new product: %w", err)
	}
	return nil
}

func copyOneFile(root, dst, rel string) error {
	src := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("kernel file %s: %w", rel, err)
	}
	if info.IsDir() {
		return fmt.Errorf("kernel file %s is a directory", rel)
	}
	content, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read kernel file %s: %w", rel, err)
	}
	target := filepath.Join(dst, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("create directory for %s: %w", rel, err)
	}
	return os.WriteFile(target, content, info.Mode().Perm())
}

func flattenDrivers(drivers map[string][]string) []string {
	var out []string
	for name, list := range drivers {
		for _, driver := range list {
			out = append(out, name+":"+driver)
		}
	}
	sort.Strings(out)
	return out
}

func randomSuffix() (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano()), nil
	}
	return hex.EncodeToString(buf[:]), nil
}

func absPath(value string) string {
	abs, err := filepath.Abs(value)
	if err != nil {
		return value
	}
	return abs
}

func filepathSlash(value string) string { return filepath.ToSlash(value) }
