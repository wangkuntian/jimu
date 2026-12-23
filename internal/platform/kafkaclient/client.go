// Package kafkaclient 提供内核 Kafka 客户端：连接校验、writer/reader 构造与生命周期管理。
// 只有启用 kafka 基础服务的构建才会编译本包。
package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"jimu/internal/config"
	"jimu/internal/platform/logger"

	"github.com/segmentio/kafka-go"
)

// Client 持有 Kafka 连接配置，并跟踪由它创建的 writer/reader，Close 时统一关闭。
type Client struct {
	cfg config.KafkaConfig

	mu      sync.Mutex
	writers []*kafka.Writer
	readers []*kafka.Reader
	closed  bool
	pingFn  func(context.Context) error
}

// NewForTest 创建不拨号、Ping 恒成功的客户端（仅测试使用）。
func NewForTest(cfg config.KafkaConfig) *Client {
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

// ConnectWithRetry 校验 broker 配置并带重试地验证连通性。
func ConnectWithRetry(cfg config.KafkaConfig, log *logger.Logger) (*Client, error) {
	if len(cfg.Brokers) == 0 {
		return nil, errors.New("kafka: brokers are required")
	}
	client := &Client{cfg: cfg}

	const (
		maxRetries = 5
		interval   = 3 * time.Second
	)
	for attempt := 1; attempt <= maxRetries; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := client.Ping(ctx)
		cancel()
		if err == nil {
			if log != nil {
				log.Infow("kafka connected", "attempt", attempt, "brokers", strings.Join(cfg.Brokers, ","))
			}
			return client, nil
		}
		if log != nil {
			log.Warnw("retrying kafka connection",
				"attempt", attempt,
				"max_retries", maxRetries,
				"interval_sec", int(interval/time.Second),
				"error", err.Error(),
			)
		}
		time.Sleep(interval)
	}
	return nil, fmt.Errorf("kafka connection failed after %d attempts", maxRetries)
}

// NewWriter 创建并跟踪写入指定 topic 的 writer；客户端已关闭时返回 nil。
func (c *Client) NewWriter(topic string) *kafka.Writer {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	w := &kafka.Writer{
		Addr:         kafka.TCP(c.cfg.Brokers...),
		Topic:        topic,
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
	}
	c.writers = append(c.writers, w)
	return w
}

// NewReader 创建并跟踪消费指定 topic/group 的 reader；客户端已关闭时返回 nil。
func (c *Client) NewReader(topic, groupID string) *kafka.Reader {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	r := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  c.cfg.Brokers,
		GroupID:  groupID,
		Topic:    topic,
		MinBytes: 1,
		MaxBytes: 10e6,
	})
	c.readers = append(c.readers, r)
	return r
}

// Ping 验证至少一个 broker 可达。
func (c *Client) Ping(ctx context.Context) error {
	if c.pingFn != nil {
		return c.pingFn(ctx)
	}
	if len(c.cfg.Brokers) == 0 {
		return errors.New("kafka: brokers are required")
	}
	var lastErr error
	for _, broker := range c.cfg.Brokers {
		conn, err := kafka.DialContext(ctx, "tcp", broker)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		lastErr = err
	}
	return fmt.Errorf("kafka: ping failed: %w", lastErr)
}

// Close 关闭本客户端创建的全部 writer/reader；重复调用是安全的。
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	writers := c.writers
	readers := c.readers
	c.writers = nil
	c.readers = nil
	c.mu.Unlock()

	var result error
	for _, w := range writers {
		result = errors.Join(result, w.Close())
	}
	for _, r := range readers {
		result = errors.Join(result, r.Close())
	}
	return result
}
