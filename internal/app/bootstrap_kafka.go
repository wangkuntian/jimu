//go:build !jimu_nokafka

package app

import (
	"context"

	"jimu/internal/platform/health"
	"jimu/internal/platform/kafkaclient"
)

func init() { readinessHooks = append(readinessHooks, kafkaHealthCheck) }

// kafkaHealthCheck 把 Kafka 连通性并入 /readyz。
func kafkaHealthCheck(container *Container) []health.Checker {
	client, _ := container.kafka.client.(*kafkaclient.Client)
	if client == nil {
		return nil
	}
	return []health.Checker{health.CheckerFunc(func(ctx context.Context) error {
		return client.Ping(ctx)
	})}
}
