//go:build !jimu_nos3

package app

import (
	"context"
	"testing"

	"jimu/internal/config"
	"jimu/internal/platform/s3client"

	"github.com/stretchr/testify/require"
)

func TestContainerS3HealthAndClose(t *testing.T) {
	client := s3client.NewForTest(config.S3Config{Bucket: "b"})
	container := &Container{runtime: runtimeDeps{stopFn: func(context.Context) error { return nil }}}
	container.WithS3ForTest(client)
	require.True(t, container.HasS3())

	checkers := s3HealthCheck(container)
	require.Len(t, checkers, 1)
	require.NoError(t, checkers[0].Ping(t.Context()))

	require.NoError(t, container.Stop(t.Context()))
	require.ErrorContains(t, client.Ping(t.Context()), "closed", "Stop 必须关闭 S3 客户端")

	withoutS3 := &Container{runtime: runtimeDeps{stopFn: func(context.Context) error { return nil }}}
	require.False(t, withoutS3.HasS3())
	require.Empty(t, s3HealthCheck(withoutS3))
	require.NoError(t, withoutS3.Stop(t.Context()))
}

func TestNewS3StateRejectsEmptyBucket(t *testing.T) {
	_, err := newS3State(&config.Config{}, nil, true)
	require.ErrorContains(t, err, "bucket")

	state, err := newS3State(&config.Config{}, nil, false)
	require.NoError(t, err)
	require.False(t, state.hasClient())
}
