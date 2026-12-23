//go:build !jimu_lean && !jimu_nodb

package app

import (
	"fmt"

	"jimu/internal/platform/scheduler"

	"gorm.io/gorm"
)

func init() {
	mysqlStoreFactory = func(handle any) (any, error) {
		conn, _ := handle.(*gorm.DB)
		if conn == nil {
			return nil, fmt.Errorf("scheduler store mysql requires a mysql runtime service")
		}
		return scheduler.NewMySQLStore(conn), nil
	}
}
