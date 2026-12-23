package user

import (
	"fmt"

	"jimu/internal/assembly"
	"jimu/internal/capabilities/user/application"
	"jimu/internal/capabilities/user/infrastructure"
	"jimu/internal/contract"

	"gorm.io/gorm"
)

// Wire 装配用户能力：以软依赖端口（access 的角色读写、tenant 的配额/租户概要、outbox 的事件
// 落库）构造用户模块，并把 contract.UserinfoSource 暴露为端口供 mfa/passkey/grpc 消费。
//
// access/tenant 端口名用字面量：tenant 能力 import 本包（迁移依赖），反向 import 会成环。
func Wire(ctx *assembly.Context) (contract.Module, error) {
	db, _ := ctx.DB().(*gorm.DB)
	roles, _ := ctx.Port("access").(contract.UserRoleAssigner)
	tenants, _ := ctx.Port(contract.TenantInfoPortName).(contract.TenantInfoSource)
	tenantStates, _ := ctx.Port(contract.TenantInfoPortName).(contract.TenantStateSource)
	quota, _ := ctx.Port("tenant").(application.TenantQuota)
	ob, _ := ctx.Port("outbox").(contract.EventWriter)
	mod := New(db, ctx.Redis(), ob, roles, tenants, quota).WithTenantState(tenantStates)
	repo := infrastructure.NewMysqlRepository(db)
	if err := ctx.Provide(UserinfoPortName, NewUserinfoSource(repo)); err != nil {
		return nil, fmt.Errorf("provide user info port: %w", err)
	}
	if err := ctx.Provide(AccountPortName, NewAccountRepository(repo)); err != nil {
		return nil, fmt.Errorf("provide account port: %w", err)
	}
	return mod, nil
}
