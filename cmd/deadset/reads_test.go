package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// unlimited is each function that reads a whole file or stream whatever its
// size, by package name.
var unlimited = map[string][]string{"os": {"ReadFile"}, "fs": {"ReadFile"}, "io": {"ReadAll"}}

// ownFiles are the sources that read only files the build embeds or the
// kernel writes, whose sizes the target has no part in.
var ownFiles = []string{
	"internal/contract/contract.go",
	"internal/document/schema.go",
	"internal/frontends/golang/memory/cgroup.go",
}

// Every read of a file the target holds has a limit, so none fills the memory.
func TestNoReadOfTheTargetIsUnlimited(t *testing.T) {
	t.Parallel()

	repository := filepath.Join("..", "..")
	fset := token.NewFileSet()
	checked := 0
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(repository, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repository, path)
			if err != nil {
				return err
			}
			if d.IsDir() {
				if slices.Contains([]string{"testdata", "testsupport", "npm", "corpus", "protocorpus"}, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || slices.Contains(ownFiles, filepath.ToSlash(rel)) {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			checked++
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if ok && readsAll(call) {
					t.Errorf("%s reads a file whatever its size, want a read with a limit", fset.Position(call.Pos()))
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", top, err)
		}
	}
	if checked < 100 {
		t.Errorf("checked %d sources, want the whole program", checked)
	}
}

// readsAll reports a call of an [unlimited] function, but for one over an
// [io.LimitReader], and of any method ReadFile, such as an [os.Root]'s, but for
// the files the build embeds as an FS.
func readsAll(call *ast.CallExpr) bool {
	pkg, name := called(call)
	if name == "ReadFile" && pkg != "exhaust" && pkg != "FS" {
		return true
	}
	if !slices.Contains(unlimited[pkg], name) {
		return false
	}
	if inner, ok := call.Args[0].(*ast.CallExpr); ok {
		if pkg, name := called(inner); pkg == "io" && name == "LimitReader" {
			return false
		}
	}
	return true
}

// called is the function a call names and the last name before it.
func called(call *ast.CallExpr) (pkg, name string) {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return "", ""
	}
	switch of := selector.X.(type) {
	case *ast.Ident:
		pkg = of.Name
	case *ast.SelectorExpr:
		pkg = of.Sel.Name
	}
	return pkg, selector.Sel.Name
}
