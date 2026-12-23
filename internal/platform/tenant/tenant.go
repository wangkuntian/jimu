// Package tenant 提供租户上下文的注入与提取（含 Gin 中间件）。
package tenant

import (
	"context"

	"jimu/internal/platform/tenantctx"
	"jimu/internal/platform/tenantid"

	"github.com/gin-gonic/gin"
)

const DefaultTenantID = tenantid.DefaultTenantID

func NormalizeCode(code string) string { return tenantctx.NormalizeCode(code) }

func ValidCode(code string) bool { return tenantctx.ValidCode(code) }

func WithTenant(ctx context.Context, tenantID uint64) context.Context {
	return tenantctx.WithTenant(ctx, tenantID)
}

func FromContext(ctx context.Context) uint64 { return tenantctx.FromContext(ctx) }

func WithPlatformScope(ctx context.Context) context.Context {
	return tenantctx.WithPlatformScope(ctx)
}

func IsPlatformScope(ctx context.Context) bool { return tenantctx.IsPlatformScope(ctx) }

func Visible(resourceTenant, ctxTenant uint64) bool {
	return tenantctx.Visible(resourceTenant, ctxTenant)
}

// Middleware 将 gin context 中的 tenant_id 写入 request context。
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if platform, ok := c.Get("platform_scope"); ok {
			if enabled, _ := platform.(bool); enabled {
				ctx = WithPlatformScope(ctx)
			}
		}
		if v, ok := c.Get("tenant_id"); ok {
			if id, ok := v.(uint64); ok && id != 0 {
				ctx = WithTenant(ctx, id)
			}
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
