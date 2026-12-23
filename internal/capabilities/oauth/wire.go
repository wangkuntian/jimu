package oauth

import (
	"fmt"

	"jimu/internal/assembly"
	"jimu/internal/contract"
	redistore "jimu/internal/platform/redisclient"

	"gorm.io/gorm"
)

// Wire 装配第三方登录能力：解码 oauth 段、以 auth 段的签发参数构造模块，
// 外部调用复用统一出站 HTTP client。
func Wire(ctx *assembly.Context) (contract.Module, error) {
	cfg := assembly.MustSection[*Config](ctx, ConfigKey)
	if cfg == nil {
		cfg = &Config{}
	}
	users, ok := ctx.Port("user.account").(contract.AccountRepository)
	if !ok {
		return nil, fmt.Errorf("oauth requires user.account port")
	}
	tenants, _ := ctx.Port(contract.TenantInfoPortName).(contract.TenantStateSource)
	db, _ := ctx.DB().(*gorm.DB)
	rdb, _ := ctx.Redis().(redistore.Client)
	return New(db, rdb, *cfg, ctx.AuthConfig(), ctx.HTTPClient(), users, tenants), nil
}
