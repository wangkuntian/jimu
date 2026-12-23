package capmeta

import (
	"fmt"
	"slices"

	contract "jimu/internal/contract/metadata"
)

// ProfileCapability is the metadata-only view of one capability in a profile.
type ProfileCapability struct {
	Descriptor contract.Descriptor
	Drivers    []string
	Ungated    bool
}

// Profile is the metadata-only profile declaration used by CLI/generator tools.
type Profile struct {
	Name         string
	Capabilities []ProfileCapability
	BaseServices []contract.BaseService
}

type profileCapabilitySpec struct {
	Name    string
	Drivers []string
	Ungated bool
}

type profileSpec struct {
	Name         string
	Capabilities []profileCapabilitySpec
	BaseServices []contract.BaseService
}

// RouteCount returns the metadata-projected route contribution of name given
// the capabilities already assembled before it.
func RouteCount(name string, seen map[string]bool) int {
	for _, provider := range routeRequires[name] {
		if !seen[provider] {
			return 0
		}
	}
	return routeCounts[name]
}

// NewFS builds a read-only filesystem from generated migration contents.
func NewFS(files map[string]string) MapFS { return MapFS(files) }

// CatalogAll returns the 18 catalog capability descriptors in catalog order.
func CatalogAll() []contract.Descriptor {
	return CloneDescriptors(catalogDescriptors)
}

// NonCatalogAll returns the non-catalog (Ungated) descriptors in full profile order.
func NonCatalogAll() []contract.Descriptor {
	return CloneDescriptors(nonCatalogDescriptors)
}

// AllDescriptors returns catalog descriptors followed by non-catalog descriptors.
func AllDescriptors() []contract.Descriptor {
	out := make([]contract.Descriptor, 0, len(catalogDescriptors)+len(nonCatalogDescriptors))
	out = append(out, CloneDescriptors(catalogDescriptors)...)
	out = append(out, CloneDescriptors(nonCatalogDescriptors)...)
	return out
}

// DescriptorByName returns a deep copy of the metadata descriptor.
func DescriptorByName(name string) (contract.Descriptor, bool) {
	for _, descriptor := range catalogDescriptors {
		if descriptor.Name == name {
			return CloneDescriptor(descriptor), true
		}
	}
	for _, descriptor := range nonCatalogDescriptors {
		if descriptor.Name == name {
			return CloneDescriptor(descriptor), true
		}
	}
	return contract.Descriptor{}, false
}

// ProfileNames returns profile names in fixed order.
func ProfileNames() []string { return []string{"full", "minimal"} }

// ProfileLookup returns a metadata-only profile by name.
func ProfileLookup(name string) (Profile, bool) {
	spec, ok := profileSpecs[name]
	if !ok {
		return Profile{}, false
	}
	profile := Profile{
		Name:         spec.Name,
		BaseServices: slices.Clone(spec.BaseServices),
		Capabilities: make([]ProfileCapability, 0, len(spec.Capabilities)),
	}
	for _, item := range spec.Capabilities {
		descriptor, ok := DescriptorByName(item.Name)
		if !ok {
			panic(fmt.Sprintf("capmeta: profile %q references unknown capability %q", name, item.Name))
		}
		profile.Capabilities = append(profile.Capabilities, ProfileCapability{
			Descriptor: descriptor,
			Drivers:    slices.Clone(item.Drivers),
			Ungated:    item.Ungated,
		})
	}
	return profile, true
}

// AllProfiles returns every metadata-only profile in fixed order.
func AllProfiles() map[string]Profile {
	out := make(map[string]Profile, len(profileSpecs))
	for _, name := range ProfileNames() {
		profile, _ := ProfileLookup(name)
		out[name] = profile
	}
	return out
}

// CloneDescriptor deep-copies the slice fields of a descriptor.
func CloneDescriptor(d contract.Descriptor) contract.Descriptor {
	d.Requires = slices.Clone(d.Requires)
	d.SoftRequires = slices.Clone(d.SoftRequires)
	d.Drivers = slices.Clone(d.Drivers)
	d.Conflicts = slices.Clone(d.Conflicts)
	d.Provides = slices.Clone(d.Provides)
	d.Consumes = slices.Clone(d.Consumes)
	d.DriverSpecs = slices.Clone(d.DriverSpecs)
	for i := range d.DriverSpecs {
		d.DriverSpecs[i].BaseServices = slices.Clone(d.DriverSpecs[i].BaseServices)
	}
	d.Owns = slices.Clone(d.Owns)
	d.MigrationSchemaDeps = slices.Clone(d.MigrationSchemaDeps)
	d.BaseServices = slices.Clone(d.BaseServices)
	d.Permissions = slices.Clone(d.Permissions)
	d.Configs = slices.Clone(d.Configs)
	d.Assets = slices.Clone(d.Assets)
	return d
}

// CloneDescriptors deep-copies a descriptor slice.
func CloneDescriptors(in []contract.Descriptor) []contract.Descriptor {
	out := make([]contract.Descriptor, len(in))
	for i, descriptor := range in {
		out[i] = CloneDescriptor(descriptor)
	}
	return out
}
