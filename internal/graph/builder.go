package graph

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// ErrIncomplete is the error of every refused transfer: the run fails with
// frontend-failed naming the front end and the record.
var ErrIncomplete = errors.New("incomplete graph")

// maxID is one past the last local id or string index, and the largest count
// graph.schema.json's count admits, so a fragment's counts fit its complete record.
const maxID = 1<<31 - 1

// Sink receives one front end's transfer: fragments, each closed by Complete,
// then one or more Coverage chunks, then End. It keeps every slice it
// receives, so the caller must not change one after the call.
type Sink interface {
	Fragment(*Fragment) (FragmentBuilder, error)
	Coverage([]CoverageEntry) error
	End() error
}

// FragmentBuilder receives one fragment's records. Nodes and candidates carry
// their local ids, which must follow the canonical order (graph.md "Local
// ids"); every other list is sorted by the canonical encoding. The builder
// keeps every slice it receives, so the caller must not change one after the call.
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

// Built is one complete fragment and its digest.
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
	Digest     [sha256.Size]byte
}

// Graph is one front end's complete transfer, its fragments in key order.
type Graph struct {
	Fragments []*Built
	Coverage  []CoverageEntry
}

// Builder is the Sink that checks a transfer as it arrives. After its first
// refusal every call returns that refusal again.
type Builder struct {
	err       error
	open      *fragmentBuilder
	keys      map[FragmentKey]*Built
	frontEnd  string
	graph     Graph
	coverages int
	ended     bool
}

// NewBuilder is the builder of one front end's transfer, named in its refusals.
func NewBuilder(frontEnd string) *Builder {
	return &Builder{frontEnd: frontEnd, keys: map[FragmentKey]*Built{}}
}

func (b *Builder) refuse(record, format string, args ...any) error {
	if b.err == nil {
		b.err = fmt.Errorf("%w: front end %s: %s record: %s", ErrIncomplete, b.frontEnd, record, fmt.Sprintf(format, args...))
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
	case b.coverages > 0:
		return nil, b.refuse("fragment", "after coverage")
	}
	if _, ok := b.keys[f.Key]; ok {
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

// Coverage takes one chunk of the coverage table, after every fragment.
func (b *Builder) Coverage(entries []CoverageEntry) error {
	switch {
	case b.err != nil:
		return b.err
	case b.ended:
		return b.refuse("coverage", "after end")
	case b.open != nil:
		return b.refuse("coverage", "the last fragment has no complete record")
	}
	for _, e := range entries {
		if err := checkStrs(append([]Str{e.Subject, e.Configuration, e.Class}, e.Paths...)...); err != nil {
			return b.refuse("coverage", "%v", err)
		}
		if !slices.Contains(allStates, e.State) {
			return b.refuse("coverage", "unknown state %q", e.State)
		}
		if (e.State == StateFailed) != (e.Class != Str{}) {
			return b.refuse("coverage", "a failed reading, and only one, names its class")
		}
	}
	b.coverages++
	b.graph.Coverage = append(b.graph.Coverage, entries...)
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
	case b.coverages == 0:
		return b.refuse("end", "no coverage record")
	}
	for _, f := range b.graph.Fragments {
		if err := b.remotesResolve(f); err != nil {
			return err
		}
	}
	slices.SortFunc(b.graph.Fragments, func(x, y *Built) int {
		switch {
		case x.Fragment.Key.Less(y.Fragment.Key):
			return -1
		case y.Fragment.Key.Less(x.Fragment.Key):
			return 1
		}
		return 0
	})
	b.ended = true
	return nil
}

// Graph is the transfer once End accepted it.
func (b *Builder) Graph() (*Graph, error) {
	if b.err != nil {
		return nil, b.err
	}
	if !b.ended {
		return nil, b.refuse("end", "missing")
	}
	return &b.graph, nil
}

// remotesResolve checks that every remote endpoint of f names a fragment of
// the transfer.
func (b *Builder) remotesResolve(f *Built) error {
	for i := range f.Edges {
		for _, end := range []*Endpoint{&f.Edges[i].From, &f.Edges[i].To} {
			r := end.Remote
			if r == nil {
				continue
			}
			key := FragmentKey{Language: f.Names[r.Language], Package: f.Names[r.Package], Reading: f.Names[r.Reading]}
			if _, ok := b.keys[key]; !ok {
				return b.refuse("end", "an edge of fragment %s names an unknown fragment %s", describe(f.Fragment.Key), describe(key))
			}
		}
	}
	return nil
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

func (f *fragmentBuilder) Names(first uint32, strings []Str) error {
	if err := f.check("names"); err != nil {
		return err
	}
	if int(first) != len(f.built.Names) {
		return f.b.refuse("names", "chunk starts at %d, want %d", first, len(f.built.Names))
	}
	if len(f.built.Names)+len(strings) > maxID {
		return f.b.refuse("names", "the table exceeds %d strings", maxID)
	}
	if err := checkStrs(strings...); err != nil {
		return f.b.refuse("names", "%v", err)
	}
	f.built.Names = append(f.built.Names, strings...)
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
	f.built.Nodes = append(f.built.Nodes, *n)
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

// The protocols, proto namespaces and fallback scopes of
// contract/grammar/boundary.md.
var (
	protocols       = []Str{Text("proto"), Text("edge")}
	protoNamespaces = []Str{Text("message"), Text("enum"), Text("field"), Text("value"), Text("service"), Text("rpc")}
	fallbackScopes  = []Str{Text("all"), Text("types")}
)

func (f *fragmentBuilder) boundary(bd *Boundary) error {
	switch {
	case !slices.Contains(allRoles, bd.Role):
		return f.b.refuse("edge", "unknown role %q", bd.Role)
	case bd.Role == RoleEdgeSide:
		return f.b.refuse("edge", "the host writes edge-side endpoints, never a front end")
	case (bd.Role == RoleFallback) != (bd.Scope != nil):
		return f.b.refuse("edge", "a fallback endpoint, and only one, names its scope")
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
	if bd.Scope != nil {
		if err := f.name("edge", "scope", *bd.Scope); err != nil {
			return err
		}
		if !slices.Contains(fallbackScopes, names[*bd.Scope]) {
			return f.b.refuse("edge", "fallback scope %q is not all or types", names[*bd.Scope].Value)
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
	f.built.Edges = append(f.built.Edges, *e)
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
	if err := f.facts("root", r.Gives); err != nil {
		return err
	}
	if err := f.name("root", "reason", r.Reason); err != nil {
		return err
	}
	f.built.Roots = append(f.built.Roots, *r)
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

// conditionShape is why a condition is not a conjunction of known
// predicates, each with uses exactly when it reads them, or the empty string.
func conditionShape(condition []Predicate) string {
	if len(condition) == 0 {
		return "no condition"
	}
	for _, p := range condition {
		if !slices.Contains(allOps, p.Op) {
			return fmt.Sprintf("unknown predicate %q", p.Op)
		}
		if takesUses := p.Op == OpNoUse || p.Op == OpHasUse; takesUses != (len(p.Uses) > 0) {
			return fmt.Sprintf("predicate %q takes uses only when it is no-use or has-use", p.Op)
		}
		for _, u := range p.Uses {
			if !slices.Contains(allUses, u) {
				return fmt.Sprintf("unknown use %q", u)
			}
		}
	}
	return ""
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
	for _, d := range c.Details {
		if err := f.names("candidate", "detail", d.Key, d.Value); err != nil {
			return err
		}
	}
	if reason := conditionShape(c.Condition); reason != "" {
		return f.b.refuse("candidate", "%s", reason)
	}
	if k := len(f.built.Candidates); k > 0 {
		if compareKeys(f.candidateKey(&f.built.Candidates[k-1]), f.candidateKey(c)) >= 0 {
			return f.b.refuse("candidate", "candidate %d is not after candidate %d in the canonical order", c.ID, c.ID-1)
		}
	}
	f.built.Candidates = append(f.built.Candidates, *c)
	f.counts.Candidates++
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
	f.built.Questions = append(f.built.Questions, *q)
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
	f.built.Unread = append(f.built.Unread, *u)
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
	f.built.Marks = append(f.built.Marks, *m)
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
	digest, err := canonical(f.built)
	if err != nil {
		return f.b.refuse("complete", "%v", err)
	}
	f.built.Digest = sha256.Sum256(digest)
	f.complete = true
	f.b.open = nil
	f.b.keys[f.built.Fragment.Key] = f.built
	f.b.graph.Fragments = append(f.b.graph.Fragments, f.built)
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
