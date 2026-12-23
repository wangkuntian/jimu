//go:build !jimu_nos3

package app

import (
	"jimu/internal/config"
	"jimu/internal/platform/logger"
	"jimu/internal/platform/s3client"
)

func init() { s3StateFactory = newS3State }

func newS3State(cfg *config.Config, log *logger.Logger, required bool) (optionalState, error) {
	if !required {
		return optionalState{}, nil
	}
	client, err := s3client.ConnectWithRetry(cfg.S3, log)
	if err != nil {
		return optionalState{}, err
	}
	return optionalState{
		client:  client,
		closeFn: func() error { return client.Close() },
	}, nil
}

// WithS3ForTest 注入 S3 客户端（仅测试使用）。
func (c *Container) WithS3ForTest(client *s3client.Client) *Container {
	c.s3 = optionalState{
		client:  client,
		closeFn: func() error { return client.Close() },
	}
	return c
}
