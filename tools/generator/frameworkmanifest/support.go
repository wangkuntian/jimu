package frameworkmanifest

import (
	"slices"

	"jimu/tools/generator/manifest"
)

// supportKey is the canonical identity used to match a resolved selection
// against the official support registry. Generation options are deliberately
// not part of the key.
type supportKey struct {
	Capabilities []string
	Drivers      map[string][]string
	BaseServices []string
	DBDialect    string
}

type supportEntry struct {
	key      supportKey
	support  string
	template string
}

func normalizeSupportKey(key supportKey) supportKey {
	normalized := supportKey{
		Capabilities: uniqueSortedStrings(key.Capabilities),
		Drivers:      map[string][]string{},
		BaseServices: uniqueSortedStrings(key.BaseServices),
		DBDialect:    key.DBDialect,
	}
	if normalized.DBDialect == "" {
		normalized.DBDialect = "mysql"
	}
	for name, drivers := range key.Drivers {
		values := uniqueSortedStrings(drivers)
		if len(values) == 0 {
			continue
		}
		normalized.Drivers[name] = values
	}
	return normalized
}

func uniqueSortedStrings(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return slices.Compact(out)
}

func supportKeysEqual(a, b supportKey) bool {
	a = normalizeSupportKey(a)
	b = normalizeSupportKey(b)
	if !slices.Equal(a.Capabilities, b.Capabilities) ||
		!slices.Equal(a.BaseServices, b.BaseServices) ||
		a.DBDialect != b.DBDialect ||
		len(a.Drivers) != len(b.Drivers) {
		return false
	}
	for name, drivers := range a.Drivers {
		if !slices.Equal(drivers, b.Drivers[name]) {
			return false
		}
	}
	return true
}

// officialSupportEntries derives the certified/validated registry from the
// official presets and the capability descriptors, so it cannot drift from
// preset expansion. Effective base services follow the same derivation as the
// generator (selectionBaseServices).
func officialSupportEntries() []supportEntry {
	entries := make([]supportEntry, 0, len(presetOrder))
	for _, name := range presetOrder {
		preset, err := LookupPreset(name)
		if err != nil {
			continue
		}
		entries = append(entries, supportEntry{
			key:      supportKeyForPreset(preset),
			support:  preset.Support,
			template: preset.Name,
		})
	}
	return entries
}

func supportKeyForPreset(preset Preset) supportKey {
	drivers := cloneDrivers(preset.Drivers)
	if slices.Contains(preset.Capabilities, "search") {
		// Matches applyDBDriverToSearch with the default database dialect.
		drivers["search"] = []string{"mysql"}
	}
	base := map[string]bool{}
	all, _ := allDescriptors()
	byName := descriptorByName(all)
	for _, name := range preset.Capabilities {
		descriptor, ok := byName[name]
		if !ok {
			continue
		}
		for _, service := range descriptorBaseServices(descriptor, drivers[name]) {
			base[string(service)] = true
		}
	}
	services := make([]string, 0, len(base))
	for service := range base {
		services = append(services, service)
	}
	return normalizeSupportKey(supportKey{
		Capabilities: preset.Capabilities,
		Drivers:      drivers,
		BaseServices: services,
		DBDialect:    "mysql",
	})
}

// MatchSupport matches a resolved support key against the official registry.
// Official entries keep their legacy selection support levels (official,
// validated); anything else is experimental with no template identity.
func MatchSupport(key supportKey) (support string, template, templateVersion string) {
	for _, entry := range officialSupportEntries() {
		if supportKeysEqual(key, entry.key) {
			return entry.support, entry.template, manifest.TemplateContractVersion
		}
	}
	return "experimental", "", ""
}

func supportKeyForSelection(sel selection) supportKey {
	services := selectionBaseServices(sel)
	names := make([]string, 0, len(services))
	for service := range services {
		names = append(names, string(service))
	}
	return normalizeSupportKey(supportKey{
		Capabilities: sel.declared,
		Drivers:      sel.drivers,
		BaseServices: names,
		DBDialect:    sel.dbDriver,
	})
}

// applySupportMatch resolves the support level and official template identity
// from the final effective selection.
func applySupportMatch(sel *selection) {
	sel.support, sel.template, _ = MatchSupport(supportKeyForSelection(*sel))
}
