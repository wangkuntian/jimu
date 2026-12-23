// Package s3client 提供内核 S3 兼容对象存储客户端：配置校验、对象读写与生命周期管理。
// 只有启用 s3 基础服务的构建才会编译本包。
package s3client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"jimu/internal/config"
	"jimu/internal/platform/logger"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Client 持有 S3 兼容存储客户端连接信息与 HTTP 连接池，并提供 storage.Storage 所需的对象操作。
type Client struct {
	cfg        config.S3Config
	client     *awss3.Client
	httpClient *http.Client

	mu     sync.Mutex
	closed bool
	pingFn func(context.Context) error
}

// NewForTest 创建不连接服务、Ping 恒成功的客户端（仅测试使用）。
func NewForTest(cfg config.S3Config) *Client {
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

// ConnectWithRetry 校验 S3 配置并构造客户端。AWS SDK 构造期不发起网络请求，
// 连通性由 Ping（/readyz 使用）按需探测。
func ConnectWithRetry(cfg config.S3Config, log *logger.Logger) (*Client, error) {
	if strings.TrimSpace(cfg.Bucket) == "" {
		return nil, errors.New("s3: bucket is required")
	}

	httpClient := &http.Client{}
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		httpClient.Transport = transport.Clone()
	}

	optFns := []func(*awsconfig.LoadOptions) error{awsconfig.WithHTTPClient(httpClient)}
	if cfg.AccessKey != "" && cfg.SecretKey != "" {
		optFns = append(optFns, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		))
	}
	if cfg.Region != "" {
		optFns = append(optFns, awsconfig.WithRegion(cfg.Region))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(context.Background(), optFns...)
	if err != nil {
		return nil, fmt.Errorf("load aws config: %w", err)
	}
	client := awss3.NewFromConfig(awsCfg, func(o *awss3.Options) {
		if cfg.Endpoint != "" {
			// 自定义端点（MinIO/OSS 等兼容 S3 的服务），替代已废弃的 EndpointResolver
			o.BaseEndpoint = aws.String(cfg.Endpoint)
		}
		o.UsePathStyle = cfg.PathStyle
	})
	if log != nil {
		log.Infow("s3 client initialized",
			"bucket", cfg.Bucket,
			"endpoint", cfg.Endpoint,
			"path_style", cfg.PathStyle,
		)
	}
	return &Client{cfg: cfg, client: client, httpClient: httpClient}, nil
}

// Ping 通过 HeadBucket 验证存储服务可达。
func (c *Client) Ping(ctx context.Context) error {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return errors.New("s3: client is closed")
	}
	if c.pingFn != nil {
		return c.pingFn(ctx)
	}
	if c.client == nil {
		return errors.New("s3: client is not connected")
	}
	if _, err := c.client.HeadBucket(ctx, &awss3.HeadBucketInput{
		Bucket: aws.String(c.cfg.Bucket),
	}); err != nil {
		return fmt.Errorf("s3: ping failed: %w", err)
	}
	return nil
}

// Close 释放空闲 HTTP 连接并标记客户端已关闭；重复调用是安全的。
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	httpClient := c.httpClient
	c.httpClient = nil
	c.mu.Unlock()

	if httpClient != nil {
		httpClient.CloseIdleConnections()
	}
	return nil
}

// Upload 上传对象。
func (c *Client) Upload(ctx context.Context, key string, reader io.Reader, size int64, contentType string) error {
	if c.client == nil {
		return errors.New("s3: client is not connected")
	}
	_, err := c.client.PutObject(ctx, &awss3.PutObjectInput{
		Bucket:      aws.String(c.cfg.Bucket),
		Key:         aws.String(key),
		Body:        reader,
		ContentType: aws.String(contentType),
	})
	return err
}

// Download 下载对象。
func (c *Client) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	if c.client == nil {
		return nil, errors.New("s3: client is not connected")
	}
	out, err := c.client.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

// Delete 删除对象。
func (c *Client) Delete(ctx context.Context, key string) error {
	if c.client == nil {
		return errors.New("s3: client is not connected")
	}
	_, err := c.client.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	})
	return err
}

// Exists 检查对象是否存在。
func (c *Client) Exists(ctx context.Context, key string) (bool, error) {
	if c.client == nil {
		return false, errors.New("s3: client is not connected")
	}
	_, err := c.client.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var notFound *types.NotFound
		if errors.As(err, &notFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// Size 返回对象字节数。
func (c *Client) Size(ctx context.Context, key string) (int64, error) {
	if c.client == nil {
		return 0, errors.New("s3: client is not connected")
	}
	out, err := c.client.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return 0, err
	}
	if out.ContentLength == nil {
		return 0, nil
	}
	return *out.ContentLength, nil
}

// URL 返回对象的公开访问 URL。自定义端点（MinIO/OSS）的对外域名由 storage 驱动的
// base_url 覆盖；未配置时保持 AWS 虚拟主机风格。
func (c *Client) URL(key string) string {
	key = strings.TrimPrefix(key, "/")
	if c.cfg.Region == "" {
		return fmt.Sprintf("https://%s.s3.amazonaws.com/%s", c.cfg.Bucket, key)
	}
	return fmt.Sprintf("https://%s.s3.%s.amazonaws.com/%s", c.cfg.Bucket, c.cfg.Region, key)
}

// PresignedURL 生成对象下载预签名 URL。
func (c *Client) PresignedURL(key string, expiry time.Duration) (string, error) {
	if c.client == nil {
		return "", errors.New("s3: client is not connected")
	}
	client := awss3.NewPresignClient(c.client)
	out, err := client.PresignGetObject(context.Background(), &awss3.GetObjectInput{
		Bucket: aws.String(c.cfg.Bucket),
		Key:    aws.String(key),
	}, func(o *awss3.PresignOptions) {
		o.Expires = expiry
	})
	if err != nil {
		return "", err
	}
	return out.URL, nil
}

// PresignedUploadURL 生成对象上传预签名 URL。
func (c *Client) PresignedUploadURL(key string, expiry time.Duration, contentType string) (string, error) {
	if c.client == nil {
		return "", errors.New("s3: client is not connected")
	}
	client := awss3.NewPresignClient(c.client)
	out, err := client.PresignPutObject(context.Background(), &awss3.PutObjectInput{
		Bucket:      aws.String(c.cfg.Bucket),
		Key:         aws.String(key),
		ContentType: aws.String(contentType),
	}, func(o *awss3.PresignOptions) {
		o.Expires = expiry
	})
	if err != nil {
		return "", err
	}
	return out.URL, nil
}
