package console

import (
	"jimu/internal/assembly"
	"jimu/internal/contract"
	"jimu/internal/platform/http/middleware"
	redistore "jimu/internal/platform/redisclient"

	"gorm.io/gorm"
)

// Wire 装配管理控制台能力：提供平台级视图与 /api/v1/admin/* 准入中间件，
// JWT 由 auth 段的签发参数构造（auth 未启用时取零值，控制台仅暴露平台视图）。
func Wire(ctx *assembly.Context) (contract.Module, error) {
	cfg := ctx.Config()
	rdb, _ := ctx.Redis().(redistore.Client)
	db, _ := ctx.DB().(*gorm.DB)
	wsPort, _ := ctx.Port("ws").(contract.AdminWebSocket)
	return New(cfg.Version, cfg.Environment, rdb, db,
		ctx.EventBus(), middleware.IPAllowlist(cfg.Security.AdminIPAllowlist), wsPort), nil
}
