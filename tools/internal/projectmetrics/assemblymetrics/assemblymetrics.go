// Package assemblymetrics contains the runtime-probing metrics helpers.
// It is separated from projectmetrics so CLI/generator binaries only link the
// metadata-only source metrics and never capability runtime implementations.
package assemblymetrics

import (
	"fmt"

	"jimu/internal/assembly"
	catalog "jimu/internal/catalogmeta"
	contract "jimu/internal/contract"
	"jimu/tools/internal/projectmetrics"

	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.ReleaseMode) }

// Of measures a runtime assembly and reports routes/migrations/tables.
func Of(root, modulePath string, asm assembly.Assembly, overlay map[string][]byte) (projectmetrics.Metrics, error) {
	res, err := assembly.ProbeAssemblyAt(root, asm, nil)
	if err != nil {
		return projectmetrics.Metrics{}, fmt.Errorf("probe %s: %w", asm.Name, err)
	}
	declared := make(map[string]bool, len(res.Capabilities))
	for _, name := range res.Capabilities {
		declared[name] = true
	}
	migDescs := catalog.MigrationSet(declared)
	migrations, err := projectmetrics.MigrationCount(migDescs)
	if err != nil {
		return projectmetrics.Metrics{}, fmt.Errorf("count migrations of %s: %w", asm.Name, err)
	}
	files, lines, heavy, err := projectmetrics.ClosureSize(root, modulePath, overlay)
	if err != nil {
		return projectmetrics.Metrics{}, fmt.Errorf("measure closure of %s: %w", asm.Name, err)
	}
	return projectmetrics.Metrics{
		Profile:      asm.Name,
		Routes:       RouteCount(res.Modules),
		Migrations:   migrations,
		Tables:       projectmetrics.TableCount(migDescs),
		Files:        files,
		Lines:        lines,
		HeavyDeps:    heavy,
		Capabilities: res.Capabilities,
	}, nil
}

// RouteCount registers modules into a bare gin engine and counts routes.
func RouteCount(modules []contract.Module) int {
	r := gin.New()
	for _, m := range modules {
		m.RegisterHTTP(r)
	}
	return len(r.Routes())
}
