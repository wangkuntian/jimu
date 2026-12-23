package profileoverlay

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FindRepoRoot 从 start（空 = 当前目录）向上寻找最近的非 tools 子模块 go.mod。
//
// 规则刻意不写死模块名：生成项目的模块名由 --module 决定，工具仍要能找到项目根。
// 仓库的 tools 目录是独立子模块（任意父模块 <module>/tools）：从 tools 内向上命中该子模块时
// 跳过，继续使用父模块根；生成项目只有一个模块，tools 下没有自己的 go.mod，因此仍命中项目
// 自己的根。
func FindRepoRoot(start string) (string, error) {
	if start == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		start = wd
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if mod, ok := readGoModulePath(filepath.Join(dir, "go.mod")); ok && !isNestedToolsModule(dir, mod) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("找不到模块根 go.mod（从 %s 向上）", start)
		}
		dir = parent
	}
}

func readGoModulePath(gomod string) (string, bool) {
	data, err := os.ReadFile(gomod)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if mod, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(mod), true
		}
	}
	return "", false
}

// isNestedToolsModule 识别仓库的 tools 独立子模块（父模块 <parent>/tools）：
// 它只是工具侧模块，不是用户/框架的构建根。
func isNestedToolsModule(dir, mod string) bool {
	if filepath.Base(dir) != "tools" {
		return false
	}
	parentMod, ok := readGoModulePath(filepath.Join(filepath.Dir(dir), "go.mod"))
	return ok && mod == parentMod+"/tools"
}
