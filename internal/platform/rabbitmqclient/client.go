// Package rabbitmqclient 提供内核 RabbitMQ 客户端：连接校验、channel 打开与生命周期管理。
// 只有启用 rabbitmq 基础服务的构建才会编译本包。
package rabbitmqclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"jimu/internal/config"
	"jimu/internal/platform/logger"

	amqp "github.com/rabbitmq/amqp091-go"
)

// amqpConnection 抽象 *amqp.Connection 的连通性与关闭能力，便于测试连接生命周期。
type amqpConnection interface {
	Channel() (*amqp.Channel, error)
	IsClosed() bool
	Close() error
}

type channelCloser interface {
	Close() error
}

// Client 持有 RabbitMQ 连接，并跟踪由它打开的 channel；Close 时先关 channel 再关连接。
type Client struct {
	cfg config.RabbitMQConfig

	mu       sync.Mutex
	conn     amqpConnection
	channels []channelCloser
	closed   bool
	pingFn   func(context.Context) error
}

// NewForTest 创建不拨号、Ping 恒成功的客户端（仅测试使用）。
func NewForTest(cfg config.RabbitMQConfig) *Client {
	return &Client{
		cfg:    cfg,
		pingFn: func(context.Context) error { return nil },
	}
}

// WithPingForTest 替换 Ping 实现（仅测试使用）。
func (c *Client) WithPingForTest(fn func(context.Context) error) *Client {
	c.pingFn = fn
	return c
}

// ConnectWithRetry 校验 AMQP URL 并带重试地建立连接。
func ConnectWithRetry(cfg config.RabbitMQConfig, log *logger.Logger) (*Client, error) {
	if strings.TrimSpace(cfg.URL) == "" {
		return nil, errors.New("rabbitmq: url is required")
	}

	const (
		maxRetries = 5
		interval   = 3 * time.Second
	)
	var lastErr error
	for attempt := 1; attempt <= maxRetries; attempt++ {
		conn, err := amqp.Dial(cfg.URL)
		if err == nil {
			if log != nil {
				log.Infow("rabbitmq connected", "attempt", attempt)
			}
			return &Client{cfg: cfg, conn: conn}, nil
		}
		lastErr = err
		if log != nil {
			log.Warnw("retrying rabbitmq connection",
				"attempt", attempt,
				"max_retries", maxRetries,
				"interval_sec", int(interval/time.Second),
				"error", err.Error(),
			)
		}
		if attempt < maxRetries {
			time.Sleep(interval)
		}
	}
	return nil, fmt.Errorf("rabbitmq connection failed after %d attempts: %w", maxRetries, lastErr)
}

// Channel 打开并跟踪一个 channel；客户端已关闭或未连接时返回错误。
func (c *Client) Channel() (*amqp.Channel, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, errors.New("rabbitmq: client is closed")
	}
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return nil, errors.New("rabbitmq: client is not connected")
	}
	ch, err := conn.Channel()
	if err != nil {
		return nil, fmt.Errorf("rabbitmq: open channel: %w", err)
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		_ = ch.Close()
		return nil, errors.New("rabbitmq: client is closed")
	}
	c.channels = append(c.channels, ch)
	c.mu.Unlock()
	return ch, nil
}

// Ping 检查连接健康状态；不消费任何消息。
func (c *Client) Ping(ctx context.Context) error {
	if c.pingFn != nil {
		return c.pingFn(ctx)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	conn := c.conn
	closed := c.closed
	c.mu.Unlock()
	if closed || conn == nil || conn.IsClosed() {
		return errors.New("rabbitmq: connection is closed")
	}
	// 开/关一个临时 channel 验证 broker 仍响应，不声明队列也不消费消息。
	ch, err := conn.Channel()
	if err != nil {
		return fmt.Errorf("rabbitmq: ping failed: %w", err)
	}
	if err := ch.Close(); err != nil {
		return fmt.Errorf("rabbitmq: ping failed: %w", err)
	}
	return nil
}

// Close 先关闭全部已打开的 channel，再关闭连接；重复调用是安全的。
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	channels := c.channels
	c.channels = nil
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()

	var result error
	for _, ch := range channels {
		if ch != nil {
			result = errors.Join(result, ch.Close())
		}
	}
	if conn != nil {
		result = errors.Join(result, conn.Close())
	}
	return result
}
