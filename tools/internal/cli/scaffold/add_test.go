package scaffold

import (
	"bytes"
	"testing"

	"jimu/tools/generator"

	"github.com/stretchr/testify/assert"
)

// capability add 不跑 tidy/build（比 new 快），所以必须在输出里说明「未验证」，
// 否则编译错误要等用户下次自己构建才暴露。
func TestParseCapabilityArgAcceptsNameAndDriverShorthand(t *testing.T) {
	name, driver, err := parseCapabilityArg("cache:memory", "")
	assert.NoError(t, err)
	assert.Equal(t, "cache", name)
	assert.Equal(t, "memory", driver)

	name, driver, err = parseCapabilityArg("user,access", "")
	assert.NoError(t, err)
	assert.Equal(t, "user,access", name)
	assert.Equal(t, "", driver)

	name, driver, err = parseCapabilityArg("cache:memory", "memory")
	assert.NoError(t, err)
	assert.Equal(t, "cache", name)
	assert.Equal(t, "memory", driver)

	_, _, err = parseCapabilityArg("cache:memory", "redis")
	assert.ErrorContains(t, err, "conflicts")
	_, _, err = parseCapabilityArg("cache:memory,user", "")
	assert.ErrorContains(t, err, "one capability")
	_, _, err = parseCapabilityArg("cache:", "")
	assert.ErrorContains(t, err, "invalid")
}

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
