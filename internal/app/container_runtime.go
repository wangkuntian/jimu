//go:build !jimu_lean

package app

import (
	"context"
	"fmt"
	"time"

	"jimu/internal/config"
	"jimu/internal/platform/httpclient"
	"jimu/internal/platform/logger"
	"jimu/internal/platform/metrics"
	"jimu/internal/platform/reporter"
	"jimu/internal/platform/scheduler"
)

func init() { runtimeDepsFactory = newRuntimeDeps }

func newRuntimeDeps(
	cfg *config.Config,
	log *logger.Logger,
	capCfgs *CapabilityConfigs,
	database dbState,
	redis optionalState,
) (runtimeDeps, error) {
	var schedulerCfg scheduler.Config
	if c, ok := SectionOf[*scheduler.Config](capCfgs, scheduler.ConfigKey); ok {
		schedulerCfg = *c
	}
	var schedStore scheduler.Store = scheduler.NewMemoryStore()
	if schedulerCfg.Store == scheduler.StoreMySQL {
		rawStore, err := database.mysqlStore()
		if err != nil {
			return runtimeDeps{}, err
		}
		store, ok := rawStore.(scheduler.Store)
		if !ok {
			return runtimeDeps{}, fmt.Errorf("scheduler store mysql requires a mysql runtime service")
		}
		schedStore = store
	}
	var sched *scheduler.CronScheduler
	if schedulerCfg.Store == scheduler.StoreMySQL {
		sched = scheduler.NewWithStore(log, schedStore, redis.locker())
	} else {
		sched = scheduler.NewWithStore(log, schedStore, nil)
	}

	httpClient := httpclient.New(httpclient.Config{
		TimeoutSec:      cfg.HTTPClient.TimeoutSec,
		MaxRetries:      cfg.HTTPClient.MaxRetries,
		RetryIntervalMS: cfg.HTTPClient.RetryIntervalMS,
		RateLimitRate:   cfg.HTTPClient.RateLimitRate,
		RateLimitBurst:  cfg.HTTPClient.RateLimitBurst,
	})
	collector, err := database.collector()
	if err != nil {
		return runtimeDeps{}, err
	}
	errorReporter := reporter.NewReporter(cfg.ErrorReport.Enabled, log.Errorw)
	return runtimeDeps{
		jobRegistry: sched,
		scheduler:   sched,
		httpClient:  httpClient,
		reporter:    errorReporter,
		collector:   collector,
		stopFn: func(context.Context) error {
			if errorReporter != nil {
				errorReporter.Flush(5 * time.Second)
			}
			return nil
		},
		collectFn: func() {
			if collector != nil {
				collector.Collect()
			}
			metrics.CollectRuntime()
		},
	}, nil
}
