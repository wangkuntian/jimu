package queue

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"jimu/internal/contract"
)

func driverSpecs(name string) []contract.BaseService {
	for _, spec := range Descriptor.DriverSpecs {
		if spec.Name == name {
			return spec.BaseServices
		}
	}
	return nil
}

func TestQueueDriverBaseServices(t *testing.T) {
	expected := map[string][]contract.BaseService{
		"redis":    {contract.BaseServiceRedis},
		"kafka":    {contract.BaseServiceKafka},
		"rabbitmq": {contract.BaseServiceRabbitMQ},
	}
	for driver, services := range expected {
		if slices.Contains(Descriptor.Drivers, driver) {
			require.ElementsMatch(t, services, driverSpecs(driver), "driver %s", driver)
			continue
		}
		require.Empty(t, driverSpecs(driver), "unselected driver %s must not declare specs", driver)
	}
}
