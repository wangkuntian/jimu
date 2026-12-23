package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type legacyConfigKey struct {
	Path        string
	Replacement string
}

// legacyConfigKeys 是 v4 及更早生成项目曾写到 configs/*.yaml 的废弃连接键。
// 旧键只在 check/upgrade 中诊断，绝不自动改写用户配置。
var legacyConfigKeys = []legacyConfigKey{
	{Path: "queue.kafka.brokers", Replacement: "kafka.brokers"},
	{Path: "queue.rabbitmq.url", Replacement: "rabbitmq.url"},
	{Path: "storage.endpoint", Replacement: "s3.endpoint"},
	{Path: "storage.region", Replacement: "s3.region"},
	{Path: "storage.bucket", Replacement: "s3.bucket"},
	{Path: "storage.access_key", Replacement: "s3.access_key"},
	{Path: "storage.secret_key", Replacement: "s3.secret_key"},
	{Path: "storage.path_style", Replacement: "s3.path_style"},
}

// legacyConfigDiagnostics 扫描生成项目的配置文件，报告仍在使用旧连接键的 warning。
func legacyConfigDiagnostics(root string) []CheckDiagnostic {
	files := append(configFiles(), "deploy/helm/values.yaml")
	var out []CheckDiagnostic
	for _, rel := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		paths := yamlKeyPaths(content)
		for _, key := range legacyConfigKeys {
			if !paths[key.Path] {
				continue
			}
			out = append(out, CheckDiagnostic{
				Severity: CheckSeverityWarning,
				Code:     "legacy_config_key",
				Path:     rel,
				Message: fmt.Sprintf("deprecated legacy config key %q; use top-level %q instead",
					key.Path, key.Replacement),
				Fix: fmt.Sprintf("move the value to %q and remove %q (jimu does not rewrite user configuration)",
					key.Replacement, key.Path),
			})
		}
	}
	return out
}

// yamlKeyPaths 提取块状 YAML 中每个映射键的完整点路径。只用于诊断旧键，
// 不解析标量值、注释和列表项。
func yamlKeyPaths(content []byte) map[string]bool {
	type frame struct {
		indent int
		key    string
	}
	paths := map[string]bool{}
	var stack []frame
	for _, raw := range strings.Split(string(content), "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" {
			continue
		}
		body := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(body, "-") {
			// Sequence entry: `- key: value` is still a mapping key at the
			// column where `key` begins.
			rest := strings.TrimLeft(strings.TrimPrefix(body, "-"), " \t")
			if rest == "" || !strings.Contains(rest, ":") {
				continue
			}
			body = rest
		}
		indent := len(line) - len(body)
		key, _, ok := strings.Cut(body, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, frame{indent: indent, key: key})
		parts := make([]string, len(stack))
		for i, entry := range stack {
			parts[i] = entry.key
		}
		paths[strings.Join(parts, ".")] = true
	}
	return paths
}
