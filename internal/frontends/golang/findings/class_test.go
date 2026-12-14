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
	"github.com/cplieger/deadset/v2/internal/vocab"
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
		{Dir: "/r", UnanalysedConsumer: true},
		{Dir: "/r/x"},
	}}}}}
	for range 64 {
		if mustPass(t, in).unanalysedConsumer(&inventory.Symbol{File: "x/a.go"}) {
			t.Fatal("unanalysedConsumer(x/a.go) = true with the root unit flagged and unit x not, want false")
		}
		if !mustPass(t, in).unanalysedConsumer(&inventory.Symbol{File: "a.go"}) {
			t.Fatal("unanalysedConsumer(a.go) = false with the root unit flagged, want true")
		}
	}
}

func TestTheClassOfADeclarationOfAMainPackageIsCertain(t *testing.T) {
	t.Parallel()
	in := inputOf(t, "declarations-unused.txtar", libraryConfig(), Consumers{})

	found := false
	for id, ref := range in.Refs {
		if ref != "go://example.com/app#main" {
			continue
		}
		found = true
		if got := mustPass(t, in).classOf(id); got != vocab.Certain {
			t.Errorf("classOf(%s) = %q for a declaration of a main package, want %q", ref, got, vocab.Certain)
		}
	}
	if !found {
		t.Fatal("the fixture's inventory holds no declaration of its main package, so this test pins nothing")
	}
}

// A declaration of a test file is compiled into no package anything imports, so a
// test function in a published package's own test file is certain with no consumer
// information, where the package's exported declarations are possible.
func TestTheClassOfADeclarationOfATestFileIsCertain(t *testing.T) {
	t.Parallel()
	in := inputOf(t, "declarations-test-of-dead-code.txtar", libraryConfig(), Consumers{})

	test := narrowedIDOf(t, in, "go://example.com/app/catalog#TestDeadOnly")
	if got := mustPass(t, in).classOf(test); got != vocab.Certain {
		t.Errorf("classOf(TestDeadOnly) = %q for a test function of a published package's own test file, want %q",
			got, vocab.Certain)
	}
}

// A field of an unexported type is certain where the published API does not reach
// the type, because no code outside the module can hold a value to select it on. A
// type an exported function returns, an exported struct embeds or an exported
// function's type parameter is constrained by is reached, so its members are as
// possible as an exported type's; one only an unexported field holds is not. A
// method stays possible, because a value converted to an interface carries it out
// of the module.
func TestTheClassOfAFieldOfAnUnexposedUnexportedTypeIsCertain(t *testing.T) {
	t.Parallel()
	in := inputOf(t, "class-hidden-member.txtar", libraryConfig(), Consumers{})

	for member, want := range map[string]vocab.Class{
		"hidden.Width":    vocab.Certain,
		"hidden.Area":     vocab.Possible,
		"sizer.Measure":   vocab.Certain,
		"returned.Height": vocab.Possible,
		"promoted.Depth":  vocab.Possible,
		"spanner.Span":    vocab.Possible,
		"aliased.Length":  vocab.Possible,
		"counter.Count":   vocab.Possible,
		"bound.Bound":     vocab.Possible,
		"stashed.Item":    vocab.Certain,
		"Shown.Size":      vocab.Possible,
	} {
		t.Run(member, func(t *testing.T) {
			ref := "go://example.com/app/shape#" + member
			if got := mustPass(t, in).classOf(narrowedIDOf(t, in, ref)); got != want {
				t.Errorf("classOf(%s) = %q in a library with no consumer information, want %q", ref, got, want)
			}
		})
	}
}
