//go:build !jimu_nos3

package app

import (
	"context"

	"jimu/internal/platform/health"
	"jimu/internal/platform/s3client"
)

func init() { readinessHooks = append(readinessHooks, s3HealthCheck) }

// s3HealthCheck 把 S3 兼容存储连通性并入 /readyz。
func s3HealthCheck(container *Container) []health.Checker {
	client, _ := container.s3.client.(*s3client.Client)
	if client == nil {
		return nil
	}
	return []health.Checker{health.CheckerFunc(func(ctx context.Context) error {
		return client.Ping(ctx)
	})}
}
