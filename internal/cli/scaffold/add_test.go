package scaffold

import (
	"bytes"
	"testing"

	"jimu/tools/generator"

	"github.com/stretchr/testify/assert"
)

// capability add 不跑 tidy/build（比 new 快），所以必须在输出里说明「未验证」，
// 否则编译错误要等用户下次自己构建才暴露。
func TestPrintAddPlanMarksUnverifiedBuild(t *testing.T) {
	var out bytes.Buffer
	printAddPlan(&out, &generator.Result{Dir: "/tmp/proj", Changed: []string{"a.go"}, Capabilities: []string{"queue"}}, false)
	assert.Contains(t, out.String(), "unverified")
	assert.Contains(t, out.String(), "jimu check --deep")

	// dry-run 没有落盘，不需要「未验证」提示。
	out.Reset()
	printAddPlan(&out, &generator.Result{Dir: "/tmp/proj", Changed: []string{"a.go"}, Capabilities: []string{"queue"}}, true)
	assert.NotContains(t, out.String(), "unverified")

	// 无改动时不出现提示。
	out.Reset()
	printAddPlan(&out, &generator.Result{Dir: "/tmp/proj"}, false)
	assert.NotContains(t, out.String(), "unverified")
}
