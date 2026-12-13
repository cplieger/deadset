package findings

import (
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Shape is what selects a declaration's codes beside its liveness.
type Shape struct {
	// Importable reports a declaration a package outside the target can import.
	Importable bool
	// Deprecated reports a declaration its doc marks deprecated.
	Deprecated bool
	// EnumMember reports an enum member no reference of any file names.
	EnumMember bool
	// TypeParameter reports a type parameter the run reports.
	TypeParameter bool
	// Narrowable reports one the narrowing kinds may judge: the world is
	// closed and nothing exposes it beyond its package.
	Narrowable bool
	// Exposable reports one DS1502 may judge: the world is closed, a package
	// outside the module can import it, and no consumer's reference reaches
	// it and nothing exposes it beyond its module.
	Exposable bool
	// Assertion marks a satisfaction assertion DS1203 judges and nothing keeps.
	Assertion bool
	// AssertionUnseen marks one whose interface a program the run does not
	// hold may name.
	AssertionUnseen bool
	// Fixed marks an interface method DS1202 never judges: one a call site
	// reaches through its interface, or one a method set it belongs to fixes
	// for implementors outside the package.
	Fixed bool
}

// shapes is every declaration's shape under this run.
func (in *pass) shapes() map[inventory.SymbolID]Shape {
	out := make(map[inventory.SymbolID]Shape, len(in.Merged.Symbols))
	for i := range in.Merged.Symbols {
		symbol := &in.Merged.Symbols[i]
		out[symbol.ID] = in.shapeOf(symbol)
	}
	for _, asserted := range in.interfaces.assertions {
		symbol := in.symbol(asserted.Var)
		if symbol == nil || symbol.InTestFile || in.retained[asserted.Var] {
			continue
		}
		if ifaces, kept, unseen := in.assertedAlternatives(asserted); len(ifaces) > 0 && !kept {
			sh := out[asserted.Var]
			sh.Assertion, sh.AssertionUnseen = true, unseen
			out[asserted.Var] = sh
		}
	}
	return out
}

// shapeOf is one declaration's shape, the assertion fields aside.
func (in *pass) shapeOf(symbol *inventory.Symbol) Shape {
	judged := in.judgedNarrowing(symbol)
	return Shape{
		Importable:    in.importable(symbol),
		Deprecated:    in.deprecated[symbol.ID],
		EnumMember:    in.enumMember(symbol) && !in.referenced[symbol.ID],
		TypeParameter: in.typeParameterSubject(symbol),
		Narrowable:    judged && in.narrowed.exposed[symbol.ID] < scopeModule,
		Exposable: judged && in.importable(symbol) && in.narrowed.exposed[symbol.ID] < scopeOutside &&
			in.narrowed.reach[symbol.ID] < scopeOutside,
		Fixed: symbol.Kind == inventory.KindInterfaceMethod && in.interfaces != nil && in.interfaces.exempt(symbol.ID),
	}
}

// judgedNarrowing reports a declaration either narrowing kind may judge in a
// closed world: a narrowable shape outside test code that nothing keeps from
// narrowing.
func (in *pass) judgedNarrowing(symbol *inventory.Symbol) bool {
	return narrowableShape(symbol) && !in.narrowed.unnarrowable[symbol.ID] && in.closed(symbol) && !symbol.TestSupport && !symbol.InTestFile
}

// partsOf is every finding about a part of a declaration, before the
// component cap, the dials and the ledger read it.
func partsOf(all []Finding) []Finding {
	var out []Finding
	for i := range all {
		switch all[i].Code {
		case vocab.UnusedParameter, vocab.UnusedReceiver, vocab.UnusedResult, vocab.DeadStore,
			vocab.UnreachableStatement, vocab.UnreachableCase:
			out = append(out, all[i])
		default:
		}
	}
	return out
}

// artifactsOf is every finding of all about a file no configuration builds,
// a requirement or a directive: the front end decides each one from the
// module files and the loads, never from a reference.
func artifactsOf(all []Finding) []Finding {
	var out []Finding
	for i := range all {
		switch all[i].Code {
		case vocab.FileNeverBuilt, vocab.UnusedDependency, vocab.UnusedModuleDirective:
			out = append(out, all[i])
		default:
		}
	}
	return out
}

// Owner is the declaration a part finding is about a part of, and empty on
// any other finding.
func (f *Finding) Owner() inventory.SymbolID { return f.decl }

// ResultIndex is the index of the result an unused-result finding is
// about, and false on any other finding.
func (f *Finding) ResultIndex() (uint32, bool) {
	if f.result == 0 {
		return 0, false
	}
	return uint32(f.result - 1), true //nolint:gosec // a signature never nears 2^31 results
}

// Local is one constant or type a function body declares, as the graph
// sends it: a declaration of its own ([inventory.Symbol.Local]), the
// exemption class retaining it, if any, and whether the body names it
// outside its own specification.
type Local struct {
	Retained string
	Symbol   inventory.Symbol
	Used     bool
}
