//go:build !jimu_noredis

package app

import (
	"jimu/internal/config"
	"jimu/internal/platform/logger"
	redistore "jimu/internal/platform/redisclient"
)

func init() { redisStateFactory = newRedisState }

func newRedisState(cfg *config.Config, log *logger.Logger, required bool) (optionalState, error) {
	if !required {
		return optionalState{}, nil
	}
	client, err := redistore.ConnectWithRetry(cfg.Redis, log)
	if err != nil {
		return optionalState{}, err
	}
	return optionalState{
		client:  client,
		lock:    redistore.NewLock(client, "lock"),
		closeFn: client.Close,
	}, nil
}

// WithRedisForTest 注入 Redis 客户端（仅测试使用）。
func (c *Container) WithRedisForTest(client redistore.Client) *Container {
	c.redis = optionalState{
		client:  client,
		lock:    redistore.NewLock(client, "lock"),
		closeFn: client.Close,
	}
	return c
}
