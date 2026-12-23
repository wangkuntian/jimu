package s3

import (
	"testing"

	"jimu/internal/capabilities/storage"
	"jimu/internal/config"
	"jimu/internal/platform/s3client"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestS3StorageURLWithBaseURL 配置了 baseURL 时用它拼路径
func TestS3StorageURLWithBaseURL(t *testing.T) {
	s := &S3Storage{
		client:  s3client.NewForTest(config.S3Config{Bucket: "b", Region: "us-east-1"}),
		baseURL: "https://cdn.example.com",
	}
	assert.Equal(t, "https://cdn.example.com/a/b.txt", s.URL("a/b.txt"))
}

// TestS3StorageURLWithoutBaseURL 无 baseURL 时走客户端默认 S3 域名
func TestS3StorageURLWithoutBaseURL(t *testing.T) {
	s := &S3Storage{
		client:  s3client.NewForTest(config.S3Config{Bucket: "b", Region: "us-east-1"}),
		baseURL: "",
	}
	got := s.URL("k")
	assert.Contains(t, got, "b.s3")
	assert.Contains(t, got, "/k")
}

// TestStorageS3RequiresKernelClient S3 兼容驱动必须获得内核注入的 *s3client.Client。
func TestStorageS3RequiresKernelClient(t *testing.T) {
	for _, ty := range []storage.StorageType{storage.StorageTypeS3, storage.StorageTypeMinIO, storage.StorageTypeOSS} {
		_, err := storage.New(storage.Config{Type: ty})
		require.ErrorContains(t, err, "s3 client", "type=%s", ty)

		_, err = storage.New(storage.Config{Type: ty, S3Client: "wrong-type"})
		require.ErrorContains(t, err, "s3 client", "type=%s", ty)
	}
}

// TestS3CompatibleStorageAcceptsKernelClient 注入内核客户端后三种类型都能构造。
func TestS3CompatibleStorageAcceptsKernelClient(t *testing.T) {
	client := s3client.NewForTest(config.S3Config{Bucket: "b", Region: "us-east-1"})
	for _, ty := range []storage.StorageType{storage.StorageTypeS3, storage.StorageTypeMinIO, storage.StorageTypeOSS} {
		s, err := storage.New(storage.Config{Type: ty, S3Client: client})
		require.NoError(t, err, "type=%s", ty)
		impl, ok := s.(*S3Storage)
		require.True(t, ok)
		assert.Same(t, client, impl.client)
	}
}
