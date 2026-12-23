// Package profilemeta exposes profile definitions without importing runtime
// capability implementations or assembly wiring.
package profilemeta

import (
	"fmt"
	"strings"

	capmeta "jimu/internal/capmeta"
)

type Profile = capmeta.Profile
type Capability = capmeta.ProfileCapability

var names = []string{"full", "minimal"}

// Names returns all profile names in fixed order.
func Names() []string { return append([]string(nil), names...) }

// All returns profile name → metadata profile.
func All() map[string]Profile { return capmeta.AllProfiles() }

// Lookup returns the metadata profile by name.
func Lookup(name string) (Profile, error) {
	if profile, ok := capmeta.ProfileLookup(name); ok {
		return profile, nil
	}
	return Profile{}, fmt.Errorf("unknown profile %q (available: %s)", name, strings.Join(names, ", "))
}
