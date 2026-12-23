//go:build !jimu_nodb

package app

import (
	"fmt"

	"jimu/internal/config"
	"jimu/internal/contract"
	"jimu/internal/platform/db"
	"jimu/internal/platform/health"
	"jimu/internal/platform/logger"
	"jimu/internal/platform/metrics"
)

func init() { dbStateFactory = newDBState }

func newDBState(cfg *config.Config, log *logger.Logger, services map[contract.BaseService]bool) (dbState, error) {
	if err := db.InitSnowflake(cfg.ID.WorkerID); err != nil {
		return dbState{}, err
	}
	if !services[contract.BaseServiceDatabase] {
		return dbState{}, nil
	}
	conn, err := db.ConnectWithRetry(cfg.DB, log)
	if err != nil {
		return dbState{}, err
	}
	return dbState{
		handleFn: func() any { return conn },
		closeFn: func() error {
			sqlDB, err := conn.DB()
			if err != nil {
				return err
			}
			return sqlDB.Close()
		},
		collectorFn: func() (contract.MetricsCollector, error) {
			sqlDB, err := conn.DB()
			if err != nil {
				return nil, fmt.Errorf("get database pool: %w", err)
			}
			return metrics.NewDBCollector(sqlDB, "primary"), nil
		},
		readinessFn: func() ([]health.Checker, error) {
			sqlDB, err := conn.DB()
			if err != nil {
				return nil, fmt.Errorf("get database pool: %w", err)
			}
			return []health.Checker{health.NewSQLChecker(sqlDB)}, nil
		},
		instrumentOTelFn: func() error { return dbOTelInstrument(conn) },
		mysqlStoreFn:     func() (any, error) { return mysqlStoreFactory(conn) },
	}, nil
}
