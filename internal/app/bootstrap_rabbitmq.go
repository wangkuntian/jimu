//go:build !jimu_norabbitmq

package app

import (
	"context"

	"jimu/internal/platform/health"
	"jimu/internal/platform/rabbitmqclient"
)

func init() { readinessHooks = append(readinessHooks, rabbitMQHealthCheck) }

// rabbitMQHealthCheck 把 RabbitMQ 连通性并入 /readyz。
func rabbitMQHealthCheck(container *Container) []health.Checker {
	client, _ := container.rabbitmq.client.(*rabbitmqclient.Client)
	if client == nil {
		return nil
	}
	return []health.Checker{health.CheckerFunc(func(ctx context.Context) error {
		return client.Ping(ctx)
	})}
}
