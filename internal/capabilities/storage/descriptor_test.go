package storage

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"jimu/internal/contract"
)

func driverSpecsFor(name string) []contract.BaseService {
	for _, spec := range Descriptor.DriverSpecs {
		if spec.Name == name {
			return spec.BaseServices
		}
	}
	return nil
}

func TestStorageS3DriverRequiresBaseServiceS3(t *testing.T) {
	if slices.Contains(Descriptor.Drivers, "s3") {
		require.Contains(t, driverSpecsFor("s3"), contract.BaseServiceS3)
	} else {
		require.Empty(t, driverSpecsFor("s3"))
	}
	if slices.Contains(Descriptor.Drivers, "local") {
		require.NotContains(t, driverSpecsFor("local"), contract.BaseServiceS3)
	}
}
