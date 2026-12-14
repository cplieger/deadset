package findings

import (
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Shape is what selects a declaration's codes beside its liveness.
type Shape struct {
	// Code is the declaration code the shape selects, or the empty string
	// for a declaration no declaration code reports.
	Code vocab.Code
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
	for i := range in.Merged.Symbols {
		symbol := &in.Merged.Symbols[i]
		sh := out[symbol.ID]
		sh.Code = declarationCode(symbol, sh)
		out[symbol.ID] = sh
	}
	return out
}

// declarationCode is the declaration code shape sh selects for s. A blank
// declaration is reported only as a satisfaction assertion nothing keeps,
// which roots what it names instead of reaching it, so its node is dead.
func declarationCode(s *inventory.Symbol, sh Shape) vocab.Code {
	if s.Blank {
		if sh.Assertion {
			return vocab.UnusedSatisfactionAssertion
		}
		return ""
	}
	if code, decided := kindCode(s, sh); decided {
		return code
	}
	switch {
	case sh.EnumMember:
		return vocab.UnusedEnumMember
	case sh.Deprecated:
		return vocab.DeprecatedUnused
	case s.Kind == inventory.KindField:
		return vocab.UnusedMember
	case s.Exported && !sh.Importable:
		return vocab.UnreachableExport
	case s.Exported:
		return vocab.UnusedExported
	}
	return vocab.UnusedUnexported
}

// kindCode is the code a declaration's kind alone selects, and whether its
// kind decides one: a package, a file, an interface, an interface method or a
// type parameter.
func kindCode(s *inventory.Symbol, sh Shape) (vocab.Code, bool) {
	switch s.Kind {
	case inventory.KindPackage, inventory.KindFile:
		return "", true
	case inventory.KindInterface:
		return vocab.UnusedInterface, true
	case inventory.KindInterfaceMethod:
		if sh.Fixed || s.InTestFile {
			return "", true
		}
		return vocab.UncalledInterfaceMethod, true
	case inventory.KindTypeParam:
		if sh.TypeParameter {
			return vocab.UnusedTypeParameter, true
		}
		return "", true
	default:
		return "", false
	}
}

// Writable reports whether a declaration is a write-only subject: a
// package-level variable or a field.
func Writable(s *inventory.Symbol) bool {
	return s.Kind == inventory.KindVar || s.Kind == inventory.KindField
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
		if partCode(all[i].Code) {
			out = append(out, all[i])
		}
	}
	return out
}

// partCode reports a code whose finding is about a part of a declaration.
func partCode(code vocab.Code) bool {
	switch code {
	case vocab.UnusedParameter, vocab.UnusedReceiver, vocab.UnusedResult, vocab.DeadStore,
		vocab.UnreachableStatement, vocab.UnreachableCase:
		return true
	default:
		return false
	}
}

// artifactsOf is every finding of all about a file no configuration builds,
// a requirement or a directive: the front end decides each one from the
// module files and the loads, never from a reference.
func artifactsOf(all []Finding) []Finding {
	var out []Finding
	for i := range all {
		if artifactCode(all[i].Code) {
			out = append(out, all[i])
		}
	}
	return out
}

// artifactCode reports a code whose finding is about a file no configuration
// builds, a requirement or a directive.
func artifactCode(code vocab.Code) bool {
	switch code {
	case vocab.FileNeverBuilt, vocab.UnusedDependency, vocab.UnusedModuleDirective:
		return true
	default:
		return false
	}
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
// outside its own specification, and the message a finding about it says.
type Local struct {
	Retained string
	Message  string
	Symbol   inventory.Symbol
	Used     bool
}
