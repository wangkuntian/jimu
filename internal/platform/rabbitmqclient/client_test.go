package rabbitmqclient

import (
	"context"
	"errors"
	"testing"

	"jimu/internal/config"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/require"
)

func TestRabbitMQClientRejectsEmptyURL(t *testing.T) {
	_, err := ConnectWithRetry(config.RabbitMQConfig{}, nil)
	require.ErrorContains(t, err, "url")

	_, err = ConnectWithRetry(config.RabbitMQConfig{URL: "  "}, nil)
	require.ErrorContains(t, err, "url")
}

type fakeCloser struct {
	name   string
	order  *[]string
	closed int
	err    error
}

func (f *fakeCloser) Close() error {
	f.closed++
	*f.order = append(*f.order, f.name)
	return f.err
}

type fakeConnection struct {
	order  *[]string
	closed bool
	calls  int
	err    error
}

func (f *fakeConnection) Channel() (*amqp.Channel, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeConnection) IsClosed() bool { return f.closed }

func (f *fakeConnection) Close() error {
	f.calls++
	*f.order = append(*f.order, "connection")
	return f.err
}

func TestRabbitMQClientClosesChannelsAndConnection(t *testing.T) {
	var order []string
	ch1 := &fakeCloser{name: "channel-1", order: &order}
	ch2 := &fakeCloser{name: "channel-2", order: &order}
	conn := &fakeConnection{order: &order}
	c := &Client{
		cfg:      config.RabbitMQConfig{URL: "amqp://guest:guest@localhost:5672/"},
		conn:     conn,
		channels: []channelCloser{ch1, ch2},
	}

	require.NoError(t, c.Close())
	require.Equal(t, []string{"channel-1", "channel-2", "connection"}, order, "Close 必须先关 channel 再关连接")
	require.Equal(t, 1, ch1.closed)
	require.Equal(t, 1, ch2.closed)
	require.Equal(t, 1, conn.calls)

	require.NoError(t, c.Close(), "Close 必须幂等")
	require.Equal(t, []string{"channel-1", "channel-2", "connection"}, order)
	_, err := c.Channel()
	require.ErrorContains(t, err, "closed")
}

func TestRabbitMQClientChannelRequiresConnection(t *testing.T) {
	c := NewForTest(config.RabbitMQConfig{URL: "amqp://guest:guest@localhost:5672/"})
	_, err := c.Channel()
	require.ErrorContains(t, err, "not connected")
}

func TestRabbitMQClientPingRejectsClosedConnection(t *testing.T) {
	var order []string
	c := &Client{conn: &fakeConnection{order: &order, closed: true}}
	require.ErrorContains(t, c.Ping(context.Background()), "closed")

	require.ErrorContains(t, (&Client{}).Ping(context.Background()), "closed")
}

func TestRabbitMQClientPingUsesConfiguredHook(t *testing.T) {
	want := errors.New("broker down")
	c := NewForTest(config.RabbitMQConfig{URL: "amqp://guest:guest@localhost:5672/"}).WithPingForTest(func(context.Context) error {
		return want
	})
	require.ErrorIs(t, c.Ping(context.Background()), want)
}
