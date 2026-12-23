package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// checkMountNone enforces the truthfulness gate between MountNone declarations and
// HTTP route registration: a route-less capability must not implement RegisterHTTP.
func checkMountNone(root string, names []string) error {
	modulePath, err := readModulePath(root)
	if err != nil {
		return err
	}
	contractPath := modulePath + "/internal/contract"
	for _, name := range names {
		dir := filepath.Join(root, "internal", "capabilities", name)
		declaresNone, registerHTTP, registerAt, err := scanMountNone(dir, contractPath)
		if err != nil {
			return fmt.Errorf("capability %q: %w", name, err)
		}
		if declaresNone && registerHTTP {
			return fmt.Errorf(
				"capability %q declares MountNone but implements RegisterHTTP at %s: MountNone capabilities must not implement RegisterHTTP",
				name, registerAt)
		}
	}
	return nil
}

func scanMountNone(dir, contractPath string) (declaresNone, registerHTTP bool, registerAt string, err error) {
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		file, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseErr != nil {
			return fmt.Errorf("parse %s: %w", path, parseErr)
		}
		imports := importAliases(file)
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, spec := range d.Specs {
					v, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for _, id := range v.Names {
						if id.Name != "Descriptor" || len(v.Values) == 0 {
							continue
						}
						if descriptorMountNone(v.Values[0], imports, contractPath) {
							declaresNone = true
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv == nil || d.Name == nil || d.Name.Name != "RegisterHTTP" {
					continue
				}
				registerHTTP = true
				if registerAt == "" {
					registerAt = path
				}
			}
		}
		return nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return false, false, "", nil
		}
		return false, false, "", err
	}
	return declaresNone, registerHTTP, registerAt, nil
}

func importAliases(file *ast.File) map[string]string {
	out := make(map[string]string, len(file.Imports))
	for _, imp := range file.Imports {
		pkgPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		alias := filepath.Base(pkgPath)
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		out[alias] = pkgPath
	}
	return out
}

func descriptorMountNone(expr ast.Expr, imports map[string]string, contractPath string) bool {
	if unary, ok := expr.(*ast.UnaryExpr); ok {
		expr = unary.X
	}
	lit, ok := expr.(*ast.CompositeLit)
	if !ok {
		return false
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "Mount" {
			continue
		}
		switch value := kv.Value.(type) {
		case *ast.SelectorExpr:
			id, ok := value.X.(*ast.Ident)
			return ok && value.Sel.Name == "MountNone" && imports[id.Name] == contractPath
		case *ast.BasicLit:
			if value.Kind == token.STRING {
				text, err := strconv.Unquote(value.Value)
				return err == nil && text == "none"
			}
		}
		return false
	}
	return false
}
