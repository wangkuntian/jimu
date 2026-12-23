//go:build !release

package jimuassets

import "io/fs"

// TemplateBundle is the source set used by development and test builds.
// Without the release build tag it reads the checkout directly, so no archive
// needs to exist at compile time. Cross-module go:embed is not possible after
// the tools module split; release builds embed a generated archive instead.
var TemplateBundle fs.FS = devBundle()
