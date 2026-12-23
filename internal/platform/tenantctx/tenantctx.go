// Package tenantctx holds tenant context helpers that do not depend on Gin.
package tenantctx

import (
	"context"
	"regexp"
	"strings"

	"jimu/internal/platform/http/ctxkeys"
	"jimu/internal/platform/tenantid"
)

// DefaultTenantID 默认租户 ID，与迁移 005_add_tenants.sql 写入的初始租户一致。
const DefaultTenantID = tenantid.DefaultTenantID

var tenantCodePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// NormalizeCode 归一化租户编码：转小写。
func NormalizeCode(code string) string { return strings.ToLower(code) }

// ValidCode 校验租户编码格式：1-64 位字母、数字、短横线、下划线。
func ValidCode(code string) bool {
	return len(code) <= 64 && tenantCodePattern.MatchString(code)
}

type platformScopeKey struct{}

// WithTenant 将租户 ID 注入 context。
func WithTenant(ctx context.Context, tenantID uint64) context.Context {
	return context.WithValue(ctx, ctxkeys.TenantID{}, tenantID)
}

// FromContext 从 context 提取租户 ID；不存在时返回 0。
func FromContext(ctx context.Context) uint64 {
	if v, ok := ctx.Value(ctxkeys.TenantID{}).(uint64); ok {
		return v
	}
	return 0
}

// WithPlatformScope 标记调用者具备跨租户的平台管理范围。
func WithPlatformScope(ctx context.Context) context.Context {
	return context.WithValue(ctx, platformScopeKey{}, true)
}

// IsPlatformScope 返回调用者是否具备平台管理范围。
func IsPlatformScope(ctx context.Context) bool {
	platform, _ := ctx.Value(platformScopeKey{}).(bool)
	return platform
}

// Visible 判断资源归属租户对上下文租户是否可见。
func Visible(resourceTenant, ctxTenant uint64) bool {
	return ctxTenant == 0 || resourceTenant == 0 || resourceTenant == ctxTenant
}
