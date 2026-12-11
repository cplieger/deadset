package findings

import (
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Shape is what selects a declaration's codes beside its liveness: whether
// a package outside the target can import it, whether it is deprecated, an
// enum member or a reported type parameter, and whether the narrowing kinds
// may judge it, which needs a closed world and no exposure beyond its
// package. Assertion marks a satisfaction assertion DS1203 judges and
// nothing keeps, and AssertionUnseen one whose interface a program the run
// does not hold may name.
type Shape struct {
	Importable, Deprecated, EnumMember, TypeParameter, Narrowable bool
	Assertion, AssertionUnseen                                    bool
}

// shapes is every declaration's shape under this run.
func (in *pass) shapes() map[inventory.SymbolID]Shape {
	out := make(map[inventory.SymbolID]Shape, len(in.Merged.Symbols))
	for i := range in.Merged.Symbols {
		symbol := &in.Merged.Symbols[i]
		out[symbol.ID] = Shape{
			Importable:    in.importable(symbol),
			Deprecated:    in.deprecated[symbol.ID],
			EnumMember:    in.enumMember(symbol),
			TypeParameter: in.typeParameterSubject(symbol),
			Narrowable: narrowableShape(symbol) && !in.narrowed.unnarrowable[symbol.ID] && in.closed(symbol) &&
				!symbol.TestSupport && !symbol.InTestFile && in.narrowed.exposed[symbol.ID] < scopeModule,
		}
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

// partsOf is every finding about a part of a declaration, before the
// component cap, the dials and the ledger read it.
func partsOf(all []Finding) []Finding {
	var out []Finding
	for i := range all {
		switch all[i].Code {
		case vocab.UnusedParameter, vocab.UnusedReceiver, vocab.UnusedResult, vocab.DeadStore,
			vocab.UnreachableStatement, vocab.UnreachableCase:
			out = append(out, all[i])
		}
	}
	return out
}

// Owner is the declaration a part finding is about a part of, and empty on
// any other finding.
func (f *Finding) Owner() inventory.SymbolID { return f.decl }
