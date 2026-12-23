package scaffold

import (
	"bytes"
	"encoding/json"
	"testing"

	"jimu/tools/generator"
	"jimu/tools/generator/manifest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCrossMinorUpgradeWarning(t *testing.T) {
	cases := []struct {
		name string
		from string
		to   string
		want bool
	}{
		{"cross minor", "v0.12.3", "v0.13.1", true},
		{"same minor patch", "v0.13.0", "v0.13.1", false},
		{"identical", "v0.13.1", "v0.13.1", false},
		{"cross major", "v1.2.0", "v2.0.0", true},
		{"missing patch", "v0.12", "v0.13", true},
		{"dev target", "v0.12.0", "dev", false},
		{"empty target", "v0.12.0", "", false},
		{"empty source", "", "v0.13.1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, crossMinorUpgradeWarning(tc.from, tc.to) != "")
		})
	}
}

func upgradeResultForVersions(from, to string) *generator.UpgradeResult {
	return &generator.UpgradeResult{
		Previous: manifest.Document{Framework: manifest.Framework{Version: from}},
		Target: manifest.Document{
			Framework:   manifest.Framework{Version: to},
			Composition: &manifest.Composition{Support: "certified"},
		},
	}
}

func TestUpgradeReportPrintsCrossMinorWarning(t *testing.T) {
	var out bytes.Buffer
	printUpgradeReport(&out, "check", upgradeResultForVersions("v0.12.3", "v0.13.1"), false)
	assert.Contains(t, out.String(), "cross-minor upgrade is not supported before v1.0.0")
}

func TestUpgradeReportOmitsWarningWithinSameMinor(t *testing.T) {
	var out bytes.Buffer
	printUpgradeReport(&out, "check", upgradeResultForVersions("v0.13.0", "v0.13.1"), false)
	assert.NotContains(t, out.String(), "cross-minor")
}

func TestUpgradeJSONIncludesCrossMinorWarning(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, printUpgradeJSON(&out, "check", upgradeResultForVersions("v0.12.3", "v0.13.1")))

	var document struct {
		Warnings []string `json:"warnings"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &document))
	require.Len(t, document.Warnings, 1)
	assert.Contains(t, document.Warnings[0], "cross-minor")
}

func TestUpgradeJSONOmitsWarningsWithinSameMinor(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, printUpgradeJSON(&out, "check", upgradeResultForVersions("v0.13.0", "v0.13.1")))

	var document map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(out.Bytes(), &document))
	_, present := document["warnings"]
	assert.False(t, present)
}
