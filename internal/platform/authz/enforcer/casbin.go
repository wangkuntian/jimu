// Package enforcer creates the Casbin enforcer without importing HTTP/Gin
// runtime packages, so seeding CLI binaries stay lightweight.
package enforcer

import (
	"github.com/casbin/casbin/v3"
	gormadapter "github.com/casbin/gorm-adapter/v3"
	"gorm.io/gorm"
)

// NewEnforcer constructs a Casbin enforcer backed by the current database.
func NewEnforcer(db *gorm.DB) (*casbin.Enforcer, error) {
	adapter, err := gormadapter.NewAdapterByDB(db)
	if err != nil {
		return nil, err
	}
	enforcer, err := casbin.NewEnforcer("conf/rbac_model.conf", adapter)
	if err != nil {
		return nil, err
	}
	return enforcer, nil
}
