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

// unrecorded is each function that reads a file or a directory without
// recording a refusal, by the import path of its package; exhaust wraps each of
// them.
var unrecorded = map[string][]string{
	"os":                              {"ReadFile", "ReadDir", "Stat", "Lstat", "Readlink", "Open", "OpenFile", "OpenRoot", "OpenInRoot", "DirFS"},
	"io/fs":                           {"ReadFile", "ReadDir", "WalkDir", "Glob", "Stat", "Lstat", "ReadLink", "Sub"},
	"path/filepath":                   {"Glob", "Walk", "WalkDir", "EvalSymlinks"},
	"go/parser":                       {"ParseDir"},
	"go/build":                        {"Import", "ImportDir"},
	"github.com/cplieger/go/filesafe": {"ReadBounded", "ReadBoundedFile", "ReadBoundedInRoot", "OpenRegularInRoot", "OpenRegularNoFollow", "OpenRegularInRootNoFollow", "WalkDirInRoot"},
}

// Every read of a target file in the Go front end goes through this package, so a
// refusal of the machine ends the run wherever it meets a read. The packages that
// read no target, testsupport and memory, are left out, and so is every test.
func TestEveryReadOfTheTargetGoesThroughExhaust(t *testing.T) {
	t.Parallel()
	frontEnd, err := filepath.Abs(filepath.Join("..", "frontends", "golang"))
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
			case "testsupport", "memory", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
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

// directReads is every read in f that bypasses exhaust: a function [unrecorded]
// lists, called or taken as a value; a parser.ParseFile whose source is not
// visibly a []byte or a string, which reads the file itself where the source is a
// nil interface; an OpenFile set to anything but exhaust.OpenFile or a function
// literal, whose body this check reads; and a function building a go/build
// context that sets no OpenFile, whose MatchFile then opens the file with os.Open.
// f is parsed with object resolution, which tells a package name from a local.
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
		if !ok || x.Obj != nil {
			return "", ""
		}
		return imported[x.Name], sel.Sel.Name
	}
	isContext := func(e ast.Expr) bool {
		path, name := pkgFunc(e)
		return path == "go/build" && name == "Context"
	}
	recordingOpen := func(e ast.Expr) bool {
		if _, ok := e.(*ast.FuncLit); ok {
			return true
		}
		path, name := pkgFunc(e)
		return strings.HasSuffix(path, "/internal/exhaust") && name == "OpenFile"
	}
	var found []directRead
	for _, decl := range f.Decls {
		var buildsContext, setsOpenFile bool
		setOpenFile := func(value ast.Expr, at token.Pos) {
			if recordingOpen(value) {
				setsOpenFile = true
				return
			}
			found = append(found, directRead{"an OpenFile that is not exhaust.OpenFile", at})
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				path, name := pkgFunc(n)
				if slices.Contains(unrecorded[path], name) {
					found = append(found, directRead{path + "." + name, n.Pos()})
				}
				if path == "go/build" && name == "Default" {
					buildsContext = true
				}
			case *ast.CallExpr:
				if path, name := pkgFunc(n.Fun); path == "go/parser" && name == "ParseFile" && len(n.Args) > 2 && !visibleSource(n.Args[2]) {
					found = append(found, directRead{"parser.ParseFile given a source that may be nil", n.Pos()})
				}
				if fn, ok := n.Fun.(*ast.Ident); ok && fn.Name == "new" && fn.Obj == nil && len(n.Args) == 1 && isContext(n.Args[0]) {
					buildsContext = true
				}
			case *ast.ValueSpec:
				buildsContext = buildsContext || isContext(n.Type)
			case *ast.CompositeLit:
				if isContext(n.Type) {
					buildsContext = true
					for _, e := range n.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok && isOpenFile(kv.Key) {
							setOpenFile(kv.Value, kv.Pos())
						}
					}
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if isOpenFile(lhs) && len(n.Rhs) == len(n.Lhs) {
						setOpenFile(n.Rhs[i], lhs.Pos())
					}
				}
			}
			return true
		})
		if buildsContext && !setsOpenFile {
			found = append(found, directRead{"a go/build context with no OpenFile", decl.Pos()})
		}
	}
	return found
}

// visibleSource reports whether src, the source handed parser.ParseFile, is
// visibly a []byte or a string, which ParseFile parses without reading the file:
// a literal, a conversion, or a name declared with that type.
func visibleSource(src ast.Expr) bool {
	switch src := src.(type) {
	case *ast.BasicLit:
		return true
	case *ast.CallExpr:
		return isByteOrString(src.Fun)
	case *ast.Ident:
		if src.Obj == nil {
			return false
		}
		switch decl := src.Obj.Decl.(type) {
		case *ast.Field:
			return isByteOrString(decl.Type)
		case *ast.ValueSpec:
			return isByteOrString(decl.Type)
		}
	}
	return false
}

// isByteOrString reports whether t spells []byte or string.
func isByteOrString(t ast.Expr) bool {
	switch t := t.(type) {
	case *ast.ArrayType:
		elt, ok := t.Elt.(*ast.Ident)
		return t.Len == nil && ok && elt.Name == "byte"
	case *ast.Ident:
		return t.Name == "string"
	}
	return false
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
