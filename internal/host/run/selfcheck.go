package run

import (
	"cmp"
	"path/filepath"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// configurationDocument is the repository configuration's conventional
// path, which a finding about a configured root names where no document
// inside the target supplied the roots.
const configurationDocument = "deadset.json"

// selfChecks appends the findings about the run's own inputs the severity
// dial does not turn off: each suppression the grammar refused, each
// configured root pattern that matched nothing, each edges-file entry with a
// side proven absent, and each configured declaration a front end matched to
// nothing.
func (a *assembly) selfChecks() {
	s := a.s
	for i := range s.refused {
		r := &s.refused[i]
		ref := cmp.Or(r.Symbol, s.res.FileRef(r.Path), r.Path)
		rule := " carries no reason"
		if r.Reported == vocab.UnscopedIgnoreEntry {
			rule = " names a symbol and no path"
		}
		f := a.selfCheck(r.Reported, "suppression", ref, report.Position{Path: r.Site.Path, Line: r.Site.Line, Column: r.Site.Column, EndLine: r.Site.Line},
			r.Mechanism.Written()+" for "+string(r.Code)+" on "+ref+rule)
		if f == nil {
			continue
		}
		f.Details.Mechanism = string(r.Mechanism)
		f.Details.Entry = &report.Entry{Code: r.Code, Symbol: r.Symbol, Path: r.Path, Reason: r.Reason}
	}
	at := report.Position{Path: s.rootsDocument(), Line: 1, Column: 1, EndLine: 1}
	for _, u := range s.res.UnmatchedRoots() {
		message := "configured root " + u.Pattern + " matches no symbol of the inventory"
		if strings.ContainsAny(u.Pattern, "*?") {
			message = "configured root pattern " + u.Pattern + " matches no symbol of the inventory"
		}
		a.selfCheck(vocab.Code(u.Code), "root", u.Pattern, at, message)
	}
	for _, e := range s.res.StaleEdges() {
		a.staleEdge(e)
	}
	a.unmatchedDeclarations()
}

// unmatchedDeclarations appends one DS9006 finding per configured
// declaration a front end matched to nothing, at the document that declared
// its key.
func (a *assembly) unmatchedDeclarations() {
	s := a.s
	for _, g := range s.graphs {
		for i := range g.reported {
			u := g.reported[i].Unmatched
			if u == nil {
				continue
			}
			at := report.Position{Path: s.documentOf(u.Key), Line: 1, Column: 1, EndLine: 1}
			if f := a.selfCheck(vocab.UnmatchedConfiguredDeclaration, "configured-declaration", u.Ref, at, string(u.Key)+" entry "+u.Name+" names no declaration in any project"); f != nil {
				f.Symbol.Name = u.Name
			}
		}
	}
}

// selfCheck appends one finding about a record of a document, certain, its
// own one-member component, and returns it; nil where the severity dial turns
// its code off.
func (a *assembly) selfCheck(code vocab.Code, subject, ref string, at report.Position, message string) *report.Finding {
	if a.s.allows(string(code)) {
		return nil
	}
	kind, _ := vocab.KindOf(code)
	language, _, _ := strings.Cut(ref, "://")
	if _, known := vocab.LanguageRowOf(vocab.Language(language)); !known {
		language = string(a.s.firstLanguage())
	}
	id := a.mint()
	f := report.Finding{
		Code: code, Kind: kind.Name, Language: vocab.Language(language), Position: at,
		Symbol:            report.Symbol{Ref: ref, Kind: subject, Name: ref, SizeLines: 1},
		ReachabilityClass: vocab.Certain, Confidence: vocab.Certain,
		Component:  report.Component{ID: id, Root: true, SymbolCount: 1},
		RetainedBy: []string{}, Configurations: []string{}, ConsumersLoaded: []string{},
		Fixability: kind.Fixability, Severity: a.s.severity(code), Message: message,
	}
	a.list(id, []report.Positioned{{Ref: ref, Name: ref, Position: at}})
	a.findings = append(a.findings, f)
	return &a.findings[len(a.findings)-1]
}

// staleEdge appends the stale-edge finding of one edges-file entry: about
// its first absent side's symbol, at the start of the edges document, naming
// both sides with their state.
func (a *assembly) staleEdge(id string) {
	provides, usedBy := a.s.res.EdgeSides(id)
	sides := make([]report.EdgeSide, 0, 2)
	var absent []report.EdgeSide
	for _, side := range []report.EdgeSide{{Side: report.SideProvides, Symbol: provides}, {Side: report.SideUsedBy, Symbol: usedBy}} {
		switch {
		case a.s.res.Absent(side.Symbol):
			side.State = report.StateAbsent
			absent = append(absent, side)
		case a.s.res.Live(graph.Text(side.Symbol)):
			side.State = report.StateLive
		default:
			side.State = report.StateDead
		}
		sides = append(sides, side)
	}
	if len(absent) == 0 {
		return
	}
	message := "its " + string(absent[0].Side) + " side names " + absent[0].Symbol + ", which no declaration has"
	if len(absent) == 2 {
		message = "its sides name " + absent[0].Symbol + " and " + absent[1].Symbol + ", which no declaration has"
	}
	f := a.selfCheck(vocab.StaleCrossLanguageEdge, "edge", absent[0].Symbol, report.Position{Path: vocab.EdgesFileName, Line: 1, Column: 1, EndLine: 1}, message)
	if f == nil {
		return
	}
	f.Symbol.Name = id
	f.Details = report.Details{Edge: id, Sides: sides}
	a.list(f.Component.ID, []report.Positioned{{Ref: f.Symbol.Ref, Name: id, Position: f.Position}})
}

// rootsDocument is the document that supplied roots.patterns, relative to
// the target root, or the conventional path where no document inside the
// target did.
func (s *solved) rootsDocument() string { return s.documentOf(vocab.KeyRootsPatterns) }

// documentOf is the target-relative document that declared key, or the
// repository configuration's conventional path where none below the target
// did.
func (s *solved) documentOf(key vocab.Key) string {
	_, label, ok := strings.Cut(s.req.Resolved.Provenance(key), ": ")
	if !ok || label == "" {
		return configurationDocument
	}
	rel, err := filepath.Rel(s.req.Root, label)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return configurationDocument
	}
	return filepath.ToSlash(rel)
}

// firstLanguage is the first language the run read, which a finding about
// a document no language names is filed under.
func (s *solved) firstLanguage() vocab.Language {
	if languages := s.languages(); len(languages) > 0 {
		return languages[0]
	}
	return vocab.Go
}
