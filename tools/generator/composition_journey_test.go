package generator

import (
	"os/exec"
	"testing"

	"jimu/tools/generator/workspace"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 从预设/组合项目出发「加积木」的旅程门禁。
//
// composition_matrix_test.go 的矩阵只覆盖 `new --with`，且在 JIMU_HEAVY_MATRIX=1 后面；
// 普通 CI 因此完全看不到 `capability add` 这条路径。这里的用例是产品承诺的最短路径：
// 生成 → 追加能力 → 生成项目必须仍能构建。只跑 go build（不跑生成项目的全量测试），
// 保证能进普通测试而不显著拖慢 CI。
var addJourneyCases = []struct {
	name    string
	preset  string // 官方预设（NewOptions.Template）
	with    string // 或 --with 组合（与 preset 互斥）
	add     string // capability add 的参数（可逗号批次）
	driver  string
	want    []string // manifest.composition.requested 的期望集合
	support string
}{
	{
		name: "minimal-identity-batch", preset: "minimal",
		add:     "user,access,auth",
		want:    []string{"user", "access", "auth"},
		support: "certified",
	},
	{
		name: "auth-queue", preset: "auth",
		add:  "queue",
		want: []string{"user", "access", "auth", "queue"},
	},
	{
		name: "auth-storage-s3", preset: "auth",
		add: "storage", driver: "s3",
		want: []string{"user", "access", "auth", "storage"},
	},
	{
		name: "apikey-queue", with: "apikey",
		add:  "queue",
		want: []string{"apikey", "queue"},
	},
}

func runAddCapabilityJourney(t *testing.T, tc struct {
	name    string
	preset  string
	with    string
	add     string
	driver  string
	want    []string
	support string
}) {
	t.Helper()
	root := frameworkRootForTest(t)
	dir := generateForTest(t, NewOptions{Template: tc.preset, With: tc.with})

	_, err := AddCapability(AddOptions{Dir: dir, Name: tc.add, Driver: tc.driver, From: root})
	require.NoError(t, err, "add %q to %s%s", tc.add, tc.preset, tc.with)

	doc, err := workspace.LoadProjectManifest(dir)
	require.NoError(t, err)
	assert.ElementsMatch(t, tc.want, doc.Composition.Requested, "requested 必须记录用户实际写的选择")
	wantSupport := tc.support
	if wantSupport == "" {
		wantSupport = "experimental"
	}
	assert.Equal(t, wantSupport, doc.Composition.Support)

	build := exec.Command("go", "build", "./...")
	build.Dir = dir
	output, err := build.CombinedOutput()
	require.NoError(t, err, "生成项目在 add 之后必须可构建：\n%s", output)
}

func TestAddCapabilityJourneyMinimalIdentityBatch(t *testing.T) {
	runAddCapabilityJourney(t, addJourneyCases[0])
}

func TestAddCapabilityJourneyAuthQueue(t *testing.T) {
	runAddCapabilityJourney(t, addJourneyCases[1])
}

func TestAddCapabilityJourneyAuthStorageS3(t *testing.T) {
	runAddCapabilityJourney(t, addJourneyCases[2])
}

func TestAddCapabilityJourneyApikeyQueue(t *testing.T) {
	runAddCapabilityJourney(t, addJourneyCases[3])
}
