package findings

import (
	"fmt"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Spelling is how a finding of one code about one declaration reads: its
// subject, its message about a subject nothing references and, where the
// sentence differs, about one only dead code or tests reference, and the
// details the Go front end states (contract/grammar/graph.md "Findings").
type Spelling struct {
	Details    report.Details
	Message    string
	Referenced string
	Subject    Subject
	EndLine    int
}

// spellings is how each finding a declaration may be reported under reads:
// its declaration code, or DS1602 for a file no import reaches, and, beside
// a blank declaration's, DS1103, DS1102 and the write-only and narrowing
// codes its shape admits.
func (in *pass) spellings(shapes map[inventory.SymbolID]Shape, unimported map[inventory.SymbolID]bool) map[inventory.SymbolID]map[vocab.Code]Spelling {
	out := make(map[inventory.SymbolID]map[vocab.Code]Spelling)
	for i := range in.Merged.Symbols {
		symbol := &in.Merged.Symbols[i]
		codes := candidateCodes(symbol, shapes[symbol.ID], unimported[symbol.ID])
		if len(codes) == 0 {
			continue
		}
		of := make(map[vocab.Code]Spelling, len(codes))
		for _, code := range codes {
			if sp, ok := in.spell(symbol.ID, code); ok {
				of[code] = sp
			}
		}
		out[symbol.ID] = of
	}
	return out
}

// candidateCodes is every code a declaration of shape sh may be reported
// under: DS1602 alone for a file no import reaches, none where its shape
// selects no declaration code, else that code and, but for a blank
// declaration, DS1103, DS1102 and the write-only and narrowing codes.
func candidateCodes(symbol *inventory.Symbol, sh Shape, unimported bool) []vocab.Code {
	switch {
	case unimported:
		return []vocab.Code{vocab.FileNeverImported}
	case sh.Code == "":
		return nil
	case symbol.Blank:
		return []vocab.Code{sh.Code}
	default:
	}
	codes := []vocab.Code{sh.Code, vocab.TestOfDeadCode, vocab.TestOnlyUse}
	if Writable(symbol) {
		codes = append(codes, vocab.WriteOnlySymbol)
	}
	if sh.Narrowable {
		codes = append(codes, vocab.UnnecessaryExport)
	}
	if sh.Exposable {
		codes = append(codes, vocab.UnnecessaryExposure)
	}
	return codes
}

// spell is how a finding of code about declaration id reads, from the facts
// alone, whatever its fate; false for a code no declaration finding has.
func (in *pass) spell(id inventory.SymbolID, code vocab.Code) (Spelling, bool) {
	row, known := vocab.KindOf(code)
	symbol := in.symbol(id)
	if !known || symbol == nil {
		return Spelling{}, false
	}
	d, _ := in.finding(id, code, "")
	referenced, ok := in.spellMessage(&d, symbol, code)
	if !ok {
		return Spelling{}, false
	}
	d.Details.NameLiteral = in.nameLiteral(id, code)
	subject, message := in.spelled(&d)
	if referenced != "" {
		_, referenced = in.spelled(&draft{Code: code, Symbol: d.Symbol, Message: referenced, id: id})
	}
	if d.blanked && !row.HoldsLive {
		message += blankedHint
		if referenced != "" {
			referenced += blankedHint
		}
	}
	if referenced == message {
		referenced = ""
	}
	return Spelling{Subject: subject, Message: message, Referenced: referenced, Details: d.Details.document(), EndLine: d.Position.EndLine}, true
}

// spellMessage sets d's message about an unreferenced subject, its subject
// and its details as code's emitter does, and returns the message about a
// subject only dead code or tests reference; false for a code it spells no
// declaration finding of.
func (in *pass) spellMessage(d *draft, symbol *inventory.Symbol, code vocab.Code) (string, bool) {
	id := symbol.ID
	switch code {
	case vocab.UnusedExported, vocab.UnusedUnexported, vocab.UnusedMember, vocab.DeprecatedUnused, vocab.TestOnlyUse:
		d.Message = in.unusedMessage(id, code, false)
		return in.unusedMessage(id, code, true), true
	case vocab.UnreachableExport:
		d.Message = unreachableMessage(in, id, false)
		return unreachableMessage(in, id, true), true
	case vocab.TestOfDeadCode:
		d.Message = in.named(id) + testOfDeadCodeMessage
	case vocab.UnusedInterface:
		d.Message = fmt.Sprintf(unusedInterfaceMessage, in.named(id))
		d.Details.Implementations = in.interfaces.implementationsOf(id)
		return fmt.Sprintf(unusedInterfaceDeadMessage, in.named(id)), true
	case vocab.UncalledInterfaceMethod:
		d.Message = fmt.Sprintf(uncalledInterfaceMethodMessage, in.named(id))
		d.Details.Implementations = in.interfaces.implementationsOfAll(symbol.Parents)
	case vocab.UnusedSatisfactionAssertion:
		return "", in.spellAssertion(d, id)
	case vocab.UnusedEnumMember:
		d.Message = "enumerated member " + symbol.Name + " of " + in.enumerated[id] + " is named nowhere"
		if in.Arriving[id] {
			d.Message += "; its value may still arrive from a decoder or outside code, and deleting the name changes no behaviour"
		}
		d.Symbol.Kind = enumMemberSubject
	case vocab.UnusedTypeParameter:
		d.Message = "type parameter " + symbol.Name + " is named in neither its signature nor its body"
	case vocab.WriteOnlySymbol:
		in.spellWriteOnly(d, symbol)
	case vocab.UnnecessaryExport, vocab.UnnecessaryExposure:
		in.spellNarrowing(d, id, code)
	case vocab.FileNeverImported:
		d.Message = "no import reaches the package file " + symbol.Name + " declares and no root names a declaration in it"
	default:
		return "", false
	}
	return "", true
}

// spellNarrowing spells a narrowing finding as its emitter does: DS1501 at
// the narrowest of file and package its references reach, DS1502 at module.
func (in *pass) spellNarrowing(d *draft, id inventory.SymbolID, code vocab.Code) {
	if code == vocab.UnnecessaryExposure {
		d.Message = "exported " + in.named(id) + " is referenced only inside this module"
		d.Details.NarrowerVisibility = visibilityModule
		return
	}
	visibility := visibilityPackage
	if in.narrowed != nil && in.narrowed.reach[id] == scopeFile {
		visibility = visibilityFile
	}
	d.Message = "exported " + in.named(id) + " is referenced only inside the " + visibility + " that declares it"
	d.Details.NarrowerVisibility = visibility
}

// spellAssertion spells the satisfaction assertion id as its emitter does:
// about the first interface it asserts, its implementations in the details.
func (in *pass) spellAssertion(d *draft, id inventory.SymbolID) bool {
	for _, asserted := range in.interfaces.assertions {
		if asserted.Var != id {
			continue
		}
		ifaces, _, _ := in.assertedAlternatives(asserted)
		if len(ifaces) == 0 {
			return false
		}
		d.Message = fmt.Sprintf(unusedSatisfactionAssertionMessage, ifaces[0].Name)
		d.Symbol.Kind = satisfactionAssertionSubject
		d.Symbol.Ref, d.Symbol.Name = ifaces[0].Ref, ifaces[0].Name
		d.Details.Implementations = in.interfaces.implementationsOfAll(asserted.Interfaces)
		return true
	}
	return false
}

// targetWrites is every write the target's own build makes, by what it writes.
func targetWrites(references []facts.Reference) map[inventory.SymbolID][]Position {
	out := map[inventory.SymbolID][]Position{}
	for i := range references {
		if r := &references[i]; r.Kind == facts.RefWrite && r.Build == load.TargetBuild {
			out[r.To] = append(out[r.To], positionAt(r.Pos))
		}
	}
	return out
}

// spellWriteOnly spells the write-only subject as its emitter does, from the
// writes the counted references make; a subject they read, which the core
// may still find write-only, is spelled from every write of the target.
func (in *pass) spellWriteOnly(d *draft, symbol *inventory.Symbol) {
	if u := in.writeOnly[symbol.ID]; u != nil {
		if written, ok := writeOnly(in, symbol, u); ok {
			d.Message, d.Details = written.Message, written.Details
			return
		}
	}
	writes := distinctPositions(in.writes[symbol.ID])
	d.Message = in.word(symbol.ID) + " " + symbol.Name + " is written " + writeCount(len(writes)) + readClause(in.counted[symbol.ID])
	d.Details.WritePositions = writes
}
