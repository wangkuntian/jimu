package app

import (
	"testing"

	"jimu/internal/contract"

	"github.com/stretchr/testify/require"
)

func TestRequiredRuntimeServicesIncludesSelectedDriver(t *testing.T) {
	caps := []contract.Descriptor{{
		Name:         "auth",
		BaseServices: []contract.BaseService{contract.BaseServiceDatabase},
		Drivers:      []string{"redis", "memory"},
		DriverSpecs: []contract.DriverSpec{
			{Name: "redis", BaseServices: []contract.BaseService{contract.BaseServiceRedis}},
			{Name: "memory"},
		},
	}}

	withRedis := requiredBaseServices(caps, map[string][]string{"auth": {"redis"}}, nil)
	require.True(t, withRedis[contract.BaseServiceDatabase])
	require.True(t, withRedis[contract.BaseServiceRedis])

	withMemory := requiredBaseServices(caps, map[string][]string{"auth": {"memory"}}, nil)
	require.True(t, withMemory[contract.BaseServiceDatabase])
	require.False(t, withMemory[contract.BaseServiceRedis])

	baseOnly := requiredBaseServices(nil, nil, []contract.BaseService{contract.BaseServiceKafka})
	require.True(t, baseOnly[contract.BaseServiceKafka])
	require.False(t, baseOnly[contract.BaseServiceDatabase])
}

func TestRequiredBaseServicesUnionsAssemblyBaseServices(t *testing.T) {
	required := requiredBaseServices(nil, nil, []contract.BaseService{contract.BaseServiceKafka})
	require.True(t, required[contract.BaseServiceKafka])
	require.Len(t, required, 1)
}
