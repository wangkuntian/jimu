package profileoverlay

import (
	"slices"

	contract "jimu/internal/contract/metadata"
	"jimu/internal/profiles/registry"
)

// baseServiceBuildTags 把「未启用的基础服务」映射为内核空实现所用的 build tag。
// 与 internal/app、internal/assembly 的 *_empty.go 变体、以及生成器
// frameworkmanifest 的 tag 重写保持同一组约定。
var baseServiceBuildTags = map[contract.BaseService]string{
	contract.BaseServiceDatabase: "jimu_nodb",
	contract.BaseServiceRedis:    "jimu_noredis",
	contract.BaseServiceKafka:    "jimu_nokafka",
	contract.BaseServiceRabbitMQ: "jimu_norabbitmq",
	contract.BaseServiceS3:       "jimu_nos3",
}

// BuildTags 返回构建某个形态（profile）时需要附加的 build tags（按名排序，空表示无附加）。
//
// 形态的有效基础服务 = Assembly.BaseServices ∪ 各能力的 BaseServices ∪ 该能力当前选中驱动的
// BaseServices（与 app.requiredBaseServices 同一并集口径）；未启用的基础服务对应内核空实现
// 的 tag。root 多形态构建与 composereport 度量都把它传给 `go build -tags` / packages.Load，
// 使 minimal 等裁剪形态不编进 kafka/rabbitmq/s3 客户端与重型依赖；full 不产生附加 tag。
func BuildTags(profile string) ([]string, error) {
	asm, err := registry.Lookup(profile)
	if err != nil {
		return nil, err
	}
	required := map[contract.BaseService]bool{}
	for _, svc := range asm.BaseServices {
		required[svc] = true
	}
	for _, capability := range asm.Capabilities {
		d := capability.Descriptor
		for _, svc := range d.BaseServices {
			required[svc] = true
		}
		for _, spec := range d.DriverSpecs {
			if !slices.Contains(capability.Drivers, spec.Name) {
				continue
			}
			for _, svc := range spec.BaseServices {
				required[svc] = true
			}
		}
	}
	var tags []string
	for svc, tag := range baseServiceBuildTags {
		if !required[svc] {
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	return tags, nil
}
