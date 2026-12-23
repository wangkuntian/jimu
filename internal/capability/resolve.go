// Package capability 承载能力**声明层**的解析算法：把能力描述符清单解析成启用集。
//
// 本包只依赖 internal/contract 与标准库 —— 不 import 任何能力包、内核包或驱动包
// （internal/assembly）—— 因此 catalog（import 全部能力）与各能力 wire.go（import
// 驱动包）都能安全地 import 它而不成环。
package capability

import (
	"fmt"
	"strings"

	contract "jimu/internal/contract/metadata"
)

// Degradation 描述一个能力**声明**的可选依赖（SoftRequires）不在已解析启用集里。
// 这是声明层的报告，不是对运行时装配的观测。
type Degradation struct {
	Capability string   `json:"capability"`
	Missing    []string `json:"missing"`
}

// validateStructure 只做与集合无关的结构校验：SoftRequires 必须自洽 ——
// 不得自引用、不得与 Requires 重叠、不得重复；Drivers 名不得为空、不得重复。
// 名字是否命中某份清单不在此处判断，因此 profile 子集（部分能力缺席）也能通过结构校验。
// Owns/Mount 与迁移的一致性不在此处，由门禁 `make check-capabilities`
// （tools/checkcapabilities）负责。
func validateStructure(caps []contract.Descriptor) error {
	for _, d := range caps {
		if err := validateDescriptor(d); err != nil {
			return err
		}
	}
	return nil
}

func validateDescriptor(d contract.Descriptor) error {
	hard := make(map[string]bool, len(d.Requires))
	for _, dep := range d.Requires {
		hard[dep] = true
	}
	seen := make(map[string]bool, len(d.SoftRequires))
	for _, dep := range d.SoftRequires {
		if dep == d.Name {
			return fmt.Errorf("capability %q soft-requires itself", d.Name)
		}
		if hard[dep] {
			return fmt.Errorf("capability %q declares %q in both Requires and SoftRequires", d.Name, dep)
		}
		if seen[dep] {
			return fmt.Errorf("capability %q duplicates soft requirement %q", d.Name, dep)
		}
		seen[dep] = true
	}
	seenDriver := make(map[string]bool, len(d.Drivers))
	for _, drv := range d.Drivers {
		if drv == "" {
			return fmt.Errorf("capability %q declares an empty driver name", d.Name)
		}
		if seenDriver[drv] {
			return fmt.Errorf("capability %q duplicates driver %q", d.Name, drv)
		}
		seenDriver[drv] = true
	}
	seenSchemaDep := make(map[string]bool, len(d.MigrationSchemaDeps))
	for _, dep := range d.MigrationSchemaDeps {
		if dep == d.Name {
			return fmt.Errorf("capability %q depends on its own migration schema", d.Name)
		}
		if seenSchemaDep[dep] {
			return fmt.Errorf("capability %q duplicates migration schema dependency %q", d.Name, dep)
		}
		seenSchemaDep[dep] = true
	}
	seenService := make(map[contract.BaseService]bool, len(d.BaseServices))
	for _, service := range d.BaseServices {
		if !validBaseService(service) {
			return fmt.Errorf("capability %q declares unknown base service %q", d.Name, service)
		}
		if seenService[service] {
			return fmt.Errorf("capability %q duplicates base service %q", d.Name, service)
		}
		seenService[service] = true
	}
	switch d.ProtectedHTTPMiddleware {
	case contract.ProtectedHTTPMiddlewareNone,
		contract.ProtectedHTTPMiddlewarePrimary,
		contract.ProtectedHTTPMiddlewareFallback:
	default:
		return fmt.Errorf("capability %q declares unknown protected middleware mode %q", d.Name, d.ProtectedHTTPMiddleware)
	}
	if err := validateConflicts(d); err != nil {
		return err
	}
	if err := validatePorts(d); err != nil {
		return err
	}
	if err := validateDriverSpecs(d); err != nil {
		return err
	}
	return nil
}

// validateConflicts 校验冲突声明自洽：非空、不自引用、不重复。
// 目标能力是否存在由 ValidateDeclarations 在拿到已知能力名后判断。
func validateConflicts(d contract.Descriptor) error {
	seen := make(map[string]bool, len(d.Conflicts))
	for _, name := range d.Conflicts {
		if name == "" {
			return fmt.Errorf("capability %q declares an empty conflict", d.Name)
		}
		if name == d.Name {
			return fmt.Errorf("capability %q conflicts with itself", d.Name)
		}
		if seen[name] {
			return fmt.Errorf("capability %q duplicates conflict %q", d.Name, name)
		}
		seen[name] = true
	}
	return nil
}

// validatePorts 校验端口声明自洽：名字非空、同一能力内不重复。
// 全局唯一提供方与必需消费者覆盖由 ValidateDeclarations 在完整清单上判断。
func validatePorts(d contract.Descriptor) error {
	provided := make(map[string]bool, len(d.Provides))
	for _, port := range d.Provides {
		if port.Name == "" {
			return fmt.Errorf("capability %q declares an empty provided port", d.Name)
		}
		if provided[port.Name] {
			return fmt.Errorf("capability %q duplicates provided port %q", d.Name, port.Name)
		}
		provided[port.Name] = true
	}
	consumed := make(map[string]bool, len(d.Consumes))
	for _, port := range d.Consumes {
		if port.Name == "" {
			return fmt.Errorf("capability %q declares an empty consumed port", d.Name)
		}
		if consumed[port.Name] {
			return fmt.Errorf("capability %q duplicates consumed port %q", d.Name, port.Name)
		}
		consumed[port.Name] = true
	}
	return nil
}

// validateDriverSpecs 校验驱动元数据：非空、不重复、必须命中 Drivers，且声明的
// 额外运行时服务合法且不重复。
func validateDriverSpecs(d contract.Descriptor) error {
	declared := make(map[string]bool, len(d.Drivers))
	for _, drv := range d.Drivers {
		declared[drv] = true
	}
	seen := make(map[string]bool, len(d.DriverSpecs))
	for _, spec := range d.DriverSpecs {
		if spec.Name == "" {
			return fmt.Errorf("capability %q declares an empty driver spec name", d.Name)
		}
		if seen[spec.Name] {
			return fmt.Errorf("capability %q duplicates driver spec %q", d.Name, spec.Name)
		}
		seen[spec.Name] = true
		if !declared[spec.Name] {
			return fmt.Errorf("capability %q declares driver spec %q outside Drivers", d.Name, spec.Name)
		}
		services := make(map[contract.BaseService]bool, len(spec.BaseServices))
		for _, service := range spec.BaseServices {
			if !validBaseService(service) {
				return fmt.Errorf("capability %q driver %q declares unknown base service %q", d.Name, spec.Name, service)
			}
			if services[service] {
				return fmt.Errorf("capability %q driver %q duplicates base service %q", d.Name, spec.Name, service)
			}
			services[service] = true
		}
	}
	return nil
}

// ValidateDeclarations 完整校验声明：结构校验 + 每个 SoftRequires 名字必须命中 known。
// 用于 catalog 对**全量清单**做错别字检查（known = 全部能力名）；软依赖的目标必须是
// 已知能力，否则是声明笔误而不是降级。
func ValidateDeclarations(caps []contract.Descriptor, known []string) error {
	if err := validateStructure(caps); err != nil {
		return err
	}
	knownSet := make(map[string]bool, len(known))
	for _, name := range known {
		knownSet[name] = true
	}
	for _, d := range caps {
		for _, dep := range d.SoftRequires {
			if !knownSet[dep] {
				return fmt.Errorf("capability %q soft-requires unknown capability %q", d.Name, dep)
			}
		}
		for _, dep := range d.MigrationSchemaDeps {
			if !knownSet[dep] {
				return fmt.Errorf("capability %q depends on unknown migration schema %q", d.Name, dep)
			}
		}
		for _, name := range d.Conflicts {
			if !knownSet[name] {
				return fmt.Errorf("capability %q conflicts with unknown capability %q", d.Name, name)
			}
		}
	}
	providers := make(map[string]string, len(caps))
	for _, d := range caps {
		for _, port := range d.Provides {
			if prev, dup := providers[port.Name]; dup {
				return fmt.Errorf("port %q is provided by both %q and %q", port.Name, prev, d.Name)
			}
			providers[port.Name] = d.Name
		}
	}
	for _, d := range caps {
		for _, port := range d.Consumes {
			if !port.Required {
				continue
			}
			if _, ok := providers[port.Name]; !ok {
				return fmt.Errorf("capability %q requires port %q but no capability provides it", d.Name, port.Name)
			}
		}
	}
	return nil
}

// Resolve 解析启用集：enabled 为空表示全部启用（向后兼容默认配置）；
// 未知能力报错；硬依赖自动补齐闭包；返回结果按清单顺序排列且为深拷贝
// （含 Requires，调用方修改不影响清单）；依赖缺失时按清单顺序报出第一个
// 违规能力，保证错误文案确定，不随 map 遍历顺序变化。
//
// 只做结构校验与**硬依赖**成员校验：缺失的软依赖必须合法（降级，不报错），
// 否则 profile 子集（如 minimal = {user, access, auth}）永远无法解析。
func Resolve(caps []contract.Descriptor, enabled []string) ([]contract.Descriptor, error) {
	if err := validateStructure(caps); err != nil {
		return nil, err
	}
	if len(enabled) == 0 {
		return deepCopy(caps), nil
	}
	byName := make(map[string]contract.Descriptor, len(caps))
	for _, d := range caps {
		byName[d.Name] = d
	}
	on := make(map[string]bool, len(enabled))
	for _, name := range enabled {
		if _, ok := byName[name]; !ok {
			return nil, fmt.Errorf("unknown capability %q, available: %s", name, strings.Join(names(caps), ", "))
		}
		on[name] = true
	}
	// 依赖闭包：反复补齐直到不再变化，保证传递依赖也被纳入。
	// 按清单顺序遍历（而非 map）以保证错误文案确定：多个依赖缺失时
	// 始终报出清单顺序里的第一个。
	for changed := true; changed; {
		changed = false
		for _, d := range caps {
			if !on[d.Name] {
				continue
			}
			for _, dep := range d.Requires {
				if _, ok := byName[dep]; !ok {
					return nil, fmt.Errorf("capability %q requires unknown capability %q", d.Name, dep)
				}
				if !on[dep] {
					on[dep] = true
					changed = true
				}
			}
		}
	}
	out := make([]contract.Descriptor, 0, len(on))
	for _, d := range caps {
		if on[d.Name] {
			out = append(out, deepCopyDescriptor(d))
		}
	}
	return out, nil
}

// Degraded 返回已解析启用集里被声明但缺失的软依赖：SoftRequires 中不在集合内的目标。
// 软依赖不会自动补齐（设计 §6.4），缺失只降级、不报错。
//
// 这是**静态的组合根声明层**报告，只比对 Descriptor 声明，不观测运行时装配。组合根
// 仍无条件注入多数依赖时本报告可能多报：声明缺失不等于该能力的可选组件没有被注入。
func Degraded(caps []contract.Descriptor) []Degradation {
	present := make(map[string]bool, len(caps))
	for _, d := range caps {
		present[d.Name] = true
	}
	out := make([]Degradation, 0, len(caps))
	for _, d := range caps {
		var missing []string
		for _, dep := range d.SoftRequires {
			if !present[dep] {
				missing = append(missing, dep)
			}
		}
		if len(missing) > 0 {
			out = append(out, Degradation{Capability: d.Name, Missing: missing})
		}
	}
	return out
}

// names 返回清单中的能力名，按清单顺序。
func names(caps []contract.Descriptor) []string {
	out := make([]string, 0, len(caps))
	for _, d := range caps {
		out = append(out, d.Name)
	}
	return out
}

// deepCopy 返回清单的深拷贝（含 Requires/SoftRequires/Drivers/Owns/Permissions/Configs），
// 调用方修改不影响原清单。
func deepCopy(caps []contract.Descriptor) []contract.Descriptor {
	out := make([]contract.Descriptor, len(caps))
	for i, d := range caps {
		out[i] = deepCopyDescriptor(d)
	}
	return out
}

func deepCopyDescriptor(d contract.Descriptor) contract.Descriptor {
	d.Requires = append([]string(nil), d.Requires...)
	d.SoftRequires = append([]string(nil), d.SoftRequires...)
	d.Drivers = append([]string(nil), d.Drivers...)
	d.Conflicts = append([]string(nil), d.Conflicts...)
	d.Provides = append([]contract.ProvidedPort(nil), d.Provides...)
	d.Consumes = append([]contract.ConsumedPort(nil), d.Consumes...)
	d.DriverSpecs = append([]contract.DriverSpec(nil), d.DriverSpecs...)
	for i := range d.DriverSpecs {
		d.DriverSpecs[i].BaseServices = append([]contract.BaseService(nil), d.DriverSpecs[i].BaseServices...)
	}
	d.Owns = append([]string(nil), d.Owns...)
	d.MigrationSchemaDeps = append([]string(nil), d.MigrationSchemaDeps...)
	d.BaseServices = append([]contract.BaseService(nil), d.BaseServices...)
	d.Permissions = append([]contract.Permission(nil), d.Permissions...)
	d.Configs = append([]contract.ConfigSpec(nil), d.Configs...)
	return d
}

func validBaseService(service contract.BaseService) bool {
	switch service {
	case contract.BaseServiceDatabase,
		contract.BaseServiceRedis,
		contract.BaseServiceKafka,
		contract.BaseServiceRabbitMQ,
		contract.BaseServiceS3:
		return true
	default:
		return false
	}
}
