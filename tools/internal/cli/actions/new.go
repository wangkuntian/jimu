package actions

import (
	"context"
	"errors"

	"jimu/tools/generator"
	"jimu/tools/generator/manifest"
)

// ErrSelectorConflict reports --preset and its hidden --profile alias disagreeing.
var ErrSelectorConflict = errors.New("--preset and --profile must not disagree")

// NewInput is the shared input for direct and TUI scaffolding.
type NewInput struct {
	Dir, Module, Preset, Profile, With, Shape, DBDriver string
	Services                                            string
	Tests, Tools, Deploy, CLIUI, Runtime                string
	NoTidy, DryRun, Force, Report                       bool
	SourceRoot                                          string
	Framework                                           *manifest.Framework
}

// RunNew validates selectors and delegates to the generator.
func RunNew(ctx context.Context, in NewInput) (*generator.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ValidateNew(in); err != nil {
		return nil, err
	}
	preset := in.Preset
	if preset == "" {
		preset = in.Profile
	}
	return generator.NewProject(generator.NewOptions{
		Dir:        in.Dir,
		Preset:     preset,
		With:       in.With,
		Services:   in.Services,
		Shape:      in.Shape,
		Module:     in.Module,
		DBDriver:   in.DBDriver,
		Tests:      in.Tests,
		Tools:      in.Tools,
		Deploy:     in.Deploy,
		CLIUI:      in.CLIUI,
		Runtime:    in.Runtime,
		NoTidy:     in.NoTidy,
		DryRun:     in.DryRun,
		Force:      in.Force,
		Report:     in.Report,
		SourceRoot: in.SourceRoot,
		Framework:  in.Framework,
	})
}

// ValidateNew validates selector aliases before any generator work starts.
// Presets and --with are additive; only conflicting alias values are rejected.
func ValidateNew(in NewInput) error {
	if in.Preset != "" && in.Profile != "" && in.Preset != in.Profile {
		return ErrSelectorConflict
	}
	return nil
}
