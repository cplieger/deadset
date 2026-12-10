package roots

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"golang.org/x/tools/go/packages"
)

func TestCgoExportedReadsTheDirectiveOverTheFunctionItNames(t *testing.T) {
	const source = `package bridge

import "C"

//export Bridge
func Bridge() {}

//export Other
func Renamed() {}

// Documented is documented and not exported.
func Documented() {}

func Bare() {}

func Inner() {
	//export Nested
	_ = 0
}
`
	file, err := parser.ParseFile(token.NewFileSet(), "bridge.go", source, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("Setup: parse the fixture source: %v", err)
	}
	byName := make(map[string]*ast.FuncDecl)
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			byName[fn.Name.Name] = fn
		}
	}

	cases := map[string]bool{
		"Bridge":     true,
		"Renamed":    false,
		"Documented": false,
		"Bare":       false,
		"Inner":      false,
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			fn, held := byName[name]
			if !held {
				t.Fatalf("the fixture source declares no function named %s", name)
			}
			if got := cgoExported(fn); got != want {
				t.Errorf("cgoExported(%s) = %t, want %t", name, got, want)
			}
		})
	}
}

// fakePackages answers an import with a package the test type-checked itself, so
// a fixture source can name package testing without a toolchain.
type fakePackages map[string]*types.Package

func (f fakePackages) Import(path string) (*types.Package, error) {
	if pkg, held := f[path]; held {
		return pkg, nil
	}
	return nil, fmt.Errorf("fake importer: no package %q", path)
}

// typeCheck type-checks one source file as the package at path and returns it
// with the identifiers it defines and its syntax.
func typeCheck(t *testing.T, path, source string, imports fakePackages) (*types.Package, *types.Info, *ast.File) {
	t.Helper()

	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "fixture.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("Setup: parse the source of %s: %v", path, err)
	}
	info := &types.Info{Defs: make(map[*ast.Ident]types.Object)}
	pkg, err := (&types.Config{Importer: imports}).Check(path, fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatalf("Setup: type-check %s: %v", path, err)
	}
	return pkg, info, file
}

// A tree the loader accepts holds none of these shapes: the generated test main
// assigns each function to a field of its family's type, so the load refuses the
// configuration with a type error before a root set exists. The rule is pinned
// here instead, over two packages the test type-checks itself.
func TestTestSignatureNamesTheFamilysTypeOfPackageTesting(t *testing.T) {
	testingPackage, _, _ := typeCheck(t, "testing", "package testing\n\ntype T struct{}\n\ntype B struct{}\n", nil)
	_, info, file := typeCheck(t, "example.com/fixture", `package fixture

import "testing"

type T struct{}

func TestFamily(b *testing.B) {}

func TestLocalType(t *T) {}

func TestTwoParameters(t *testing.T, size int) {}

func TestResult(t *testing.T) error { return nil }

func TestValue(t testing.T) {}
`, fakePackages{"testing": testingPackage})

	byName := make(map[string]*ast.FuncDecl)
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok {
			byName[fn.Name.Name] = fn
		}
	}
	p := &packages.Package{TypesInfo: info}

	cases := []struct {
		function string
		param    string
		want     bool
	}{
		{function: "TestFamily", param: "B", want: true},
		{function: "TestFamily", param: "T"},
		{function: "TestLocalType", param: "T"},
		{function: "TestTwoParameters", param: "T"},
		{function: "TestResult", param: "T"},
		{function: "TestValue", param: "T"},
	}
	for _, test := range cases {
		t.Run(test.function+"_"+test.param, func(t *testing.T) {
			fn, held := byName[test.function]
			if !held {
				t.Fatalf("the fixture source declares no function named %s", test.function)
			}
			if got := testSignature(p, fn, test.param); got != test.want {
				t.Errorf("testSignature(%s, %s) = %t, want %t", test.function, test.param, got, test.want)
			}
		})
	}
}

func TestDeclaredRootsOnlyAFunctionNamedMainOrInit(t *testing.T) {
	const target = "example.com/app"
	d := &rootDetection{
		classes: map[string][]packageClass{target: {{main: true}}},
		found:   make(map[Root]struct{}),
	}

	d.declared([]inventory.Symbol{
		{ID: "variable", Kind: inventory.KindVar, Name: mainFunction, PkgPath: target},
		{ID: "type", Kind: inventory.KindType, Name: initFunction, PkgPath: target},
		{ID: "entry point", Kind: inventory.KindFunc, Name: mainFunction, PkgPath: target},
		{ID: "library function", Kind: inventory.KindFunc, Name: mainFunction, PkgPath: "example.com/lib"},
		{ID: "initializer", Kind: inventory.KindFunc, Name: initFunction, PkgPath: "example.com/lib"},
	})

	want := map[Root]struct{}{
		{ID: "entry point", Kind: RootMain}: {},
		{ID: "initializer", Kind: RootInit}: {},
	}
	if !maps.Equal(d.found, want) {
		t.Errorf("declared() found %v, want %v", d.found, want)
	}
}
