package assembly

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"jimu/internal/app"
)

// TestRunCallsExtensionBeforeSeed Extension 在能力接线之后、Seed 之前执行：
// 扩展经 Context 注册的模块必须已被 Seed 看到。
func TestRunCallsExtensionBeforeSeed(t *testing.T) {
	t.Chdir(filepath.Join("..", "..")) // configs/ 相对仓库根

	extCalled := false
	seedSawExtension := false
	var seedModules []string
	seedErr := errors.New("stop at seed")
	a := Assembly{
		Name: "extension-order-test",
		Extension: func(ctx *Context) error {
			extCalled = true
			return ctx.Register(fakeModule{name: "extension-module"})
		},
		Seed: func(ctx *Context) error {
			seedSawExtension = extCalled
			seedModules = moduleNames(ctx)
			return seedErr
		},
	}

	err := Run(a)
	require.ErrorIs(t, err, seedErr)
	require.Contains(t, err.Error(), "seed assembly")
	require.True(t, seedSawExtension, "Seed 必须能看到 Extension 已执行")
	require.Equal(t, []string{"extension-module"}, seedModules)
}

// TestRunWrapsExtensionErrorBeforeSeed Extension 失败必须带上 extension 上下文上抛，
// 且 Seed 不得执行。
func TestRunWrapsExtensionErrorBeforeSeed(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))

	extErr := errors.New("extension boom")
	seedCalled := false
	a := Assembly{
		Name: "extension-error-test",
		Extension: func(*Context) error {
			return extErr
		},
		Seed: func(*Context) error {
			seedCalled = true
			return nil
		},
	}

	err := Run(a)
	require.ErrorIs(t, err, extErr)
	require.Contains(t, err.Error(), "extension")
	require.False(t, seedCalled, "Extension 失败后 Seed 不得执行")
}

// TestRunNilExtensionKeepsBehavior nil Extension 是 no-op，Seed 仍按原流程执行。
func TestRunNilExtensionKeepsBehavior(t *testing.T) {
	t.Chdir(filepath.Join("..", ".."))

	seedErr := errors.New("stop at seed")
	a := Assembly{
		Name: "nil-extension-test",
		Seed: func(*Context) error { return seedErr },
	}
	require.ErrorIs(t, Run(a), seedErr)
}

// TestWireForDoesNotInvokeExtension 只有 Run 调用 Extension；WireFor 不得触发。
func TestWireForDoesNotInvokeExtension(t *testing.T) {
	called := false
	a := Assembly{
		Name: "wirefor-no-extension",
		Extension: func(*Context) error {
			called = true
			return nil
		},
	}

	ctx, modules, err := WireFor(&app.Container{}, nil, nil, a, nil)
	require.NoError(t, err)
	require.NotNil(t, ctx)
	require.Empty(t, modules)
	require.False(t, called, "WireFor 不得调用 Extension")
}

// TestProbeAndResolveDoNotInvokeExtension 只有 Run 调用 Extension；探针（ProbeAssembly/
// ProbeAssemblyAt）与 Resolve 都不得触发扩展钩子。
func TestProbeAndResolveDoNotInvokeExtension(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	t.Chdir(root) // configs/ 相对仓库根

	called := false
	a := Assembly{
		Name: "probe-no-extension",
		Extension: func(*Context) error {
			called = true
			return errors.New("extension must not run during probe/resolve")
		},
	}

	_, err = Resolve(a, nil)
	require.NoError(t, err)
	require.False(t, called, "Resolve 不得调用 Extension")

	_, err = ProbeAssembly(a, nil)
	require.NoError(t, err)
	require.False(t, called, "ProbeAssembly 不得调用 Extension")

	_, err = ProbeAssemblyAt(root, a, nil)
	require.NoError(t, err)
	require.False(t, called, "ProbeAssemblyAt 不得调用 Extension")
}
