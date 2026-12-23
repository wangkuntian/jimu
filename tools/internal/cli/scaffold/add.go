package scaffold

import (
	"fmt"
	"io"
	"strings"

	"jimu/tools/generator"
	"jimu/tools/internal/cli/actions"
	"jimu/tools/internal/cli/tui"
	"jimu/tools/internal/templatesource"

	"github.com/spf13/cobra"
)

func printAddPlan(w io.Writer, res *generator.Result, dryRun bool) {
	var b strings.Builder
	if len(res.Changed) == 0 {
		fmt.Fprintf(&b, "no changes: %s already matches the declared capability set\n", res.Dir)
		_, _ = io.WriteString(w, b.String())
		return
	}
	fmt.Fprintf(&b, "changed %d file(s) in %s\n  capabilities %s\n",
		len(res.Changed), res.Dir, strings.Join(res.Capabilities, ", "))
	if dryRun {
		for _, rel := range res.Changed {
			b.WriteString("  " + rel + "\n")
		}
	} else {
		// add 不跑 tidy/build（比 new 快），所以必须把「未验证」写出来，否则编译错误要到用户
		// 下次自己构建才暴露。
		b.WriteString("  unverified   no tidy/build was run; verify with `jimu check --deep` (or `go build ./...`)\n")
	}
	_, _ = io.WriteString(w, b.String())
}

func NewAddCommand(resolve templatesource.Resolver) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <name>[,<name>...]",
		Short: "Add one or more capabilities to an existing generated project",
		Long: `Add one or more capabilities to an existing generated project.

读取 <dir>/.jimu/manifest.json（模块路径、声明集、驱动集），按同一套渲染管线在暂存目录
重渲染后逐文件落盘：生成文件（DO NOT EDIT）被覆盖，configs/*.yaml 与 deploy/helm/values.yaml
以现有文件为底合并（保住手改的段值），用户自有文件原样保留。写前复用组合 resolver/preflight，
冲突、缺失依赖、端口、驱动、迁移/配置/中间件问题都在落盘前失败；落盘使用与 upgrade 相同的
manifest 事务，任一失败按原字节回滚，不留半成品。

可以用逗号一次加入多个能力，整个批次按同一份装配集校验一次：

  jimu capability add user,access,auth

硬依赖必须已在项目里或写在同一批次里 —— 缺依赖直接报错并提示需要补哪些，不会自动补全闭包。
既有驱动选择与 auto-added 语义会保留，支持级别保持 experimental。
能力已在 catalog entries 里时用 --force 才允许重建。预设（minimal/auth/full）是裁剪起点，
可以继续追加能力；带驱动的能力用 --driver 或 <name>:<driver> 指定实现（仅单能力可用）。`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && tuiAvailable(cmd) {
				return nil
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return runTUI(cmd, tui.ScreenAdd)
			}
			source, cleanup, err := resolveSource(cmd, resolve)
			if err != nil {
				return err
			}
			defer func() { _ = cleanup() }()
			nameArg, driver, err := parseCapabilityArg(args[0], flagString(cmd, "driver"))
			if err != nil {
				return err
			}
			input := actions.AddInput{
				Name: nameArg, Driver: driver, Dir: flagString(cmd, "dir"),
				Module: flagString(cmd, "module"), SourceRoot: source.Root, Framework: source.Framework,
				Force: flagBool(cmd, "force"), DryRun: flagBool(cmd, "dry-run"),
			}
			res, err := actions.RunAddCapability(cmd.Context(), input)
			if err != nil {
				return err
			}
			printAddPlan(cmd.OutOrStdout(), res, input.DryRun)
			return nil
		},
	}
	cmd.Flags().String("dir", ".", "generated project root (must contain .jimu/manifest.json)")
	cmd.Flags().String("driver", "", "driver for the added capability (default: the first declared driver)")
	cmd.Flags().String("module", "", "override the module path recorded in .jimu/manifest.json")
	cmd.Flags().Bool("force", false, "rebuild the capability even if it is already present")
	cmd.Flags().Bool("dry-run", false, "print the files that would change without writing anything")
	addSourceFlag(cmd)
	return cmd
}

func parseCapabilityArg(raw, driver string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("capability name must not be empty")
	}
	if !strings.Contains(raw, ":") {
		return raw, driver, nil
	}
	if strings.Contains(raw, ",") {
		return "", "", fmt.Errorf("driver syntax supports one capability; use <name>[,<name>...] with --driver")
	}
	name, parsedDriver, ok := strings.Cut(raw, ":")
	name = strings.TrimSpace(name)
	parsedDriver = strings.TrimSpace(parsedDriver)
	if !ok || name == "" || parsedDriver == "" {
		return "", "", fmt.Errorf("invalid capability:%q; expected <name>:<driver>", raw)
	}
	if driver != "" && driver != parsedDriver {
		return "", "", fmt.Errorf("--driver %q conflicts with %q", driver, raw)
	}
	return name, parsedDriver, nil
}

func NewCapabilityCommand(resolve templatesource.Resolver) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "capability",
		Short: "Manage generated project capabilities",
	}
	cmd.AddCommand(NewAddCommand(resolve))
	return cmd
}
