//go:build !jimu_no_otel && !jimu_nodb

package app

import (
	"gorm.io/gorm"
	gormotel "gorm.io/plugin/opentelemetry/tracing"
)

func init() {
	dbOTelInstrument = func(handle any) error {
		conn, _ := handle.(*gorm.DB)
		if conn == nil {
			return nil
		}
		return conn.Use(gormotel.NewPlugin())
	}
}
