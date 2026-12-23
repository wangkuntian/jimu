// Package activemeta is the metadata-only active profile selection point.
// tools/profileoverlay replaces assembly.go for non-full builds.
package activemeta

import profilemeta "jimu/internal/profiles/meta"

// Profile returns the metadata profile selected for this build.
func Profile() profilemeta.Profile {
	profile, _ := profilemeta.Lookup("full")
	return profile
}
