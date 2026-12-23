package app

import (
	"context"
	"fmt"

	"jimu/internal/config"
	"jimu/internal/contract"
	"jimu/internal/platform/health"
	"jimu/internal/platform/lock"
	"jimu/internal/platform/logger"

	"go.uber.org/zap/zapcore"
)

// optionalState 是可选内核客户端的通用运行时状态；未启用对应基础服务时保持零值。
type optionalState struct {
	client  any
	lock    lock.Locker
	closeFn func() error
}

func (s optionalState) close() error {
	if s.closeFn == nil {
		return nil
	}
	return s.closeFn()
}

func (s optionalState) hasClient() bool { return s.client != nil }

func (s optionalState) locker() lock.Locker { return s.lock }

// dbState 是数据库内核的通用运行时状态；未启用数据库或未编译数据库客户端时保持零值。
type dbState struct {
	handleFn         func() any
	closeFn          func() error
	instrumentOTelFn func() error
	collectorFn      func() (contract.MetricsCollector, error)
	readinessFn      func() ([]health.Checker, error)
	mysqlStoreFn     func() (any, error)
}

func (s dbState) handle() any {
	if s.handleFn == nil {
		return nil
	}
	return s.handleFn()
}

func (s dbState) close() error {
	if s.closeFn == nil {
		return nil
	}
	return s.closeFn()
}

func (s dbState) instrumentOTel() error {
	if s.instrumentOTelFn == nil {
		return nil
	}
	return s.instrumentOTelFn()
}

func (s dbState) collector() (contract.MetricsCollector, error) {
	if s.collectorFn == nil {
		return nil, nil
	}
	return s.collectorFn()
}

func (s dbState) readiness() ([]health.Checker, error) {
	if s.readinessFn == nil {
		return nil, nil
	}
	return s.readinessFn()
}

func (s dbState) mysqlStore() (any, error) {
	if s.mysqlStoreFn == nil {
		return nil, fmt.Errorf("scheduler store mysql requires a mysql runtime service")
	}
	return s.mysqlStoreFn()
}

// runtimeDeps 是内核运行期组件集合；lean 构建由默认工厂提供空实现。
type runtimeDeps struct {
	jobRegistry contract.JobRegistry
	scheduler   contract.Scheduler
	httpClient  contract.HTTPClient
	reporter    contract.Reporter
	collector   contract.MetricsCollector
	stopFn      func(context.Context) error
	collectFn   func()
}

type otelHooks interface {
	extraCores() []zapcore.Core
	shutdown(context.Context) error
}

// otelState 持有可选的 OTel 运行期实现；未编译 OTel 时实现为空。
type otelState struct {
	hooks otelHooks
}

func (s otelState) extraCores() []zapcore.Core {
	if s.hooks == nil {
		return nil
	}
	return s.hooks.extraCores()
}

func (s otelState) shutdown(ctx context.Context) error {
	if s.hooks == nil {
		return nil
	}
	return s.hooks.shutdown(ctx)
}

var (
	redisStateFactory = func(*config.Config, *logger.Logger, bool) (optionalState, error) {
		return optionalState{}, nil
	}
	kafkaStateFactory = func(*config.Config, *logger.Logger, bool) (optionalState, error) {
		return optionalState{}, nil
	}
	rabbitStateFactory = func(*config.Config, *logger.Logger, bool) (optionalState, error) {
		return optionalState{}, nil
	}
	s3StateFactory = func(*config.Config, *logger.Logger, bool) (optionalState, error) {
		return optionalState{}, nil
	}
	dbStateFactory = func(*config.Config, *logger.Logger, map[contract.BaseService]bool) (dbState, error) {
		return dbState{}, nil
	}
	runtimeDepsFactory = func(*config.Config, *logger.Logger, *CapabilityConfigs, dbState, optionalState) (runtimeDeps, error) {
		return runtimeDeps{
			stopFn:    func(context.Context) error { return nil },
			collectFn: func() {},
		}, nil
	}
	otelStateFactory = func(*config.Config) otelState { return otelState{} }
)

var dbOTelInstrument = func(any) error { return nil }

var mysqlStoreFactory = func(any) (any, error) {
	return nil, fmt.Errorf("scheduler store mysql requires a mysql runtime service")
}
