package authz

import (
	"os"
	"path/filepath"

	"github.com/casbin/casbin/v3"
	"gorm.io/gorm"

	"jimu/internal/platform/authz/enforcer"
)

func NewEnforcer(db *gorm.DB) (*casbin.Enforcer, error) {
	return enforcer.NewEnforcer(db)
}

func NewPathEnforcer() (*casbin.Enforcer, error) {
	for _, path := range []string{
		filepath.Join("conf", "rbac_model.conf"),
		filepath.Join("..", "..", "..", "conf", "rbac_model.conf"),
		filepath.Join("..", "..", "..", "..", "conf", "rbac_model.conf"),
	} {
		if _, err := os.Stat(path); err == nil {
			return casbin.NewEnforcer(path)
		}
	}
	return casbin.NewEnforcer(filepath.Join("conf", "rbac_model.conf"))
}
