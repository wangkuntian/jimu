//go:build !jimu_norabbitmq

package app

import (
	"jimu/internal/config"
	"jimu/internal/platform/logger"
	"jimu/internal/platform/rabbitmqclient"
)

func init() { rabbitStateFactory = newRabbitState }

func newRabbitState(cfg *config.Config, log *logger.Logger, required bool) (optionalState, error) {
	if !required {
		return optionalState{}, nil
	}
	client, err := rabbitmqclient.ConnectWithRetry(cfg.RabbitMQ, log)
	if err != nil {
		return optionalState{}, err
	}
	return optionalState{
		client:  client,
		closeFn: func() error { return client.Close() },
	}, nil
}

// WithRabbitMQForTest 注入 RabbitMQ 客户端（仅测试使用）。
func (c *Container) WithRabbitMQForTest(client *rabbitmqclient.Client) *Container {
	c.rabbitmq = optionalState{
		client:  client,
		closeFn: func() error { return client.Close() },
	}
	return c
}
