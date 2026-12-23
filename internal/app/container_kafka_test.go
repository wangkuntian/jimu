//go:build !jimu_nokafka

package app

import (
	"context"
	"testing"

	"jimu/internal/config"
	"jimu/internal/platform/kafkaclient"

	"github.com/stretchr/testify/require"
)

func TestContainerKafkaHealthAndClose(t *testing.T) {
	client := kafkaclient.NewForTest(config.KafkaConfig{Brokers: []string{"localhost:9092"}})
	container := &Container{runtime: runtimeDeps{stopFn: func(context.Context) error { return nil }}}
	container.WithKafkaForTest(client)
	require.True(t, container.HasKafka())

	checkers := kafkaHealthCheck(container)
	require.Len(t, checkers, 1)
	require.NoError(t, checkers[0].Ping(t.Context()))

	require.NoError(t, container.Stop(t.Context()))
	require.Nil(t, client.NewWriter("after-stop"), "Stop 必须关闭 Kafka 客户端")

	withoutKafka := &Container{runtime: runtimeDeps{stopFn: func(context.Context) error { return nil }}}
	require.False(t, withoutKafka.HasKafka())
	require.Empty(t, kafkaHealthCheck(withoutKafka))
	require.NoError(t, withoutKafka.Stop(t.Context()))
}

func TestNewKafkaStateRejectsEmptyBrokers(t *testing.T) {
	_, err := newKafkaState(&config.Config{}, nil, true)
	require.ErrorContains(t, err, "brokers")

	state, err := newKafkaState(&config.Config{}, nil, false)
	require.NoError(t, err)
	require.False(t, state.hasClient())
}
