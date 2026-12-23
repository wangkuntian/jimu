package product

import (
	"jimu/internal/assembly"
	"jimu/internal/contract"

	"gorm.io/gorm"
)

// Wire 使用装配上下文中的数据库构造本能力。
func Wire(ctx *assembly.Context) (contract.Module, error) {
	db, _ := ctx.DB().(*gorm.DB)
	return New(db), nil
}
