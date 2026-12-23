// Command profileoverlay 为指定形态生成 overlay 配置：把
// internal/profiles/active/assembly.go 在**本次构建**中替换为「只选该形态」的版本，
// 不改动工作区里的任何文件。
//
//	go -C tools run ./profileoverlay <profile>      # 写 .overlay/<profile>/{active.go,overlay.json}，打印 JSON 路径
//	go -C tools run ./profileoverlay -list          # 打印全部形态名（每行一个）
//	go -C tools run ./profileoverlay -tags <profile> # 打印该形态构建所需 build tags（逗号分隔）
//
// 用法示例（先赋值再构建）：形态名非法时本工具非零退出，但**命令替换的失败不会改变外层命令
// 的退出码** —— 直接写进 `-overlay=$(...)` 只会留下空值，go build 把空 overlay 当作「无
// overlay」而静默按提交态（full）构建。赋值语句的退出码就是命令替换的退出码，`&&` 因而能截断：
//
//	overlay=$(go -C tools run ./profileoverlay minimal) && go build -overlay="$overlay" -o bin/server ./cmd/server
//	tags=$(go -C tools run ./profileoverlay -tags minimal) && go build -tags="$tags" -overlay="$overlay" -o bin/server ./cmd/server
//
// 替换内容模板与产物路径统一由共享包 tools/internal/profileoverlay 提供（门禁与报告同一份）。
package main

import (
	"fmt"
	"os"
	"strings"

	profilemeta "jimu/internal/profiles/meta"
	"jimu/tools/internal/profileoverlay"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-list" {
		fmt.Println(strings.Join(profilemeta.Names(), "\n"))
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "-tags" {
		tags, err := profileoverlay.BuildTags(os.Args[2])
		if err != nil {
			fail(err)
		}
		fmt.Println(strings.Join(tags, ","))
		return
	}
	if len(os.Args) != 2 {
		fail(fmt.Errorf("用法：profileoverlay <profile> | -list | -tags <profile>"))
	}
	root, err := profileoverlay.FindRepoRoot("")
	if err != nil {
		fail(err)
	}
	jsonPath, err := write(root, os.Args[1])
	if err != nil {
		fail(err)
	}
	fmt.Println(jsonPath)
}

func fail(err error) { fmt.Fprintln(os.Stderr, "❌ profileoverlay:", err); os.Exit(1) }

// write 生成该形态的 overlay 产物并返回 overlay JSON 的绝对路径。模板与路径口径都来自
// 共享包 tools/internal/profileoverlay，本命令不再持有副本（漂移会让消费者断言失败）。
func write(root, profile string) (string, error) {
	return profileoverlay.WriteFiles(root, profile)
}
