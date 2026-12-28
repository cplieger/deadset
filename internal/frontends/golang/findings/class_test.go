package findings

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
)

// theConsumer is the consumer identifier every class case of this file names.
const theConsumer = "example.com/consumer"

func TestTheClosedWorldFactNeedsTheCompletenessDeclaration(t *testing.T) {
	t.Parallel()
	const otherConsumer = "example.com/other"

	for name, one := range map[string]struct {
		consumers   Consumers
		closedWorld bool // what the narrowing kinds read
	}{
		"no consumer declared, and nothing asserted about the set": {
			consumers: Consumers{},
		},
		"a declared consumer that loaded, with the set not declared complete": {
			consumers: Consumers{Declared: []string{theConsumer}, Loaded: []string{theConsumer}},
		},
		"a declared consumer that loaded, with the set declared complete": {
			consumers:   Consumers{Declared: []string{theConsumer}, Loaded: []string{theConsumer}, Complete: true},
			closedWorld: true,
		},
		"a declared consumer that did not load": {
			consumers: Consumers{Declared: []string{theConsumer}},
		},
		"a declared consumer that did not load, with the set declared complete": {
			consumers: Consumers{Declared: []string{theConsumer}, Complete: true},
		},
		"one of two declared consumers loaded, with the set declared complete": {
			consumers: Consumers{
				Declared: []string{theConsumer, otherConsumer},
				Loaded:   []string{theConsumer},
				Complete: true,
			},
		},
		"a set declared complete that declares no consumer": {
			consumers:   Consumers{Complete: true},
			closedWorld: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := &Input{Consumers: one.consumers}

			if got := mustPass(t, in).consumersLoaded(); got != one.closedWorld {
				t.Errorf("consumersLoaded() = %t for %s, want %t: the narrowing kinds need the completeness declaration",
					got, name, one.closedWorld)
			}
		})
	}
}

// The completeness declaration is the claim that no reference exists outside the
// loaded graph, which two preconditions rest on and no other kind does: the narrowing
// kinds' closed world, and the same precondition applied to a signature for the
// unused-result kind. A third reader is how the declaration reached a kind family it
// does not govern once already: what a body never reads is decided by the body, and
// no caller can change it.
func TestTheCompletenessDeclarationHasTwoReaders(t *testing.T) {
	t.Parallel()
	want := []string{"intrafunc.go:callersUnknown", "narrowing.go:closed"}

	if got := callersOf(t, "consumersLoaded"); !slices.Equal(got, want) {
		t.Errorf("consumersLoaded is called by %v, want %v: completeness is the claim that no reference exists outside the graph, and freeSignature does not rest on one",
			got, want)
	}
}

// callersOf names every function of this package, its tests excluded, that calls the
// method named, as file and function, sorted and once each. The declaration itself is
// no call, and neither is a doc comment naming it.
func callersOf(t *testing.T, method string) []string {
	t.Helper()

	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("Setup: list the package's own source: %v", err)
	}

	var held []string
	set := token.NewFileSet()
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(set, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("Setup: parse %s: %v", path, err)
		}
		for _, decl := range file.Decls {
			fn, declares := decl.(*ast.FuncDecl)
			if !declares || fn.Body == nil {
				continue
			}
			if calls(fn.Body, method) {
				held = append(held, path+":"+fn.Name.Name)
			}
		}
	}
	slices.Sort(held)
	return slices.Compact(held)
}

// calls reports whether one body selects and calls the method named.
func calls(body *ast.BlockStmt, method string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		call, isCall := n.(*ast.CallExpr)
		if !isCall {
			return true
		}
		if selector, selects := call.Fun.(*ast.SelectorExpr); selects && selector.Sel.Name == method {
			found = true
		}
		return !found
	})
	return found
}

func TestAnUnanalysedConsumerIsReadFromTheInnermostUnitWhateverTheMapOrder(t *testing.T) {
	t.Parallel()
	in := &Input{Root: "/r", Per: configs{{Result: &load.Result{Units: []load.Unit{
		{Dir: "/r", Unanalysed: []string{"example.com/tool"}},
		{Dir: "/r/x"},
	}}}}}
	for range 64 {
		if mustPass(t, in).unanalysedImports(&inventory.Symbol{File: "x/a.go", PkgPath: "example.com/r/x"}) {
			t.Fatal("unanalysedImports(x/a.go) = true with the root unit read and unit x not, want false")
		}
		if !mustPass(t, in).unanalysedImports(&inventory.Symbol{File: "a.go", PkgPath: "example.com/r"}) {
			t.Fatal("unanalysedImports(a.go) = false with the root unit read, want true")
		}
	}
}

// A dropped module may import a package of the unit by Go's import rules: any
// importable one, and one below an internal element whose parent its module path
// is, lies below or holds, at any depth; one of any path may import every one.
func TestAnUnanalysedModuleImportsWhatGoLetsItImport(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		module, pkgPath string
		want            bool
	}{
		{"example.com/r/internal/gen", "example.com/r/internal/x", true},
		{"example.com/r/internal/gen", "example.com/r/a/internal/y", false},
		{"example.com/r/a/tool", "example.com/r/a/internal/y", true},
		{"example.com/r", "example.com/r/a/internal/y", true},
		{"example.com/r/internal/gen", "example.com/r/a/b", true},
		{"example.com/other", "example.com/r/internal/x", false},
		{"example.com/r2", "example.com/r/internal/x", false},
		{"example.com/r/internal/gen", "example.com/r/internal/gen/internal/z", true},
		{"example.com/r/internal/gen", "example.com/r/internal/x/internal/z", false},
		{"", "example.com/r/a/internal/y", true},
	} {
		in := &Input{Root: "/r", Per: configs{{Result: &load.Result{Units: []load.Unit{{Dir: "/r", Unanalysed: []string{test.module}}}}}}}
		symbol := &inventory.Symbol{File: "p/a.go", PkgPath: test.pkgPath}
		if got := mustPass(t, in).unanalysedImports(symbol); got != test.want {
			t.Errorf("unanalysedImports(%s) with the unanalysed module %q = %t, want %t", test.pkgPath, test.module, got, test.want)
		}
	}
}

// Code the analysis does not see beside a package a load lists is that package,
// which may import what Go's import rules let it: an importable package, and one
// below an internal element whose parent it is at or below, never one whose
// parent lies below it. Code beside no listed package is of any path. Neither
// imports its own package.
func TestObscuredCodeImportsWhatGoLetsItsPackageImport(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		from         load.Importer
		dir, pkgPath string
		want         bool
	}{
		{load.Importer{Path: "example.com/r/q", Package: true}, "/r/q", "example.com/r/p", true},
		{load.Importer{Path: "example.com/r/q", Package: true}, "/r/q", "example.com/r/internal/x", true},
		{load.Importer{Path: "example.com/r/q", Package: true}, "/r/q", "example.com/r/a/internal/y", false},
		{load.Importer{Path: "example.com/r", Package: true}, "/r", "example.com/r/a/internal/y", false},
		{load.Importer{Path: "example.com/r/a/b", Package: true}, "/r/a/b", "example.com/r/a/internal/y", true},
		{load.Importer{Path: "example.com/other/q", Package: true}, "/other/q", "example.com/r/internal/x", false},
		{load.Importer{}, "/r/q", "example.com/r/a/internal/y", true},
		{load.Importer{Path: "example.com/r/p", Package: true}, "/r/p", "example.com/r/p", false},
	} {
		in := &Input{Root: "/r", Per: configs{{Result: &load.Result{
			Units: []load.Unit{{Dir: "/r"}}, Obscured: []load.Obscured{{Dir: test.dir, From: test.from}},
		}}}}
		symbol := &inventory.Symbol{File: "p/a.go", PkgPath: test.pkgPath}
		if got := mustPass(t, in).unanalysedImports(symbol); got != test.want {
			t.Errorf("unanalysedImports(%s) with code of %+v obscured at %s = %t, want %t", test.pkgPath, test.from, test.dir, got, test.want)
		}
	}
}

func TestNoCodeOutsideTheRunNamesADeclarationOfAMainPackage(t *testing.T) {
	t.Parallel()
	in := inputOf(t, "declarations-unused.txtar", libraryConfig(), Consumers{})

	found := false
	for id, ref := range in.Refs {
		if ref != "go://example.com/app#main" {
			continue
		}
		found = true
		if p := mustPass(t, in); p.unseen(p.symbol(id)) {
			t.Errorf("unseen(%s) = true for a declaration of a main package, want false", ref)
		}
	}
	if !found {
		t.Fatal("the fixture's inventory holds no declaration of its main package, so this test pins nothing")
	}
}

// A declaration of a test file is compiled into no package anything imports, so
// no consumer the run leaves unread names a test function in a published
// package's own test file, where it may name the package's exported declarations.
func TestNoCodeOutsideTheRunNamesADeclarationOfATestFile(t *testing.T) {
	t.Parallel()
	in := inputOf(t, "declarations-test-of-dead-code.txtar", libraryConfig(), Consumers{})

	p := mustPass(t, in)
	if p.unseen(p.symbol(narrowedIDOf(t, in, "go://example.com/app/catalog#TestDeadOnly"))) {
		t.Error("unseen(TestDeadOnly) = true for a test function of a published package's own test file, want false")
	}
	if !p.unseen(p.symbol(narrowedIDOf(t, in, "go://example.com/app/catalog#DeadOne"))) {
		t.Error("unseen(DeadOne) = false for an export of a published package in a library run declaring no consumer, want true")
	}
}

// A field of an unexported type is on no library's surface where the published
// API does not reach the type, because no code outside the module can hold a
// value to select it on. A type an exported function returns, an exported struct
// embeds or an exported function's type parameter is constrained by is reached,
// so its members are on the surface as an exported type's are; one only an
// unexported field holds is not. A method stays on it, because a value converted
// to an interface carries it out of the module. Declaring a consumer reads every
// consumer, so nothing stays unseen.
func TestTheSurfaceOfALibraryHoldsNoFieldOfAnUnexposedUnexportedType(t *testing.T) {
	t.Parallel()
	for member, want := range map[string]bool{
		"hidden.Width":    false,
		"hidden.Area":     true,
		"sizer.Measure":   false,
		"returned.Height": true,
		"promoted.Depth":  true,
		"spanner.Span":    true,
		"aliased.Length":  true,
		"counter.Count":   true,
		"bound.Bound":     true,
		"stashed.Item":    false,
		"Shown.Size":      true,
	} {
		t.Run(member, func(t *testing.T) {
			ref := "go://example.com/app/shape#" + member
			in := inputOf(t, "class-hidden-member.txtar", libraryConfig(), Consumers{})
			if p := mustPass(t, in); p.unseen(p.symbol(narrowedIDOf(t, in, ref))) != want {
				t.Errorf("unseen(%s) = %t in a library run declaring no consumer, want %t", ref, !want, want)
			}
			in = inputOf(t, "class-hidden-member.txtar", libraryConfig(), Consumers{Declared: []string{theConsumer}, Loaded: []string{theConsumer}})
			if p := mustPass(t, in); p.unseen(p.symbol(narrowedIDOf(t, in, ref))) {
				t.Errorf("unseen(%s) = true in a library run whose declared consumer loaded, want false", ref)
			}
		})
	}
}
