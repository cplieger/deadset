package run

import (
	"cmp"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/host/publish"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// componentPrefix opens every component identifier the report mints.
const componentPrefix = Product + "/c-"

// What keeps a finding out of the report where no record claims it: a record
// that holds its subject in the marked view, or one that withholds a root of
// its component.
const (
	heldByRecord     suppress.Withholding = "a record holding its subject"
	withheldWithRoot suppress.Withholding = "a record withholding its component's root"
)

// publish decides the ledger over the solved core, assembles the report from
// the findings no record and no dial withholds, the self-check findings and
// the front ends' run sections, then reads its verdict and caps it. It also
// returns every finding it leaves out, with what withholds it.
func (s *solved) publish() (*report.Report, []vocab.Subject, []Unlisted, error) {
	records, would := suppress.FromCore(s.res, s.found, s.withheld, s.external)
	ledger := suppress.Decide(records, would, &suppress.Dials{Allows: func(code vocab.Code) bool { return s.allows(string(code)) }, Held: s.res.Held, Rooted: s.dials.Gated, Unread: s.res.Unread})
	inEffect, reasons := suppress.Counts(records, ledger)
	byRecord := s.withheldByRecords()
	comps := s.res.Components(s.found)
	a := &assembly{s: s, comps: comps, ids: map[int]string{}}
	var unlisted []Unlisted
	at := 0
	for i := range s.found {
		f := &s.found[i]
		if !f.Published || f.Folded {
			continue
		}
		w := &would[at]
		at++
		if f.Marked && s.withheld[i] == "" && !byRecord(i) {
			a.findings = append(a.findings, a.finding(f))
			continue
		}
		by := ledger.Withholding(w)
		switch {
		case by != "":
		case !f.Marked:
			by = heldByRecord
		default:
			by = withheldWithRoot
		}
		unlisted = append(unlisted, Unlisted{By: by, Code: w.Code, Ref: w.Ref, Confidence: w.Confidence})
	}
	a.selfChecks()
	in := s.sections()
	in.Notes = append(in.Notes, unboundNotes(s.res)...)
	in.Findings = a.findings
	in.StaleSuppressions = suppress.StaleSuppressions(records, ledger, would, s.res.FileRef)
	in.SuppressionsInEffect, in.ReasonsRecorded = inEffect, reasons
	in.Withheld = publish.Total(publish.Withheld(s.pub, s.withheld, byRecord))
	if s.req.Resolved.Config.Reporters.CascadeFull {
		in.Members = a.members
	}
	r, err := report.Build(in)
	if err != nil {
		return nil, nil, nil, err
	}
	rebase(r, s.prefix())
	reporters := &s.req.Resolved.Config.Reporters
	failing := publish.Finish(r, reporters.FailOn, reporters.MaxFindings, reporters.BySize)
	return r, failing, unlisted, nil
}

// withheldByRecords is whether a record withholds each finding: the marked
// view withholds it, or a record withholds a root of its component that no
// other finding about that root stands for, which withholds what falls with
// it.
func (s *solved) withheldByRecords() func(i int) bool {
	standing := map[int]bool{}
	for i := range s.found {
		if f := &s.found[i]; f.Marked {
			standing[f.Node] = true
		}
	}
	held := map[int]bool{}
	for i := range s.found {
		if f := &s.found[i]; f.Published && f.Root && f.Component >= 0 && !f.Marked && !standing[f.Node] {
			held[f.Component] = true
		}
	}
	return func(i int) bool {
		f := &s.found[i]
		return !f.Marked || (f.Component >= 0 && held[f.Component])
	}
}

// prefix is the target root relative to the directory the plan names, which
// every path of the report is relative to.
func (s *solved) prefix() string {
	rel, err := filepath.Rel(s.planned.Dir, s.planned.Scope.Target.Path)
	if err != nil {
		return "."
	}
	return filepath.ToSlash(rel)
}

// assembly is the report's findings as they are built, with the component
// each core component is minted as.
type assembly struct {
	s        *solved
	members  map[string][]report.Positioned
	ids      map[int]string
	comps    []core.Component
	findings []report.Finding
	minted   int
}

// mint is a new component identifier.
func (a *assembly) mint() string {
	a.minted++
	return componentPrefix + strconv.Itoa(a.minted)
}

// finding is the report's finding for one the core published.
func (a *assembly) finding(f *core.Finding) report.Finding {
	res := a.s.res
	code := vocab.Code(f.Code)
	kind, _ := vocab.KindOf(code)
	language := vocab.Language(res.Language(f.Node))
	sp := &f.Spelling
	endLine := int(max(sp.EndLine, f.Line))
	out := report.Finding{
		Code:     code,
		Kind:     kind.Name,
		Language: language,
		Position: report.Position{Path: f.Path, Line: int(f.Line), Column: int(f.Column), EndLine: endLine},
		Symbol: report.Symbol{
			Ref: cmp.Or(res.PartRef(f.Candidate), f.Ref.Value), Kind: sp.Kind, Name: sp.Name, Parent: sp.Parent, Exported: sp.Exported,
			SizeLines: endLine - int(f.Line) + 1,
		},
		ReachabilityClass: f.Class,
		Confidence:        f.Confidence,
		TestOnly:          f.TestOnly,
		Generated:         res.Generated(f.Node),
		RetainedBy:        []string{},
		Configurations:    listed(res.Configurations(f.Node)),
		ConsumersLoaded:   a.s.loadedConsumers(),
		Fixability:        fixability(&kind, f, res.Generated(f.Node)),
		Severity:          a.s.severity(code),
		Message:           sp.Message,
		Details: report.Details{
			NarrowerVisibility: sp.Details.NarrowerVisibility, ExcludedBy: sp.Details.ExcludedBy,
			DependencyClass: sp.Details.DependencyClass, Replacement: sp.Details.Replacement,
			Implementations: sp.Details.Implementations, WritePositions: sp.Details.WritePositions, NameLiteral: sp.Details.NameLiteral,
			Overlap: kind.Overlap[language],
		},
	}
	if f.Referenced && sp.Referenced != "" {
		out.Message = sp.Referenced
	}
	if out.Fixability == vocab.Deletable {
		out.Details.RemovesLastUseOf = sp.Details.RemovesLastUseOf
	}
	// An implementation finding names its implementations, none among them:
	// the graph does not carry an empty list (finding.schema.json details).
	if out.Details.Implementations == nil && (code == vocab.UnusedInterface || code == vocab.UncalledInterfaceMethod || code == vocab.UnusedSatisfactionAssertion) {
		out.Details.Implementations = []report.Positioned{}
	}
	if relation := relationOf(&out, f); relation != "" {
		out.LivenessRelation = relation
	}
	out.Component = a.component(f, &out)
	return out
}

// component is the report's component of a finding: its core component,
// minted once, or one of its own holding the subject alone.
func (a *assembly) component(f *core.Finding, written *report.Finding) report.Component {
	self := report.Positioned{Ref: written.Symbol.Ref, Name: written.Symbol.Name, Position: written.Position}
	if f.Component < 0 {
		id := a.mint()
		a.list(id, []report.Positioned{self})
		return report.Component{ID: id, Root: true, SymbolCount: 1}
	}
	comp := &a.comps[f.Component]
	id, ok := a.ids[f.Component]
	if !ok {
		id = a.mint()
		a.ids[f.Component] = id
		a.list(id, a.listing(comp))
	}
	// A declaration compiled in several configurations is one node in each,
	// and one symbol of the component.
	return report.Component{ID: id, Root: f.Root, SymbolCount: len(a.members[id]), DeletableLines: a.deletableLines(comp)}
}

// list records a component's members for a full listing.
func (a *assembly) list(id string, members []report.Positioned) {
	if a.members == nil {
		a.members = map[string][]report.Positioned{}
	}
	a.members[id] = members
}

// listing is every member of comp at its first span, named by its ref's
// last segment.
func (a *assembly) listing(comp *core.Component) []report.Positioned {
	out := make([]report.Positioned, 0, len(comp.Members))
	for _, n := range comp.Members {
		ref := a.s.res.Ref(n).Value
		at := report.Position{}
		if spans := a.s.res.Spans(n); len(spans) > 0 {
			at = report.Position{Path: spans[0].Path, Line: int(spans[0].Line), Column: int(spans[0].Column), EndLine: int(spans[0].EndLine)}
		}
		out = append(out, report.Positioned{Ref: ref, Name: nameOf(ref), Position: at})
	}
	return report.Distinct(out, report.ComparePositioned)
}

// nameOf is the last segment of a ref: what follows its last separator.
func nameOf(ref string) string {
	if i := strings.LastIndexAny(ref, "#./"); i >= 0 && i+1 < len(ref) {
		return ref[i+1:]
	}
	return ref
}

// deletableLines is the distinct lines comp's members span, none for a held
// component.
func (a *assembly) deletableLines(comp *core.Component) int {
	if comp.Held {
		return 0
	}
	var spans []report.Position
	for _, n := range comp.Members {
		for _, sp := range a.s.res.Spans(n) {
			spans = append(spans, report.Position{Path: sp.Path, Line: int(sp.Line), EndLine: int(max(sp.EndLine, sp.Line))})
		}
	}
	return report.DistinctLines(spans)
}

// fixability is the finding's: none for generated code, manual for a
// declaration no mechanical edit deletes where its kind lists manual, and
// its kind's otherwise.
func fixability(kind *vocab.Kind, f *core.Finding, generated bool) vocab.Fixability {
	switch {
	case generated:
		return vocab.None
	case f.Part == nil && !f.Deletable && kind.Fixability == vocab.Deletable && slices.Contains(kind.FindingFixabilities, vocab.Manual):
		return vocab.Manual
	}
	return kind.Fixability
}

// noRelation is every symbol kind and code whose finding no liveness
// relation decides (finding.schema.json).
var (
	noRelationKinds = []string{"case", "configured-declaration", "dependency", "edge", "file", "import", "module-directive", "parameter", "receiver", "result", "root", "statement", "store", "suppression"}
	noRelationCodes = []vocab.Code{vocab.UnusedSatisfactionAssertion, vocab.WriteOnlySymbol, vocab.UnnecessaryExport, vocab.UnnecessaryExposure, vocab.RedundantExportKeyword}
)

// relationOf is the liveness relation that decided f: reachability for a
// subject other code reaches, reference counting for one nothing does, and
// none where finding.schema.json takes none.
func relationOf(written *report.Finding, f *core.Finding) report.Relation {
	if slices.Contains(noRelationKinds, written.Symbol.Kind) || slices.Contains(noRelationCodes, written.Code) {
		return ""
	}
	if f.Referenced {
		return report.RelationReachability
	}
	return report.RelationReferenceCounting
}

// listed is items, empty rather than nil.
func listed(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

// unboundSchemaMessage is schemas.19's text of an unbound-schema note.
const unboundSchemaMessage = "no analyzed language binds a declaration of this schema file; proto.plugins names the generators that do"

// unboundNotes is one unbound-schema note per schema file no analyzed
// language binds a declaration of.
func unboundNotes(res *core.Result) []report.Note {
	files := res.UnboundSchemaFiles()
	out := make([]report.Note, 0, len(files))
	for _, path := range files {
		out = append(out, report.Note{Kind: report.NoteKindUnboundSchema, Path: path, Key: string(vocab.KeyProtoPlugins), Message: unboundSchemaMessage})
	}
	return out
}
