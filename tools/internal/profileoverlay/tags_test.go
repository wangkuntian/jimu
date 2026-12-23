package profileoverlay

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuildTagsMatchesProfileBaseServices 固定形态的裁剪依据：full 启用全部基础服务
// 无需 tag；minimal 只启用 db/redis，必须以空实现 tag 排除 kafka/rabbitmq/s3 客户端。
func TestBuildTagsMatchesProfileBaseServices(t *testing.T) {
	full, err := BuildTags("full")
	require.NoError(t, err)
	assert.Empty(t, full)

	minimal, err := BuildTags("minimal")
	require.NoError(t, err)
	assert.Equal(t, []string{"jimu_nokafka", "jimu_norabbitmq", "jimu_nos3"}, minimal)

	_, err = BuildTags("ghost")
	require.ErrorContains(t, err, `unknown profile "ghost"`)
}
