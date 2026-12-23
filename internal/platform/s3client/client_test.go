package s3client

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"jimu/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestS3ClientRejectsEmptyBucket(t *testing.T) {
	_, err := ConnectWithRetry(config.S3Config{}, nil)
	require.ErrorContains(t, err, "bucket")
}

// newMockS3Server 起 httptest mock S3（path style），记录对象并可模拟 HeadBucket。
func newMockS3Server(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	objects := map[string][]byte{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// path style: /{bucket}/{key...}
		if r.URL.Path == "/b" || r.URL.Path == "/b/" {
			// HeadBucket
			w.WriteHeader(http.StatusOK)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, "/b/")
		if key == r.URL.Path || key == "" {
			http.Error(w, "bad path", http.StatusBadRequest)
			return
		}
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			objects[key] = b
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			mu.Lock()
			b, ok := objects[key]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write(b)
		case http.MethodHead:
			mu.Lock()
			b, ok := objects[key]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(b)))
			w.WriteHeader(http.StatusOK)
		case http.MethodDelete:
			mu.Lock()
			delete(objects, key)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newMockClient(t *testing.T) *Client {
	t.Helper()
	srv := newMockS3Server(t)
	client, err := ConnectWithRetry(config.S3Config{
		Endpoint:  srv.URL,
		Region:    "us-east-1",
		Bucket:    "b",
		AccessKey: "ak",
		SecretKey: "sk",
		PathStyle: true,
	}, nil)
	require.NoError(t, err)
	return client
}

func TestS3ClientObjectContract(t *testing.T) {
	client := newMockClient(t)
	ctx := context.Background()
	content := []byte("hello s3")

	require.NoError(t, client.Upload(ctx, "dir/a.txt", bytes.NewReader(content), int64(len(content)), "text/plain"))

	ok, err := client.Exists(ctx, "dir/a.txt")
	require.NoError(t, err)
	assert.True(t, ok)

	size, err := client.Size(ctx, "dir/a.txt")
	require.NoError(t, err)
	assert.Equal(t, int64(len(content)), size)

	rc, err := client.Download(ctx, "dir/a.txt")
	require.NoError(t, err)
	got, err := io.ReadAll(rc)
	rc.Close()
	require.NoError(t, err)
	assert.Equal(t, content, got)

	require.NoError(t, client.Delete(ctx, "dir/a.txt"))
	ok, err = client.Exists(ctx, "dir/a.txt")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestS3ClientMissingObjectAndDelete(t *testing.T) {
	client := newMockClient(t)
	ctx := context.Background()

	ok, err := client.Exists(ctx, "nope.txt")
	require.NoError(t, err)
	assert.False(t, ok)
	_, err = client.Size(ctx, "nope.txt")
	require.Error(t, err)
	_, err = client.Download(ctx, "nope.txt")
	require.Error(t, err)
	require.NoError(t, client.Delete(ctx, "ghost.txt"))
}

func TestS3ClientPingAndClose(t *testing.T) {
	client := newMockClient(t)
	require.NoError(t, client.Ping(context.Background()))
	require.NoError(t, client.Close())
	require.ErrorContains(t, client.Ping(context.Background()), "closed")
	require.NoError(t, client.Close(), "重复 Close 必须安全")
}

func TestS3ClientURLAndPresign(t *testing.T) {
	client := newMockClient(t)
	assert.Equal(t, "https://b.s3.us-east-1.amazonaws.com/a.txt", client.URL("a.txt"))
	assert.Equal(t, "https://b.s3.amazonaws.com/a.txt", NewForTest(config.S3Config{Bucket: "b"}).URL("a.txt"))

	signed, err := client.PresignedURL("a.txt", time.Minute)
	require.NoError(t, err)
	assert.Contains(t, signed, "X-Amz-Signature")
	upload, err := client.PresignedUploadURL("a.txt", time.Minute, "text/plain")
	require.NoError(t, err)
	assert.Contains(t, upload, "X-Amz-Signature")
}

func TestS3ClientNewForTestPingClose(t *testing.T) {
	client := NewForTest(config.S3Config{Bucket: "b"})
	require.NoError(t, client.Ping(context.Background()))
	require.NoError(t, client.Close())
	require.ErrorContains(t, client.Ping(context.Background()), "closed")
}
