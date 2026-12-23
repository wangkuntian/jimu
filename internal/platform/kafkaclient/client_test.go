package kafkaclient

import (
	"context"
	"errors"
	"testing"

	"jimu/internal/config"

	"github.com/stretchr/testify/require"
)

func TestKafkaClientRejectsEmptyBrokers(t *testing.T) {
	_, err := ConnectWithRetry(config.KafkaConfig{}, nil)
	require.ErrorContains(t, err, "brokers")
}

func TestKafkaClientTracksAndClosesWriterReader(t *testing.T) {
	c := NewForTest(config.KafkaConfig{Brokers: []string{"localhost:9092"}})
	w, r := c.NewWriter("topic"), c.NewReader("topic", "group")
	require.NotNil(t, w)
	require.NotNil(t, r)
	require.NoError(t, c.Close())
	require.NoError(t, c.Close(), "Close 必须幂等")
	require.Nil(t, c.NewWriter("after-close"))
	require.Nil(t, c.NewReader("after-close", "group"))
}

func TestKafkaClientPingUsesConfiguredHook(t *testing.T) {
	want := errors.New("broker down")
	c := NewForTest(config.KafkaConfig{Brokers: []string{"localhost:9092"}}).WithPingForTest(func(context.Context) error {
		return want
	})
	require.ErrorIs(t, c.Ping(context.Background()), want)
}
