package exhaust

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// unrecorded is each call that reads a file or a directory without recording a
// refusal, by the import path of its package; exhaust wraps each of them.
var unrecorded = map[string][]string{
	"os":            {"ReadFile", "ReadDir", "Stat", "Lstat", "Open", "OpenFile"},
	"path/filepath": {"Glob", "Walk", "WalkDir", "EvalSymlinks"},
	"go/parser":     {"ParseDir"},
	"go/build":      {"Import", "ImportDir"},
}

// Every read of a target file in the Go front end goes through this package, so a
// refusal of the machine ends the run wherever it meets a read. The packages that
// read no target, testsupport and memory, are left out, and so is every test.
func TestEveryReadOfTheTargetGoesThroughExhaust(t *testing.T) {
	t.Parallel()
	frontEnd, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	fset := token.NewFileSet()
	err = filepath.WalkDir(frontEnd, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "exhaust", "testsupport", "memory", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, at := range directReads(f) {
			t.Errorf("%s: %s, want it read through exhaust", fset.Position(at.pos), at.what)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", frontEnd, err)
	}
}

// directRead is one read directReads found.
type directRead struct {
	what string
	pos  token.Pos
}

// directReads is every read in f that bypasses exhaust: a call [unrecorded]
// lists, a parser.ParseFile given no source, which reads the file itself, and a
// function building a go/build context that sets no OpenFile, whose MatchFile
// then opens the file with os.Open.
func directReads(f *ast.File) []directRead {
	imported := make(map[string]string)
	for _, spec := range f.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		name := path[strings.LastIndex(path, "/")+1:]
		if spec.Name != nil {
			name = spec.Name.Name
		}
		imported[name] = path
	}
	pkgFunc := func(e ast.Expr) (string, string) {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return "", ""
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			return "", ""
		}
		return imported[x.Name], sel.Sel.Name
	}
	var found []directRead
	for _, decl := range f.Decls {
		var buildsContext, setsOpenFile bool
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				path, name := pkgFunc(n.Fun)
				for _, read := range unrecorded[path] {
					if name == read {
						found = append(found, directRead{path + "." + name, n.Pos()})
					}
				}
				if path == "go/parser" && name == "ParseFile" && len(n.Args) > 2 {
					if src, ok := n.Args[2].(*ast.Ident); ok && src.Name == "nil" {
						found = append(found, directRead{"parser.ParseFile with no source", n.Pos()})
					}
				}
			case *ast.SelectorExpr:
				if path, name := pkgFunc(n); path == "go/build" && name == "Default" {
					buildsContext = true
				}
			case *ast.CompositeLit:
				if path, name := pkgFunc(n.Type); path == "go/build" && name == "Context" {
					buildsContext = true
					setsOpenFile = setsOpenFile || slices.ContainsFunc(n.Elts, func(e ast.Expr) bool {
						kv, ok := e.(*ast.KeyValueExpr)
						return ok && isOpenFile(kv.Key)
					})
				}
			case *ast.AssignStmt:
				setsOpenFile = setsOpenFile || slices.ContainsFunc(n.Lhs, isOpenFile)
			}
			return true
		})
		if buildsContext && !setsOpenFile {
			found = append(found, directRead{"a go/build context with no OpenFile", decl.Pos()})
		}
	}
	return found
}

// isOpenFile reports whether e names a field OpenFile.
func isOpenFile(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name == "OpenFile"
	case *ast.SelectorExpr:
		return e.Sel.Name == "OpenFile"
	}
	return false
}
