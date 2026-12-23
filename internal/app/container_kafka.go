//go:build !jimu_nokafka

package app

import (
	"jimu/internal/config"
	"jimu/internal/platform/kafkaclient"
	"jimu/internal/platform/logger"
)

func init() { kafkaStateFactory = newKafkaState }

func newKafkaState(cfg *config.Config, log *logger.Logger, required bool) (optionalState, error) {
	if !required {
		return optionalState{}, nil
	}
	client, err := kafkaclient.ConnectWithRetry(cfg.Kafka, log)
	if err != nil {
		return optionalState{}, err
	}
	return optionalState{
		client:  client,
		closeFn: func() error { return client.Close() },
	}, nil
}

// WithKafkaForTest 注入 Kafka 客户端（仅测试使用）。
func (c *Container) WithKafkaForTest(client *kafkaclient.Client) *Container {
	c.kafka = optionalState{
		client:  client,
		closeFn: func() error { return client.Close() },
	}
	return c
}
