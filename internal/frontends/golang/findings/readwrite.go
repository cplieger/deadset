package findings

import (
	"slices"
	"strconv"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// enumMemberSubject is the Contract's word for a constant of an enumerated type,
// which is not the word the subject vocabulary gives a constant, so this kind
// names its own subject rather than leaving the framework to.
const enumMemberSubject = "enum-member"

// writeOnly is the finding about one subject of the write-only kind.
func writeOnly(in *pass, symbol *inventory.Symbol, u *uses) (draft, bool) {
	cascade := writeCascade(in, symbol)
	finding, names := in.finding(symbol.ID, vocab.WriteOnlySymbol, in.word(symbol.ID)+" "+symbol.Name+
		" is written "+writeCount(len(u.writes))+readClause(u)+cascadeClause(cascade))
	if !names {
		return draft{}, false
	}
	finding.TestOnly = u.production == 0 && u.test > 0
	finding.Details.WritePositions = distinctPositions(u.writes)
	return finding, true
}

// readClause says who reads a write-only subject with the uses u: a read of
// production code is one of a declaration nothing references.
func readClause(u *uses) string {
	switch {
	case u == nil || u.reads+u.deadReads+u.testReads == 0:
		return " and never read"
	case u.testReads == 0:
		return " and read only from declarations nothing references"
	case u.reads+u.deadReads == 0:
		return " and read only from test files"
	}
	return " and read only from test files and declarations nothing references"
}

// writeOnlySubject reports whether the counted references store into one
// declaration of the inventory and never read it, where a read from a declaration
// nothing references leaves it a subject only beside a write from one something does.
func writeOnlySubject(in *pass, symbol *inventory.Symbol, u *uses, exempted map[inventory.SymbolID]bool) bool {
	switch {
	case !writableSubject(in, symbol), exempted[symbol.ID]:
		return false
	case u == nil, len(u.writes) == 0, u.reads > 0, u.deadReads > 0 && u.liveWrites == 0:
		return false
	}
	return true
}

// enumMember reports whether one declaration is a constant of an enumerated type,
// the enum-member kind's subject.
func (in *pass) enumMember(symbol *inventory.Symbol) bool {
	_, held := in.enumerated[symbol.ID]
	return held
}

// typeParameterSubject reports whether one declaration is a type parameter of a
// declaration whose parameters the type-parameter kind reports.
func (in *pass) typeParameterSubject(symbol *inventory.Symbol) bool {
	return symbol.Kind == inventory.KindTypeParam && declaresTypeParameters(in.container(symbol))
}

// declaresTypeParameters reports whether a type parameter's container is a
// declaration whose parameters this kind reports, which is a function or a
// method. A type declaration's is exempt.
func declaresTypeParameters(owner *inventory.Symbol) bool {
	return owner != nil && (owner.Kind == inventory.KindFunc || owner.Kind == inventory.KindMethod)
}

// uses is how one declaration's counted references divide for the write-only
// kind: the positions written, in reference order and once per position, the
// statement or element each of those writes' deletion deletes, how many
// references of every other kind read it, and how the two split by file. testReads
// counts the reads of test files a production mode does not count.
type uses struct {
	writes     []Position
	sites      []inventory.Offset // where each of writes is written
	spans      []inventory.SourceRange
	reads      int
	production int
	test       int
	testReads  int
	deadReads  int
	liveWrites int
}

// writesAndReads divides every reference the run's mode counts by whether it
// stores into its target. A production mode counts no reference a test file made,
// which is what leaves a declaration read only from a test reported and makes the
// written positions the production writes alone.
//
// One write is kept once by the byte that writes it, however many build
// configurations saw it or whichever line directive renders it at another's
// position: the deletion set the finding names is a set of writes in the source.
func writesAndReads(in *pass) map[inventory.SymbolID]*uses {
	counted := make(map[inventory.SymbolID]*uses)
	for i := range in.Merged.References {
		r := &in.Merged.References[i]
		held := counted[r.To]
		if held == nil {
			held = &uses{}
			counted[r.To] = held
		}
		held.count(in, r)
	}
	return counted
}

// count adds one reference the run's mode classifies.
func (u *uses) count(in *pass, r *facts.Reference) {
	if in.Mode.Uncounted(r) {
		u.testReads += readCount(r)
		return
	}
	if in.Mode.TestReference(r) {
		u.test++
	} else {
		u.production++
	}
	// A loaded consumer's write counts as a read, because deleting the
	// subject and its writes would break code the target does not own.
	switch {
	case r.Kind != facts.RefWrite && in.deadReader(r):
		u.deadReads++
		return
	case r.Kind != facts.RefWrite || r.Build != load.TargetBuild:
		u.reads++
		return
	}
	if !in.deadReader(r) {
		u.liveWrites++
	}
	if !slices.Contains(u.sites, r.Site) {
		u.sites = append(u.sites, r.Site)
		u.writes = append(u.writes, positionAt(r.Pos))
		if r.Span != (inventory.SourceRange{}) {
			u.spans = append(u.spans, r.Span)
		}
	}
}

// deadReader reports whether one reference comes from a declaration of the target
// that nothing references, no root names and no exemption holds, and that no code
// the run does not analyze may name ([pass.unseen]): under reference counting that
// declaration is dead, so its read is no read. A reader outside code may call may
// be live, so its read counts.
func (in *pass) deadReader(r *facts.Reference) bool {
	if r.Build != load.TargetBuild || r.From == "" || r.From == r.To || !in.unheld[r.From] {
		return false
	}
	from := in.symbol(r.From)
	return from == nil || !in.unseen(from)
}

// unheldDeclarations is every declaration of the inventory no reference the
// run's mode counts names from another declaration, no root names and no
// exemption holds.
func unheldDeclarations(in *pass) map[inventory.SymbolID]bool {
	held := make(map[inventory.SymbolID]bool)
	for i := range in.Merged.References {
		if r := &in.Merged.References[i]; r.From != r.To && !in.Mode.Uncounted(r) {
			held[r.To] = true
		}
	}
	for i := range in.Merged.Roots {
		held[in.Merged.Roots[i].ID] = true
	}
	unheld := make(map[inventory.SymbolID]bool)
	for i := range in.Merged.Symbols {
		if id := in.Merged.Symbols[i].ID; !held[id] && !in.exempted[id] {
			unheld[id] = true
		}
	}
	return unheld
}

// readCount is one for a reference that reads its target and zero for a store.
func readCount(r *facts.Reference) int {
	if r.Kind == facts.RefWrite {
		return 0
	}
	return 1
}

// writableSubject reports whether one declaration is a subject of the write-only
// kind: a package-level variable, or a struct field, neither declared with the
// blank identifier. A package-level variable is one whose container is the
// package, which is what keeps a variable a function declares out.
func writableSubject(in *pass, symbol *inventory.Symbol) bool {
	switch symbol.Kind {
	case inventory.KindVar:
		owner := in.container(symbol)
		return !symbol.Blank && (owner == nil || owner.Kind == inventory.KindPackage)
	case inventory.KindField:
		return !symbol.Blank
	default:
		return false
	}
}

// distinctPositions is positions in order with each one kept once: two writes a
// line directive renders at one position are one position of the report, which
// lists a position once.
func distinctPositions(positions []Position) []Position {
	held := make([]Position, 0, len(positions))
	for _, at := range positions {
		if !slices.Contains(held, at) {
			held = append(held, at)
		}
	}
	return held
}

// writeCount spells how many positions write one declaration.
func writeCount(writes int) string {
	if writes == 1 {
		return "once"
	}
	return "at " + strconv.Itoa(writes) + " positions"
}

// referencedSymbols reports, per declaration, whether any reference of any build
// configuration and of any file names it.
func referencedSymbols(in *pass) map[inventory.SymbolID]bool {
	named := make(map[inventory.SymbolID]bool, len(in.Merged.References))
	for i := range in.Merged.References {
		named[in.Merged.References[i].To] = true
	}
	return named
}
