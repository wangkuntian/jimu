// Command checkcapabilities 校验能力声明、驱动与形态闭包、资产归属、
// Descriptor/Wire 入口，以及能力树内的跨能力 import。
// 其余门禁（internal 越界、platform→capabilities 反向依赖）留待后续。
package main

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"jimu/internal/capabilities/catalog"
	"jimu/internal/contract"
	"jimu/internal/profiles/registry"
)

// createTableRe 提取 CREATE TABLE 的目标表名；容忍任意空白、可选 TEMPORARY 与
// IF NOT EXISTS，并对表名做大小写归一（to lower）后再比较。
var createTableRe = regexp.MustCompile(`(?i)CREATE\s+(?:TEMPORARY\s+)?TABLE(?:\s+IF\s+NOT\s+EXISTS)?\s+[` + "`" + `"]?([a-z0-9_]+)`)

// checkOwnership 比较「声明拥有的表」与「迁移实际建的表」，返回首个违规说明。
// 遍历顺序按能力名排序，保证同一份清单每次报出的违规确定。
func checkOwnership(declared, created map[string][]string) error {
	owners := map[string]string{} // 表 -> 能力
	for _, capName := range slices.Sorted(maps.Keys(declared)) {
		for _, t := range declared[capName] {
			if prev, dup := owners[t]; dup {
				return fmt.Errorf("table %q owned by both %q and %q", t, prev, capName)
			}
			owners[t] = capName
		}
	}
	for _, capName := range slices.Sorted(maps.Keys(created)) {
		for _, t := range created[capName] {
			owner, ok := owners[t]
			if !ok {
				return fmt.Errorf("table %q created by %q but not declared in its Owns", t, capName)
			}
			if owner != capName {
				return fmt.Errorf("table %q created by %q but owned by %q", t, capName, owner)
			}
		}
	}
	for _, t := range slices.Sorted(maps.Keys(owners)) {
		if !slices.Contains(created[owners[t]], t) {
			return fmt.Errorf("capability %q declares Owns %q but its migrations do not create it", owners[t], t)
		}
	}
	return nil
}

func main() {
	if err := checkCompositionContract(registry.All()); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	declared := map[string][]string{}
	created := map[string][]string{}
	for _, d := range catalog.All() {
		if len(d.Owns) > 0 {
			declared[d.Name] = d.Owns
		}
		tables, err := createdTables(d)
		if err != nil {
			fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
			os.Exit(1)
		}
		if len(tables) > 0 {
			created[d.Name] = tables
		}
	}
	if err := checkOwnership(declared, created); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	root, err := findRepoRoot("")
	if err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	if err := checkDrivers(root, registry.All()); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	if err := checkAssets(root); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	seen := map[string]bool{}
	var names []string
	for _, profile := range registry.All() {
		for _, capability := range profile.Capabilities {
			name := capability.Descriptor.Name
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	if err := checkCapabilityStructure(root, names); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	if err := checkMountNone(root, names); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	if err := checkCapabilityImports(root); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	if err := checkGeneratorBoundary(root); err != nil {
		fmt.Fprintln(os.Stderr, "❌ check-capabilities:", err)
		os.Exit(1)
	}
	fmt.Println("✅ check-capabilities: 能力自描述与迁移归属一致")
	fmt.Println("✅ check-capabilities: 组合契约声明自洽（conflicts/provides/consumes/driver specs）")
	fmt.Println("✅ check-capabilities: 驱动可用集/选中集/import 闭包一致")
	fmt.Println("✅ check-capabilities: 形态生产代码只 import 已声明的驱动")
	fmt.Println("✅ check-capabilities: 唯一入口与选点包只 import 一个形态")
	fmt.Println("✅ check-capabilities: MountNone 声明不实现 RegisterHTTP")
	fmt.Println("✅ check-capabilities: 资产归属唯一且无未声明资产")
	fmt.Println("✅ check-capabilities: 能力树仅 catalog 允许跨能力 import")
	fmt.Println("✅ check-capabilities: 生成器核心仅经 frameworkmanifest 读取框架内部包")
}

// createdTables 从能力嵌入的迁移里提取 CREATE TABLE 的表名（去重排序）。
// 生成项目只携带所选方言目录，因此遍历 migrations 下的全部方言；mysql 与 postgres
// 迁移集保持同名表，重复表名在这里去重。
func createdTables(d contract.Descriptor) ([]string, error) {
	if d.Migrations == nil {
		return nil, nil
	}
	set := map[string]bool{}
	err := fs.WalkDir(d.Migrations, "migrations", func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(path, ".sql") {
			return err
		}
		b, err := fs.ReadFile(d.Migrations, path)
		if err != nil {
			return err
		}
		for _, m := range createTableRe.FindAllStringSubmatch(string(b), -1) {
			set[strings.ToLower(m[1])] = true
		}
		return nil
	})
	out := slices.Sorted(maps.Keys(set))
	return out, err
}
