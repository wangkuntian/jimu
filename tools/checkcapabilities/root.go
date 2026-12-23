package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// findRepoRoot 从 start（空 = 当前目录）向上寻找最近的非 tools 子模块 go.mod。
//
// 不写死模块名：生成项目会复制本工具，模块名由 --module 决定。tools 目录若是独立子模块
// （<parent>/tools）则跳过它，回到父模块根；生成项目的 tools 目录没有自己的 go.mod，
// 因此命中项目自己的根。
func findRepoRoot(start string) (string, error) {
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

func isNestedToolsModule(dir, mod string) bool {
	if filepath.Base(dir) != "tools" {
		return false
	}
	parentMod, ok := readGoModulePath(filepath.Join(filepath.Dir(dir), "go.mod"))
	return ok && mod == parentMod+"/tools"
}
