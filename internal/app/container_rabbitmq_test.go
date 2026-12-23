//go:build !jimu_norabbitmq

package app

import (
	"context"
	"testing"

	"jimu/internal/config"
	"jimu/internal/platform/rabbitmqclient"

	"github.com/stretchr/testify/require"
)

func TestContainerRabbitMQHealthAndClose(t *testing.T) {
	client := rabbitmqclient.NewForTest(config.RabbitMQConfig{URL: "amqp://guest:guest@localhost:5672/"})
	container := &Container{runtime: runtimeDeps{stopFn: func(context.Context) error { return nil }}}
	container.WithRabbitMQForTest(client)
	require.True(t, container.HasRabbitMQ())

	checkers := rabbitMQHealthCheck(container)
	require.Len(t, checkers, 1)
	require.NoError(t, checkers[0].Ping(t.Context()))

	require.NoError(t, container.Stop(t.Context()))
	_, err := client.Channel()
	require.ErrorContains(t, err, "closed", "Stop 必须关闭 RabbitMQ 客户端")

	withoutRabbit := &Container{runtime: runtimeDeps{stopFn: func(context.Context) error { return nil }}}
	require.False(t, withoutRabbit.HasRabbitMQ())
	require.Empty(t, rabbitMQHealthCheck(withoutRabbit))
	require.NoError(t, withoutRabbit.Stop(t.Context()))
}

func TestNewRabbitStateRejectsEmptyURL(t *testing.T) {
	_, err := newRabbitState(&config.Config{}, nil, true)
	require.ErrorContains(t, err, "url")

	state, err := newRabbitState(&config.Config{}, nil, false)
	require.NoError(t, err)
	require.False(t, state.hasClient())
}
