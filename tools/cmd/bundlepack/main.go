package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	jimuassets "jimu/tools/internal/templatebundle"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("bundlepack", flag.ContinueOnError)
	root := flags.String("root", "", "template bundle checkout root (default: resolve jimu module root)")
	output := flags.String("output", "", "output archive path (default: <root>/"+jimuassets.ArchiveRelPath+")")
	check := flags.Bool("check", false, "verify the existing archive matches a fresh deterministic pack without writing")
	if err := flags.Parse(args); err != nil {
		return err
	}

	rootPath := *root
	if rootPath == "" {
		resolved, ok := jimuassets.RepoRoot()
		if !ok {
			return fmt.Errorf("resolve jimu repository root: run from the repository checkout or pass --root")
		}
		rootPath = resolved
	}
	absRoot, err := filepath.Abs(rootPath)
	if err != nil {
		return fmt.Errorf("resolve template bundle root: %w", err)
	}

	archivePath := *output
	if archivePath == "" {
		archivePath = filepath.Join(absRoot, filepath.FromSlash(jimuassets.ArchiveRelPath))
	} else {
		archivePath, err = filepath.Abs(archivePath)
		if err != nil {
			return fmt.Errorf("resolve template bundle archive path: %w", err)
		}
	}

	if *check {
		existing, err := os.ReadFile(archivePath)
		if err != nil {
			return fmt.Errorf("read template bundle archive %s: %w", archivePath, err)
		}
		expected, err := jimuassets.BuildArchive(absRoot)
		if err != nil {
			return err
		}
		if !bytes.Equal(existing, expected) {
			return fmt.Errorf("template bundle archive %s is stale; run make bundle-pack", archivePath)
		}
		return nil
	}

	if err := jimuassets.Pack(absRoot, archivePath); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(os.Stdout, archivePath)
	return nil
}
