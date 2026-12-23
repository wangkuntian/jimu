// Package projectmetrics 是「编译面度量」的共享原语（P2.7 从 tools/composereport 抽出）：
// 报告工具（tools/composereport）与生成器（`jimu new --report`）共用一份口径，避免两处漂移
// （先例：tools/internal/heavydeps、tools/internal/profileassets）。
//
// 全部指标不连库、不连 Redis、不启动监听：路由数在裸 *gin.Engine 上注册后统计。
package projectmetrics

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	contract "jimu/internal/contract/metadata"
	"jimu/tools/internal/heavydeps"

	"golang.org/x/tools/go/packages"
)

// Metrics 是一个装配（本仓的形态、或生成项目唯一形态）的编译面实测值。
//
// Profile/BinaryBytes 只有本仓的多形态报告填（生成项目只有一个形态、也不构建二进制），
// 生成项目的报告不呈现这两项。
type Metrics struct {
	Profile      string
	BinaryBytes  int64
	Routes       int
	Migrations   int
	Tables       int
	Files        int
	Lines        int
	HeavyDeps    []string
	Capabilities []string
}

// TableCount 表数＝各 Descriptor.Owns 的并集大小（同一张表重复声明只算一次）。
func TableCount(descs []contract.Descriptor) int {
	seen := map[string]bool{}
	for _, d := range descs {
		for _, t := range d.Owns {
			seen[t] = true
		}
	}
	return len(seen)
}

// MigrationCount 迁移数＝各 Descriptor.Migrations 里 migrations/mysql 下的 .sql 文件数。
// postgres 与 mysql 迁移同名同数（`check-capabilities` 同一口径），数一遍不重复计数。
func MigrationCount(descs []contract.Descriptor) (int, error) {
	n := 0
	for _, d := range descs {
		if d.Migrations == nil {
			continue
		}
		err := fs.WalkDir(d.Migrations, "migrations/mysql", func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !e.IsDir() && strings.HasSuffix(path, ".sql") {
				n++
			}
			return nil
		})
		if err != nil {
			return 0, fmt.Errorf("capability %q: %w", d.Name, err)
		}
	}
	return n, nil
}

// ClosureSize 统计 modulePath 前缀的非 _test.go 的 .go 文件数与行数，并收集闭包（含第三方包）
// 命中的重型依赖展示名（去重升序）。overlay 为 nil 时按提交态度量；非 nil 时按该 overlay 度量
// （本仓多形态的构建期叠加）。root 是 packages.Load 的工作目录、modulePath 是统计前缀。
// go/packages 在只请求名称/文件/import 图时等价于 go list -deps，不做类型检查。
func ClosureSize(root, modulePath string, overlay map[string][]byte, buildTags ...string) (files, lines int, heavy []string, err error) {
	return ClosureSizeForPackage(root, modulePath, "./cmd/server", overlay, buildTags...)
}

// ClosureSizeForPackage measures a named main package (for server/CLI budgets).
func ClosureSizeForPackage(root, modulePath, packagePath string, overlay map[string][]byte, buildTags ...string) (files, lines int, heavy []string, err error) {
	cfg := &packages.Config{
		Mode:    packages.NeedName | packages.NeedFiles | packages.NeedImports | packages.NeedDeps,
		Dir:     root,
		Overlay: overlay,
	}
	if tags := strings.Join(buildTags, ","); tags != "" {
		cfg.BuildFlags = append(cfg.BuildFlags, "-tags", tags)
	}
	pkgs, err := packages.Load(cfg, packagePath)
	if err != nil {
		return 0, 0, nil, err
	}
	if len(pkgs) == 0 {
		return 0, 0, nil, fmt.Errorf("no packages matched %s under %s", packagePath, root)
	}

	var loadErrs []string
	seenFile := map[string]bool{}
	heavySet := map[string]bool{}
	packages.Visit(pkgs, func(p *packages.Package) bool {
		for _, e := range p.Errors {
			loadErrs = append(loadErrs, e.Error())
		}
		if dep := heavydeps.Of(p.PkgPath); dep != "" {
			heavySet[dep] = true
		}
		if !strings.HasPrefix(p.PkgPath, modulePath+"/") {
			return true
		}
		for _, f := range p.GoFiles {
			if strings.HasSuffix(f, "_test.go") || seenFile[f] {
				continue
			}
			seenFile[f] = true
			n, err := CountLines(f)
			if err != nil {
				loadErrs = append(loadErrs, err.Error())
				continue
			}
			files++
			lines += n
		}
		return true
	}, nil)
	if len(loadErrs) > 0 {
		return 0, 0, nil, fmt.Errorf("load package graph: %s", strings.Join(loadErrs, "; "))
	}
	return files, lines, slices.Sorted(maps.Keys(heavySet)), nil
}

// CountLines 计文件行数：换行符个数，末行无换行时补 1。
func CountLines(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	if len(b) == 0 {
		return 0, nil
	}
	n := bytes.Count(b, []byte("\n"))
	if b[len(b)-1] != '\n' {
		n++
	}
	return n, nil
}

// DirectDeps 返回 go.mod 的直接依赖数（`go list -m` 输出里排除主模块自身）。
func DirectDeps(root, modulePath string) (int, error) {
	cmd := exec.CommandContext(context.Background(), "go", "list", "-m", "-f", "{{if not .Indirect}}{{.Path}}{{end}}", "all")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return 0, fmt.Errorf("go list -m all: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && line != modulePath {
			n++
		}
	}
	return n, nil
}
