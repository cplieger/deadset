package graph

import (
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// errIncomplete is the error of every refused transfer: the run fails with
// frontend-failed naming the front end and the record.
var errIncomplete = errors.New("incomplete graph")

// maxID is one past the last local id or string index, and the largest count
// graph.schema.json's count admits, so a fragment's counts fit its complete record.
const maxID = 1<<31 - 1

// Sink receives one front end's transfer: fragments, each closed by Complete,
// then the coverage chunks index 0 to total-1, then its report items, then End. It copies what it
// keeps, so a caller may reuse its buffers after each call.
type Sink interface {
	Fragment(*Fragment) (FragmentBuilder, error)
	Coverage(index, total uint32, entries []CoverageEntry) error
	Report(*ReportItem) error
	End() error
}

// FragmentBuilder receives one fragment's records. Nodes and candidates carry
// their local ids, which must follow the canonical order (graph.md "Local
// ids"); every other list is sorted by the canonical encoding. It copies what
// it keeps, so a caller may reuse its buffers after each call.
type FragmentBuilder interface {
	InputsPart(*InputsPart) error
	Names(first uint32, strings []Str) error
	Node(*Node) error
	Edge(*Edge) error
	Root(*Root) error
	Candidate(*Candidate) error
	Question(*Question) error
	Unread(*Unread) error
	Mark(*Mark) error
	Note(*Note) error
	Complete(Counts) error
}

// Built is one complete fragment.
type Built struct {
	Names      []Str
	Nodes      []Node
	Edges      []Edge
	Roots      []Root
	Candidates []Candidate
	Questions  []Question
	Unread     []Unread
	Marks      []Mark
	Notes      []Note
	Fragment   Fragment
}

// Builder is the Sink that checks a transfer as it arrives and hands each
// complete fragment to its fold, keeping none: it holds only each fragment's
// public refs and remote endpoints, for the check at End, and the coverage.
// After its first refusal every call returns that refusal again.
type Builder struct {
	err      error
	open     *fragmentBuilder
	fold     func(*Built) error
	refs     map[FragmentKey]map[Str]bool
	served   map[reading]bool
	covered  map[reading]bool
	frontEnd string
	remotes  []remoteRef
	coverage []CoverageEntry
	reported []ReportItem
	chunks   uint32
	total    uint32
	ended    bool
}

// remoteRef is a remote endpoint of a fragment: the fragment it names and the ref.
type remoteRef struct {
	from, to FragmentKey
	ref      Str
}

// reading is one package under one configuration, the key of a coverage entry.
type reading struct{ subject, configuration Str }

// NewBuilder is the builder of one front end's transfer, named in its refusals.
// fold takes each fragment once it is complete; its error refuses the transfer.
// The fragment is fold's to keep: the builder never touches it again.
func NewBuilder(frontEnd string, fold func(*Built) error) *Builder {
	return &Builder{frontEnd: frontEnd, fold: fold, refs: map[FragmentKey]map[Str]bool{}, served: map[reading]bool{}, covered: map[reading]bool{}}
}

func (b *Builder) refuse(record, format string, args ...any) error {
	if b.err == nil {
		b.err = fmt.Errorf("%w: front end %s: %s record: %s", errIncomplete, b.frontEnd, record, fmt.Sprintf(format, args...))
	}
	return b.err
}

// Fragment opens a fragment; the previous one must be complete and the key new.
func (b *Builder) Fragment(f *Fragment) (FragmentBuilder, error) {
	switch {
	case b.err != nil:
		return nil, b.err
	case b.ended:
		return nil, b.refuse("fragment", "after end")
	case b.open != nil:
		return nil, b.refuse("fragment", "the previous fragment has no complete record")
	case b.chunks > 0:
		return nil, b.refuse("fragment", "after coverage")
	}
	f = cloneFragment(f)
	if _, ok := b.refs[f.Key]; ok {
		return nil, b.refuse("fragment", "key sent twice")
	}
	if err := checkStrs(append([]Str{f.Key.Language, f.Key.Package, f.Key.Reading}, f.Configurations...)...); err != nil {
		return nil, b.refuse("fragment", "%v", err)
	}
	if len(f.Configurations) == 0 {
		return nil, b.refuse("fragment", "no configuration")
	}
	if err := checkInputs(&f.Inputs); err != nil {
		return nil, b.refuse("fragment", "%v", err)
	}
	fb := &fragmentBuilder{b: b, built: &Built{Fragment: *f}}
	b.open = fb
	return fb, nil
}

// Coverage takes chunk index of the total chunks of the coverage table, after
// every fragment. Each reading has one entry, and a loaded reading names a
// package and configuration a complete fragment of the transfer serves, a
// declared consumer's excepted: its uses may arrive as roots of target nodes.
func (b *Builder) Coverage(index, total uint32, entries []CoverageEntry) error {
	switch {
	case b.err != nil:
		return b.err
	case b.ended:
		return b.refuse("coverage", "after end")
	case b.open != nil:
		return b.refuse("coverage", "the last fragment has no complete record")
	case index != b.chunks || index >= total || (b.chunks > 0 && total != b.total):
		return b.refuse("coverage", "chunk %d of %d after %d chunks of %d", index, total, b.chunks, b.total)
	}
	for i := range entries {
		if err := b.coverageEntry(&entries[i]); err != nil {
			return err
		}
	}
	b.chunks, b.total = b.chunks+1, total
	for _, e := range entries {
		e.Paths = slices.Clone(e.Paths)
		b.coverage = append(b.coverage, e)
	}
	return nil
}

func (b *Builder) coverageEntry(e *CoverageEntry) error {
	if err := checkStrs(append([]Str{e.Subject, e.Configuration, e.Class}, e.Paths...)...); err != nil {
		return b.refuse("coverage", "%v", err)
	}
	if !slices.Contains(allStates, e.State) {
		return b.refuse("coverage", "unknown state %q", e.State)
	}
	if (e.State == StateFailed) != (e.Class != Str{}) {
		return b.refuse("coverage", "a failed reading, and only one, names its class")
	}
	key := reading{e.Subject, e.Configuration}
	if b.covered[key] {
		return b.refuse("coverage", "reading %q %q has two entries", e.Subject.Value, e.Configuration.Value)
	}
	if e.State == StateLoaded && !e.Consumer && !b.served[key] {
		return b.refuse("coverage", "reading %q %q is loaded, and no complete fragment serves it", e.Subject.Value, e.Configuration.Value)
	}
	b.covered[key] = true
	return nil
}

// Report takes one report item, after the whole coverage: exactly one of its
// members set.
func (b *Builder) Report(item *ReportItem) error {
	switch {
	case b.err != nil:
		return b.err
	case b.ended:
		return b.refuse("report", "after end")
	case b.chunks == 0 || b.chunks != b.total:
		return b.refuse("report", "before the coverage, %d of %d chunks", b.chunks, b.total)
	case item.members() != 1:
		return b.refuse("report", "%d members set, want one", item.members())
	}
	b.reported = append(b.reported, cloneReportItem(item))
	return nil
}

// End closes the transfer: coverage was sent and every remote endpoint names
// a fragment of this transfer.
func (b *Builder) End() error {
	switch {
	case b.err != nil:
		return b.err
	case b.ended:
		return b.refuse("end", "sent twice")
	case b.open != nil:
		return b.refuse("end", "the last fragment has no complete record")
	case b.chunks == 0 || b.chunks != b.total:
		return b.refuse("end", "%d of %d coverage chunks", b.chunks, b.total)
	}
	for i := range b.remotes {
		r := &b.remotes[i]
		held, ok := b.refs[r.to]
		switch {
		case !ok:
			return b.refuse("end", "an edge of fragment %s names an unknown fragment %s", describe(r.from), describe(r.to))
		case !held[r.ref]:
			return b.refuse("end", "an edge of fragment %s names ref %q, which no node of fragment %s carries", describe(r.from), r.ref.Value, describe(r.to))
		}
	}
	b.ended = true
	return nil
}

// Covered is the transfer's coverage once End accepted it.
func (b *Builder) Covered() ([]CoverageEntry, error) {
	if b.err != nil {
		return nil, b.err
	}
	if !b.ended {
		return nil, b.refuse("end", "missing")
	}
	return b.coverage, nil
}

// Reported is the transfer's report items once End accepted it.
func (b *Builder) Reported() ([]ReportItem, error) {
	if _, err := b.Covered(); err != nil {
		return nil, err
	}
	return b.reported, nil
}

// keep records f's public refs and remote endpoints for the check at End.
func (b *Builder) keep(f *Built) {
	held := make(map[Str]bool, len(f.Nodes))
	for i := range f.Nodes {
		held[f.Names[f.Nodes[i].Ref]] = true
	}
	b.refs[f.Fragment.Key] = held
	for i := range f.Edges {
		for _, end := range []*Endpoint{&f.Edges[i].From, &f.Edges[i].To} {
			if r := end.Remote; r != nil {
				to := FragmentKey{Language: f.Names[r.Language], Package: f.Names[r.Package], Reading: f.Names[r.Reading]}
				b.remotes = append(b.remotes, remoteRef{from: f.Fragment.Key, to: to, ref: f.Names[r.Ref]})
			}
		}
	}
}

func describe(k FragmentKey) string {
	return fmt.Sprintf("%q %q %q", k.Language.Value, k.Package.Value, k.Reading.Value)
}

type fragmentBuilder struct {
	b        *Builder
	built    *Built
	counts   Counts
	complete bool
}

func (f *fragmentBuilder) check(record string) error {
	switch {
	case f.b.err != nil:
		return f.b.err
	case f.complete:
		return f.b.refuse(record, "after complete")
	}
	return nil
}

func (f *fragmentBuilder) name(record, field string, n Name) error {
	if int(n) >= len(f.built.Names) {
		return f.b.refuse(record, "%s names string %d of a table of %d", field, n, len(f.built.Names))
	}
	return nil
}

func (f *fragmentBuilder) names(record, field string, ns ...Name) error {
	for _, n := range ns {
		if err := f.name(record, field, n); err != nil {
			return err
		}
	}
	return nil
}

func (f *fragmentBuilder) InputsPart(in *InputsPart) error {
	if err := f.check("inputs-part"); err != nil {
		return err
	}
	if err := checkPart(in); err != nil {
		return f.b.refuse("inputs-part", "%v", err)
	}
	have := &f.built.Fragment.Inputs
	have.Files = append(have.Files, in.Files...)
	have.Settings = append(have.Settings, in.Settings...)
	have.Dependencies = append(have.Dependencies, in.Dependencies...)
	have.Lookups = append(have.Lookups, in.Lookups...)
	f.counts.InputsParts++
	return nil
}

func (f *fragmentBuilder) Names(first uint32, table []Str) error {
	if err := f.check("names"); err != nil {
		return err
	}
	if int(first) != len(f.built.Names) {
		return f.b.refuse("names", "chunk starts at %d, want %d", first, len(f.built.Names))
	}
	if len(f.built.Names)+len(table) > maxID {
		return f.b.refuse("names", "the table exceeds %d strings", maxID)
	}
	if err := checkStrs(table...); err != nil {
		return f.b.refuse("names", "%v", err)
	}
	f.built.Names = append(f.built.Names, table...)
	f.counts.Names++
	return nil
}

// nodeKey is a node's place in the canonical order: its first span's path,
// start and end, then its kind and ref.
func (f *fragmentBuilder) nodeKey(n *Node) []Str {
	var path Str
	var start, end uint32
	if len(n.Spans) > 0 {
		path, start, end = f.built.Names[n.Spans[0].Path], n.Spans[0].Start, n.Spans[0].End
	}
	return []Str{path, offset(start), offset(end), f.built.Names[n.Kind], f.built.Names[n.Ref]}
}

// offset encodes an offset so its bytes order as the number does.
func offset(v uint32) Str {
	return Str{Value: string(binary.BigEndian.AppendUint32(nil, v)), Form: FormBytes}
}

func compareKeys(x, y []Str) int {
	for i := range x {
		switch {
		case x[i].Less(y[i]):
			return -1
		case y[i].Less(x[i]):
			return 1
		}
	}
	return 0
}

func (f *fragmentBuilder) span(record string, s *Span) error {
	if err := f.name(record, "span path", s.Path); err != nil {
		return err
	}
	if s.End < s.Start || s.Line == 0 || s.EndLine < s.Line || s.Column == 0 {
		return f.b.refuse(record, "span %d-%d at line %d to %d, column %d is not a range", s.Start, s.End, s.Line, s.EndLine, s.Column)
	}
	return nil
}

func (f *fragmentBuilder) site(record string, s *Site) error {
	if err := f.name(record, "site path", s.Path); err != nil {
		return err
	}
	if s.Line == 0 || s.Column == 0 {
		return f.b.refuse(record, "site line and column count from 1")
	}
	return nil
}

func spanLess(x, y Span, names []Str) bool {
	if names[x.Path] != names[y.Path] {
		return names[x.Path].Less(names[y.Path])
	}
	if x.Start != y.Start {
		return x.Start < y.Start
	}
	return x.End < y.End
}

func (f *fragmentBuilder) Node(n *Node) error {
	if err := f.check("node"); err != nil {
		return err
	}
	if n.ID != f.counts.Nodes || n.ID >= maxID {
		return f.b.refuse("node", "id %d, want %d", n.ID, f.counts.Nodes)
	}
	if err := f.names("node", "ref or kind", n.Ref, n.Kind); err != nil {
		return err
	}
	if err := f.nodeParts(n); err != nil {
		return err
	}
	if k := len(f.built.Nodes); k > 0 {
		if compareKeys(f.nodeKey(&f.built.Nodes[k-1]), f.nodeKey(n)) >= 0 {
			return f.b.refuse("node", "node %d is not after node %d in the canonical order", n.ID, n.ID-1)
		}
	}
	f.built.Nodes = append(f.built.Nodes, cloneNode(n))
	f.counts.Nodes++
	return nil
}

// nodeParts checks a node's spans, caps and hazards.
func (f *fragmentBuilder) nodeParts(n *Node) error {
	for i := range n.Spans {
		if err := f.span("node", &n.Spans[i]); err != nil {
			return err
		}
		if i > 0 && !spanLess(n.Spans[i-1], n.Spans[i], f.built.Names) {
			return f.b.refuse("node", "node %d's spans are not in path and offset order", n.ID)
		}
	}
	for _, c := range n.Caps {
		if err := f.names("node", "cap", c.Class, c.Row); err != nil {
			return err
		}
	}
	for _, h := range n.Hazards {
		if !slices.Contains(allHazards, h) {
			return f.b.refuse("node", "unknown hazard %q", h)
		}
	}
	return nil
}

func (f *fragmentBuilder) facts(record string, facts []Fact) error {
	for _, x := range facts {
		if !slices.Contains(allFacts, x) {
			return f.b.refuse(record, "unknown fact %q", x)
		}
	}
	return nil
}

func (f *fragmentBuilder) endpoint(e *Endpoint) error {
	forms := 0
	for _, set := range []bool{e.Node != nil, e.Remote != nil, e.Boundary != nil} {
		if set {
			forms++
		}
	}
	if forms != 1 {
		return f.b.refuse("edge", "an endpoint holds exactly one of node, remote and boundary")
	}
	switch {
	case e.Remote != nil:
		return f.names("edge", "remote", e.Remote.Language, e.Remote.Package, e.Remote.Reading, e.Remote.Ref)
	case e.Boundary != nil:
		return f.boundary(e.Boundary)
	}
	return nil
}

// The protocols, proto namespaces, fallback scopes and binding caps of
// contract/grammar/boundary.md.
var (
	protocols       = []Str{Text("proto"), Text("edge")}
	protoNamespaces = []Str{Text("message"), Text("enum"), Text("field"), Text("value"), Text("service"), Text("rpc")}
	fallbackScopes  = []Str{Text("all"), Text("types")}
	capClasses      = []Str{Text("certain"), Text("probable"), Text("possible")}
)

func (f *fragmentBuilder) boundary(bd *Boundary) error {
	switch {
	case !slices.Contains(allRoles, bd.Role):
		return f.b.refuse("edge", "unknown role %q", bd.Role)
	case bd.Role == RoleEdgeSide:
		return f.b.refuse("edge", "the host writes edge-side endpoints, never a front end")
	case (bd.Role == RoleFallback) != (bd.Scope != nil):
		return f.b.refuse("edge", "a fallback endpoint, and only one, names its scope")
	case bd.Cap != nil && bd.Role != RoleBinds:
		return f.b.refuse("edge", "only a binds endpoint names a cap")
	}
	if err := f.names("edge", "boundary", bd.Protocol, bd.Namespace, bd.Name, bd.File); err != nil {
		return err
	}
	names := f.built.Names
	protocol := names[bd.Protocol]
	switch {
	case !slices.Contains(protocols, protocol):
		return f.b.refuse("edge", "unknown protocol %q", protocol.Value)
	case protocol == Text("proto") && !slices.Contains(protoNamespaces, names[bd.Namespace]):
		return f.b.refuse("edge", "unknown proto namespace %q", names[bd.Namespace].Value)
	}
	return f.boundaryOptions(bd)
}

// boundaryOptions checks a fallback endpoint's scope and a binds endpoint's
// cap.
func (f *fragmentBuilder) boundaryOptions(bd *Boundary) error {
	names := f.built.Names
	if bd.Scope != nil {
		if err := f.name("edge", "scope", *bd.Scope); err != nil {
			return err
		}
		if !slices.Contains(fallbackScopes, names[*bd.Scope]) {
			return f.b.refuse("edge", "fallback scope %q is not all or types", names[*bd.Scope].Value)
		}
	}
	if bd.Cap != nil {
		if err := f.name("edge", "cap", *bd.Cap); err != nil {
			return err
		}
		if !slices.Contains(capClasses, names[*bd.Cap]) {
			return f.b.refuse("edge", "cap %q is not certain, probable or possible", names[*bd.Cap].Value)
		}
	}
	return nil
}

// edgeShape is why an edge's kind, tier, use and facts do not fit together,
// or the empty string.
func edgeShape(e *Edge) string {
	switch {
	case !slices.Contains(allEdgeKinds, e.Kind) || !slices.Contains(allTiers, e.Tier):
		return fmt.Sprintf("kind %q or tier %q is unknown", e.Kind, e.Tier)
	case e.Kind == EdgeTogether && (len(e.When) > 0 || len(e.Gives) > 0 || e.Use != ""):
		return "a together edge propagates nothing and has no use"
	case e.Kind == EdgeRuntime && !slices.Contains(allUses, e.Use):
		return fmt.Sprintf("a runtime edge has use %q", e.Use)
	case e.Kind == EdgeRequires && e.Use != "" && !slices.Contains(allUses, e.Use):
		return fmt.Sprintf("unknown use %q", e.Use)
	}
	return discardsShape(e)
}

// discardsShape is why an edge's discarded results do not fit it, or the
// empty string.
func discardsShape(e *Edge) string {
	switch {
	case len(e.Discards) > 0 && (e.Kind != EdgeRuntime || e.Use != UseCall):
		return "only a runtime call edge names the results it discards"
	case !slices.IsSorted(e.Discards) || len(slices.Compact(slices.Clone(e.Discards))) != len(e.Discards):
		return "an edge's discarded results are not in increasing order"
	}
	return ""
}

func (f *fragmentBuilder) Edge(e *Edge) error {
	if err := f.check("edge"); err != nil {
		return err
	}
	if err := f.endpoint(&e.From); err != nil {
		return err
	}
	if err := f.endpoint(&e.To); err != nil {
		return err
	}
	if reason := edgeShape(e); reason != "" {
		return f.b.refuse("edge", "%s", reason)
	}
	if err := f.facts("edge", e.When); err != nil {
		return err
	}
	if err := f.facts("edge", e.Gives); err != nil {
		return err
	}
	if e.Site != nil {
		if err := f.site("edge", e.Site); err != nil {
			return err
		}
	}
	if err := f.name("edge", "reason", e.Reason); err != nil {
		return err
	}
	f.built.Edges = append(f.built.Edges, cloneEdge(e))
	f.counts.Edges++
	return nil
}

func (f *fragmentBuilder) Root(r *Root) error {
	if err := f.check("root"); err != nil {
		return err
	}
	if !slices.Contains(allTiers, r.Tier) || !slices.Contains(allCallers, r.Caller) {
		return f.b.refuse("root", "tier %q or caller %q is unknown", r.Tier, r.Caller)
	}
	if (r.Caller == CallerHypothetical) == (len(r.Gives) > 0) {
		return f.b.refuse("root", "an observed root gives facts and a hypothetical root gives none")
	}
	if r.Use != "" && (r.Caller == CallerHypothetical || !slices.Contains(Uses(), r.Use)) {
		return f.b.refuse("root", "use %q is unknown, or a hypothetical root's", r.Use)
	}
	if len(r.Discards) > 0 && r.Use != UseCall {
		return f.b.refuse("root", "only a call names the results it discards")
	}
	if err := f.facts("root", r.Gives); err != nil {
		return err
	}
	if err := f.name("root", "reason", r.Reason); err != nil {
		return err
	}
	r2 := *r
	r2.Gives, r2.Discards = slices.Clone(r.Gives), slices.Clone(r.Discards)
	f.built.Roots = append(f.built.Roots, r2)
	f.counts.Roots++
	return nil
}

// candidateKey is a candidate's place in the canonical order: subject node,
// part range, site, then code.
func (f *fragmentBuilder) candidateKey(c *Candidate) []Str {
	var start, end uint32
	part := Str{}
	if c.Subject.Part != nil {
		part, start, end = Text("part"), c.Subject.Part.Start, c.Subject.Part.End
	}
	return []Str{offset(c.Subject.Node), part, offset(start), offset(end), f.built.Names[c.Site.Path], offset(c.Site.Line), offset(c.Site.Column), f.built.Names[c.Code]}
}

// useOps is every predicate over a subject's uses.
var useOps = []Op{OpNoUse, OpHasUse, OpNoOutsideUse, OpResultsDiscarded}

var (
	dead          = []Predicate{{Op: OpDead}}
	always        = []Predicate{{Op: OpAlways}}
	noOutsideUse  = []Predicate{{Op: OpNoOutsideUse}}
	unusedResults = []Predicate{{Op: OpResultsDiscarded}, {Op: OpCallersComplete}}
)

// conditions is each code's conjunction, the table of contract/grammar/graph.md
// "Conditions"; a code it lacks is decided by the host and is never a candidate.
var conditions = map[string][]Predicate{
	"DS1001": dead, "DS1002": dead, "DS1003": dead, "DS1004": dead, "DS1005": dead, "DS1006": dead,
	"DS1101": dead, "DS1102": {{Op: OpTestOnly}}, "DS1103": {{Op: OpTestOnly}, {Op: OpDead}}, "DS1104": dead,
	"DS1201": dead, "DS1202": dead, "DS1203": dead,
	"DS1301": {{Op: OpNoUse, Uses: []Use{UseCall, UseRead, UseType, UseAssert, UseDiscardResult, UseOther}}, {Op: OpHasUse, Uses: []Use{UseWrite}}},
	"DS1401": always, "DS1402": always, "DS1403": unusedResults, "DS1404": always, "DS1405": always, "DS1406": always,
	"DS1501": noOutsideUse, "DS1502": noOutsideUse, "DS1503": noOutsideUse,
	"DS1601": dead, "DS1602": dead, "DS1701": dead, "DS1702": dead,
	"DS1801": dead, "DS1802": dead, "DS1803": dead, "DS1804": dead, "DS1805": dead,
}

// conditionShape is why a candidate's condition is not its code's conjunction,
// in any order, or why a DS1103 candidate names no target; else the empty string.
func conditionShape(code Str, c *Candidate, names []Str) string {
	want, ok := conditions[code.Value]
	if !ok || code.Form != formText {
		return fmt.Sprintf("code %q is no front end's candidate", code.Value)
	}
	if !slices.EqualFunc(sortedConjunction(c.Condition), sortedConjunction(want), func(x, y Predicate) bool {
		return x.Op == y.Op && slices.Equal(x.Uses, y.Uses)
	}) {
		return fmt.Sprintf("a %s candidate's condition is not graph.md's conjunction for it", code.Value)
	}
	if slices.ContainsFunc(c.Condition, func(p Predicate) bool { return p.Result != nil && p.Op != OpResultsDiscarded }) {
		return "only results-discarded names a result"
	}
	if slices.ContainsFunc(c.Condition, func(p Predicate) bool { return p.Module && p.Op != OpNoOutsideUse }) {
		return "only no-outside-use reads module scope"
	}
	if slices.ContainsFunc(c.Condition, func(p Predicate) bool { return p.References && !slices.Contains(useOps, p.Op) }) {
		return "only a predicate over uses counts references"
	}
	if code.Value == "DS1502" && !slices.ContainsFunc(c.Condition, func(p Predicate) bool { return p.Module }) {
		return "a DS1502 candidate reads module scope"
	}
	if code.Value == "DS1103" && !slices.ContainsFunc(c.Details, func(d Detail) bool { return names[d.Key] == Text("target") }) {
		return "a DS1103 candidate names no target"
	}
	return ""
}

func sortedConjunction(condition []Predicate) []Predicate {
	out := make([]Predicate, len(condition))
	for i, p := range condition {
		out[i] = Predicate{Op: p.Op, Uses: sorted(p.Uses)}
	}
	slices.SortFunc(out, func(x, y Predicate) int { return strings.Compare(string(x.Op), string(y.Op)) })
	return out
}

func (f *fragmentBuilder) Candidate(c *Candidate) error {
	if err := f.check("candidate"); err != nil {
		return err
	}
	if c.ID != f.counts.Candidates || c.ID >= maxID {
		return f.b.refuse("candidate", "id %d, want %d", c.ID, f.counts.Candidates)
	}
	if c.Subject.Part != nil {
		if err := f.span("candidate", c.Subject.Part); err != nil {
			return err
		}
	}
	if err := f.site("candidate", &c.Site); err != nil {
		return err
	}
	if err := f.name("candidate", "code", c.Code); err != nil {
		return err
	}
	if err := f.spelling(c.Details, &c.Finding); err != nil {
		return err
	}
	if reason := conditionShape(f.built.Names[c.Code], c, f.built.Names); reason != "" {
		return f.b.refuse("candidate", "%s", reason)
	}
	if k := len(f.built.Candidates); k > 0 {
		if compareKeys(f.candidateKey(&f.built.Candidates[k-1]), f.candidateKey(c)) >= 0 {
			return f.b.refuse("candidate", "candidate %d is not after candidate %d in the canonical order", c.ID, c.ID-1)
		}
	}
	f.built.Candidates = append(f.built.Candidates, cloneCandidate(c))
	f.counts.Candidates++
	return nil
}

// spelling checks a candidate's details and finding: their names in the
// table and the finding's kind one of kinds.json's symbol kinds.
func (f *fragmentBuilder) spelling(details []Detail, s *Spelling) error {
	for _, d := range details {
		if err := f.names("candidate", "detail", d.Key, d.Value); err != nil {
			return err
		}
	}
	if err := f.names("candidate", "finding", s.Name, s.Message); err != nil {
		return err
	}
	for _, n := range []*Name{s.Parent, s.Referenced} {
		if n == nil {
			continue
		}
		if err := f.name("candidate", "finding", *n); err != nil {
			return err
		}
	}
	if !slices.Contains(vocab.SymbolKinds(), s.Kind) {
		return f.b.refuse("candidate", "finding kind %q is no symbol kind of kinds.json", s.Kind)
	}
	return nil
}

func (f *fragmentBuilder) Question(q *Question) error {
	if err := f.check("question"); err != nil {
		return err
	}
	switch q.Scope {
	case ScopeNodes:
		if len(q.Nodes) == 0 {
			return f.b.refuse("question", "a nodes question lists its nodes")
		}
	case ScopePackage, ScopeTarget, ScopeRun:
		if len(q.Nodes) > 0 {
			return f.b.refuse("question", "a %s question lists no nodes", q.Scope)
		}
	default:
		return f.b.refuse("question", "unknown scope %q", q.Scope)
	}
	if err := f.site("question", &q.Site); err != nil {
		return err
	}
	if err := f.name("question", "reason", q.Reason); err != nil {
		return err
	}
	q2 := *q
	q2.Nodes = slices.Clone(q.Nodes)
	f.built.Questions = append(f.built.Questions, q2)
	f.counts.Questions++
	return nil
}

func (f *fragmentBuilder) Unread(u *Unread) error {
	if err := f.check("unread"); err != nil {
		return err
	}
	if u.Scope != ScopePackage && u.Scope != ScopeTarget && u.Scope != ScopeRun {
		return f.b.refuse("unread", "scope %q is not package, target or run", u.Scope)
	}
	if len(u.Paths) == 0 {
		return f.b.refuse("unread", "no path")
	}
	if err := f.names("unread", "path", u.Paths...); err != nil {
		return err
	}
	if err := f.name("unread", "class", u.Class); err != nil {
		return err
	}
	u2 := *u
	u2.Paths = slices.Clone(u.Paths)
	f.built.Unread = append(f.built.Unread, u2)
	f.counts.Unread++
	return nil
}

func (f *fragmentBuilder) Mark(m *Mark) error {
	if err := f.check("mark"); err != nil {
		return err
	}
	if err := f.site("mark", &m.Record); err != nil {
		return err
	}
	if err := f.names("mark", "text, mechanism or reason", m.Text, m.Mechanism, m.Reason); err != nil {
		return err
	}
	if err := f.names("mark", "code", m.Codes...); err != nil {
		return err
	}
	if m.Written != nil {
		if err := f.name("mark", "written", *m.Written); err != nil {
			return err
		}
	}
	m2 := *m
	m2.Codes, m2.Nodes, m2.Candidates = slices.Clone(m.Codes), slices.Clone(m.Nodes), slices.Clone(m.Candidates)
	m2.Written = clonePtr(m.Written)
	f.built.Marks = append(f.built.Marks, m2)
	f.counts.Marks++
	return nil
}

func (f *fragmentBuilder) Note(n *Note) error {
	if err := f.check("note"); err != nil {
		return err
	}
	if err := f.names("note", "code, path or text", n.Code, n.Path, n.Text); err != nil {
		return err
	}
	f.built.Notes = append(f.built.Notes, *n)
	f.counts.Notes++
	return nil
}

// Complete closes the fragment: the counts must equal what arrived and every
// local id a record names must be a node or candidate of the fragment.
func (f *fragmentBuilder) Complete(want Counts) error {
	if err := f.check("complete"); err != nil {
		return err
	}
	if want != f.counts {
		return f.b.refuse("complete", "counts %+v, received %+v", want, f.counts)
	}
	if err := f.localIDs(); err != nil {
		return err
	}
	// The canonical encoding refuses two equal records of one type, so the
	// counts count distinct records; nothing in this build reads its digest.
	if _, err := canonical(f.built); err != nil {
		return f.b.refuse("complete", "%v", err)
	}
	f.complete = true
	f.b.open = nil
	f.b.keep(f.built)
	for _, c := range f.built.Fragment.Configurations {
		f.b.served[reading{f.built.Fragment.Key.Package, c}] = true
	}
	built := f.built
	f.built = nil
	if err := f.b.fold(built); err != nil {
		return f.b.refuse("complete", "%v", err)
	}
	return nil
}

func (f *fragmentBuilder) localIDs() error {
	nodes, candidates := f.counts.Nodes, f.counts.Candidates
	check := func(record, what string, limit uint32, ids ...uint32) error {
		for _, id := range ids {
			if id >= limit {
				return f.b.refuse(record, "names %s %d of %d", what, id, limit)
			}
		}
		return nil
	}
	var refs []func() error
	for i := range f.built.Nodes {
		n := &f.built.Nodes[i]
		refs = append(refs, func() error { return check("node", "node", nodes, append(optional(n.Owner), n.Dependents...)...) })
	}
	for i := range f.built.Edges {
		e := &f.built.Edges[i]
		refs = append(refs, func() error {
			return check("edge", "node", nodes, append(optional(e.From.Node), optional(e.To.Node)...)...)
		})
	}
	for _, r := range f.built.Roots {
		refs = append(refs, func() error { return check("root", "node", nodes, r.Node) })
	}
	for i := range f.built.Candidates {
		c := &f.built.Candidates[i]
		refs = append(refs, func() error { return check("candidate", "node", nodes, c.Subject.Node) })
	}
	for i := range f.built.Questions {
		q := &f.built.Questions[i]
		refs = append(refs, func() error { return check("question", "node", nodes, q.Nodes...) })
	}
	for i := range f.built.Marks {
		m := &f.built.Marks[i]
		refs = append(refs,
			func() error { return check("mark", "node", nodes, m.Nodes...) },
			func() error { return check("mark", "candidate", candidates, m.Candidates...) })
	}
	for _, ref := range refs {
		if err := ref(); err != nil {
			return err
		}
	}
	return nil
}

// optional is the id p points at, or none.
func optional(p *uint32) []uint32 {
	if p == nil {
		return nil
	}
	return []uint32{*p}
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

func checkInputs(in *Inputs) error {
	if err := checkStrs(append([]Str{in.FrontEnd, in.Conventions}, in.Rows...)...); err != nil {
		return err
	}
	return checkPart(&in.InputsPart)
}

func checkPart(in *InputsPart) error {
	var strs []Str
	for _, d := range slices.Concat(in.Files, in.Dependencies) {
		if !sha256Hex.MatchString(d.SHA256) {
			return fmt.Errorf("inputs: %q is not a hex sha256", d.SHA256)
		}
		strs = append(strs, d.Path)
	}
	for _, s := range in.Settings {
		strs = append(strs, s.Key, s.Value)
	}
	for _, l := range in.Lookups {
		strs = append(strs, l.Kind, l.Path, l.Outcome)
	}
	return checkStrs(strs...)
}

func checkStrs(strs ...Str) error {
	for _, s := range strs {
		if err := s.valid(); err != nil {
			return err
		}
	}
	return nil
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneFragment(f *Fragment) *Fragment {
	c := *f
	c.Configurations = slices.Clone(f.Configurations)
	in := &c.Inputs
	in.Rows, in.Files, in.Settings = slices.Clone(in.Rows), slices.Clone(in.Files), slices.Clone(in.Settings)
	in.Dependencies, in.Lookups = slices.Clone(in.Dependencies), slices.Clone(in.Lookups)
	return &c
}

func cloneNode(p *Node) Node {
	n := *p
	n.Owner = clonePtr(n.Owner)
	n.Spans, n.Caps, n.Hazards, n.Dependents = slices.Clone(n.Spans), slices.Clone(n.Caps), slices.Clone(n.Hazards), slices.Clone(n.Dependents)
	return n
}

func cloneEndpoint(e Endpoint) Endpoint {
	e.Node, e.Remote = clonePtr(e.Node), clonePtr(e.Remote)
	if e.Boundary != nil {
		e.Boundary = clonePtr(e.Boundary)
		e.Boundary.Scope = clonePtr(e.Boundary.Scope)
		e.Boundary.Cap = clonePtr(e.Boundary.Cap)
	}
	return e
}

func cloneEdge(p *Edge) Edge {
	e := *p
	e.Site, e.From, e.To = clonePtr(e.Site), cloneEndpoint(e.From), cloneEndpoint(e.To)
	e.When, e.Gives, e.Discards = slices.Clone(e.When), slices.Clone(e.Gives), slices.Clone(e.Discards)
	return e
}

func cloneCandidate(p *Candidate) Candidate {
	c := *p
	c.Subject.Part, c.Details = clonePtr(c.Subject.Part), slices.Clone(c.Details)
	d := &c.Finding.Details
	c.Finding.Parent, c.Finding.Referenced = clonePtr(c.Finding.Parent), clonePtr(c.Finding.Referenced)
	c.Finding.Exported, d.NameLiteral = clonePtr(c.Finding.Exported), clonePtr(d.NameLiteral)
	d.Implementations, d.WritePositions = slices.Clone(d.Implementations), slices.Clone(d.WritePositions)
	c.Condition = slices.Clone(c.Condition)
	for i := range c.Condition {
		c.Condition[i].Uses, c.Condition[i].Result = slices.Clone(c.Condition[i].Uses), clonePtr(c.Condition[i].Result)
	}
	return c
}

// cloneReportItem is a copy of item sharing no memory with it.
func cloneReportItem(item *ReportItem) ReportItem {
	c := *item
	c.Target, c.Loaded, c.Unavailable, c.ExcludedByCgo = clonePtr(c.Target), clonePtr(c.Loaded), clonePtr(c.Unavailable), clonePtr(c.ExcludedByCgo)
	c.TestFileRule, c.TypeErrorSkip, c.Note, c.Question, c.Convention = clonePtr(c.TestFileRule), clonePtr(c.TypeErrorSkip), clonePtr(c.Note), clonePtr(c.Question), clonePtr(c.Convention)
	c.Unmatched = clonePtr(c.Unmatched)
	if c.Configuration = clonePtr(c.Configuration); c.Configuration != nil {
		c.Configuration.Platform = clonePlatform(c.Configuration.Platform)
	}
	if c.NotBuilt = clonePtr(c.NotBuilt); c.NotBuilt != nil {
		c.NotBuilt.Platform = clonePlatform(c.NotBuilt.Platform)
	}
	return c
}

func clonePlatform(p *report.Platform) *report.Platform {
	if p = clonePtr(p); p != nil {
		p.Tags = slices.Clone(p.Tags)
	}
	return p
}
