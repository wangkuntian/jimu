package s3

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"jimu/internal/capabilities/storage"
	"jimu/internal/platform/s3client"
)

func init() {
	storage.Register(storage.StorageTypeS3, newS3Storage)
	storage.Register(storage.StorageTypeMinIO, newS3Storage)
	storage.Register(storage.StorageTypeOSS, newS3Storage)
}

// S3Storage S3/MinIO/OSS 对象存储实现。
// 三种类型共用内核注入的 S3 兼容客户端（path style 等连接参数由 s3 基础服务配置决定），
// 本驱动只负责按 storage.Config.BaseURL 覆盖对外 URL。
type S3Storage struct {
	client  *s3client.Client
	baseURL string
}

func newS3Storage(cfg storage.Config) (storage.Storage, error) {
	client, ok := cfg.S3Client.(*s3client.Client)
	if !ok || client == nil {
		if cfg.S3Client == nil {
			return nil, fmt.Errorf("storage s3 client is required: enable the s3 base service")
		}
		return nil, fmt.Errorf("storage s3 client has unexpected type %T", cfg.S3Client)
	}
	return &S3Storage{
		client:  client,
		baseURL: strings.TrimSuffix(cfg.BaseURL, "/"),
	}, nil
}

func (s *S3Storage) Upload(ctx context.Context, key string, reader io.Reader, size int64, contentType string) error {
	return s.client.Upload(ctx, key, reader, size, contentType)
}

func (s *S3Storage) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	return s.client.Download(ctx, key)
}

func (s *S3Storage) Delete(ctx context.Context, key string) error {
	return s.client.Delete(ctx, key)
}

func (s *S3Storage) Exists(ctx context.Context, key string) (bool, error) {
	return s.client.Exists(ctx, key)
}

func (s *S3Storage) Size(ctx context.Context, key string) (int64, error) {
	return s.client.Size(ctx, key)
}

func (s *S3Storage) URL(key string) string {
	if s.baseURL != "" {
		return s.baseURL + "/" + key
	}
	return s.client.URL(key)
}

func (s *S3Storage) PresignedURL(key string, expiry time.Duration) (string, error) {
	return s.client.PresignedURL(key, expiry)
}

func (s *S3Storage) PresignedUploadURL(key string, expiry time.Duration, contentType string) (string, error) {
	return s.client.PresignedUploadURL(key, expiry, contentType)
}

var _ storage.Storage = (*S3Storage)(nil)
