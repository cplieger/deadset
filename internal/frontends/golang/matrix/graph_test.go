package matrix

import (
	"fmt"
	"go/token"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
)

// The files a hand-built graph declares its symbols in. The file is what decides
// whether the language's own rule classifies a declaration as a test
// declaration, so a hand-built graph carries the same flag a loaded one does.
const (
	handFile        = "hand.go"
	handTestFile    = "hand_test.go"
	handSupportFile = "support/support.go"
	handPackage     = "example.com/hand"
)

// handSymbol is one symbol of a hand-built graph: what the merge reads of a
// Symbol, being the file that declares it, its line span and its container.
type handSymbol struct {
	name    string // what a test names the symbol by; the merge reads it nowhere
	parent  string // the container's name, empty at package level
	lines   int    // the declaration's line span, one when zero
	kind    inventory.SymbolKind
	inTest  bool
	support bool // a declaration of test-support code, in its own file
	nested  bool // the declaration's lines lie inside its container's, as a field's lie inside its struct
}

// graphBuilder assembles the symbols, the references and the roots of one graph
// by hand, so the merge is exercised over a graph no load produced. Each
// declaration takes the next lines of its file in the order it was declared, and
// the graph holds them by site the way the enumeration does; a nested declaration
// takes the next lines inside its container's instead, below the container's
// first line.
type graphBuilder struct {
	sink    failureSink
	ids     map[string]inventory.SymbolID
	named   map[inventory.SymbolID]string
	lines   map[string]int
	inner   map[inventory.SymbolID]int
	symbols []inventory.Symbol
	refs    []facts.Reference
	roots   []roots.Root
}

// newGraphBuilder starts an empty graph, reporting a contradictory build through
// sink, which both the unit tests and the properties supply.
func newGraphBuilder(sink failureSink) *graphBuilder {
	return &graphBuilder{
		sink:  sink,
		ids:   make(map[string]inventory.SymbolID),
		named: make(map[inventory.SymbolID]string),
		lines: make(map[string]int),
		inner: make(map[inventory.SymbolID]int),
	}
}

// declare keeps one declaration.
func (b *graphBuilder) declare(d handSymbol) {
	b.sink.Helper()
	if _, held := b.ids[d.name]; held {
		b.sink.Fatalf("the hand-built graph declares %s twice", d.name)
	}

	file := handFile
	switch {
	case d.inTest:
		file = handTestFile
	case d.support:
		file = handSupportFile
	}
	parent := b.parentOf(d)
	line, end := b.place(d, file, parent)

	id := inventory.SymbolID(fmt.Sprintf("%s:%d:1", file, line))
	b.ids[d.name] = id
	b.named[id] = d.name
	b.symbols = append(b.symbols, inventory.Symbol{
		ID:          id,
		Ref:         "hand://" + d.name,
		Name:        d.name,
		PkgPath:     handPackage,
		Parents:     parentsOf(parent),
		Pos:         token.Position{Filename: file, Line: line, Column: 1},
		EndLine:     end,
		File:        file,
		Kind:        d.kind,
		TestSupport: d.support,
		InTestFile:  d.inTest,
		Package:     handPackageOf(file),
	})
}

// handPackageOf is the package of one hand-built file: the support file's own,
// and one package for the others.
func handPackageOf(file string) load.PackageID {
	if file == handSupportFile {
		return load.PackageID{Path: handPackage + "/support", Dir: "support"}
	}
	return load.PackageID{Path: handPackage}
}

// place is the first and last line one declaration occupies: the next lines of
// its file, or for a nested declaration the next lines inside its container,
// which must hold them.
func (b *graphBuilder) place(d handSymbol, file string, parent inventory.SymbolID) (first, last int) {
	b.sink.Helper()
	size := max(1, d.lines)
	if !d.nested {
		first = b.lines[file] + 1
		b.lines[file] += size
		return first, b.lines[file]
	}

	if parent == "" {
		b.sink.Fatalf("the hand-built graph nests %s in no container", d.name)
	}
	container := b.symbols[slices.IndexFunc(b.symbols, func(s inventory.Symbol) bool { return s.ID == parent })]
	first = max(b.inner[parent], container.Pos.Line+1)
	last = first + size - 1
	if last > container.EndLine {
		b.sink.Fatalf("the hand-built graph nests %s on lines %d to %d, outside %s's %d to %d",
			d.name, first, last, d.parent, container.Pos.Line, container.EndLine)
	}
	b.inner[parent] = last + 1
	return first, last
}

// parentOf resolves a declaration's container, which the builder requires to be
// declared already so that a graph is written from the outside in.
func (b *graphBuilder) parentOf(d handSymbol) inventory.SymbolID {
	b.sink.Helper()
	if d.parent == "" {
		return ""
	}
	return b.id(d.parent)
}

// add declares one package-level production function per name.
func (b *graphBuilder) add(names ...string) *graphBuilder {
	b.sink.Helper()
	for _, name := range names {
		b.declare(handSymbol{name: name})
	}
	return b
}

// ref keeps one reference from one declaration to another. Test agrees with the
// referencing declaration's file, a file of test-support code being test code, which
// is how the reference pass records it.
func (b *graphBuilder) ref(from, to string) {
	b.sink.Helper()
	fromID := b.id(from)
	file, _, _ := strings.Cut(string(fromID), ":")
	b.refs = append(b.refs, facts.Reference{
		From: fromID,
		To:   b.id(to),
		Pos:  token.Position{Filename: file, Line: 1, Column: 1},
		Kind: facts.RefCall,
		Test: file == handTestFile || file == handSupportFile,
	})
}

// root keeps one root of the given kind on a declared symbol.
func (b *graphBuilder) root(name string, kind roots.RootKind) {
	b.sink.Helper()
	b.roots = append(b.roots, roots.Root{ID: b.id(name), Kind: kind})
}

// id returns the identifier of one declared symbol.
func (b *graphBuilder) id(name string) inventory.SymbolID {
	b.sink.Helper()
	id, held := b.ids[name]
	if !held {
		b.sink.Fatalf("the hand-built graph declares no symbol named %s", name)
	}
	return id
}

// parentsOf is the one container a hand-built declaration has, none for the
// empty identifier.
func parentsOf(parent inventory.SymbolID) []inventory.SymbolID {
	if parent == "" {
		return nil
	}
	return []inventory.SymbolID{parent}
}

// sorted returns the symbols in the order the graph holds them.
func (b *graphBuilder) sorted() []inventory.Symbol {
	symbols := slices.Clone(b.symbols)
	slices.SortFunc(symbols, inventory.BySite)
	return symbols
}
