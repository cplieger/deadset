package core

import (
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// tf is one fragment a test writes: its nodes take spans in the order they
// are added, so the order they are added in is the canonical one.
type tf struct {
	key        graph.FragmentKey
	configs    []graph.Str
	idx        map[string]graph.Name
	names      []graph.Str
	nodes      []graph.Node
	edges      []graph.Edge
	roots      []graph.Root
	cands      []graph.Candidate
	questions  []graph.Question
	unread     []graph.Unread
	marks      []graph.Mark
	notes      []graph.Note
	coverage   []graph.CoverageEntry
	module     string
	noCoverage bool
}

func newTF(lang, pkg, reading string) *tf {
	return &tf{
		key:     graph.FragmentKey{Language: graph.Text(lang), Package: graph.Text(pkg), Reading: graph.Text(reading)},
		configs: []graph.Str{graph.Text(reading)}, idx: map[string]graph.Name{},
	}
}

func (f *tf) n(s string) graph.Name {
	if i, ok := f.idx[s]; ok {
		return i
	}
	f.names = append(f.names, graph.Text(s))
	f.idx[s] = graph.Name(len(f.names) - 1)
	return f.idx[s]
}

// node adds a reportable function node carrying ref.
func (f *tf) node(ref string, opts ...func(*graph.Node)) uint32 {
	id := uint32(len(f.nodes))
	n := graph.Node{
		ID: id, Ref: f.n(ref), Kind: f.n("function"), Reportable: true,
		Spans: []graph.Span{{Path: f.n("a.go"), Start: 10 * id, End: 10*id + 5, Line: id + 1, EndLine: id + 1, Column: 1}},
	}
	for _, o := range opts {
		o(&n)
	}
	f.nodes = append(f.nodes, n)
	return id
}

func inTest(n *graph.Node) { n.Test = true }

// edge adds a runtime call edge at tier caller that passes every fact on.
func (f *tf) edge(from, to uint32, opts ...func(*graph.Edge)) {
	e := graph.Edge{From: graph.Local(from), To: graph.Local(to), Kind: graph.EdgeRuntime, Use: graph.UseCall, Tier: graph.TierCaller, Reason: f.n("reference")}
	for _, o := range opts {
		o(&e)
	}
	f.edges = append(f.edges, e)
}

// remote adds a call edge from a local node to ref in another fragment.
func (f *tf) remote(from uint32, to *tf, ref string, opts ...func(*graph.Edge)) {
	e := graph.Edge{
		From: graph.Local(from), Kind: graph.EdgeRuntime, Use: graph.UseCall, Tier: graph.TierCaller, Reason: f.n("reference"),
		To: graph.Endpoint{Remote: &graph.Remote{Language: f.n(to.key.Language.Value), Package: f.n(to.key.Package.Value), Reading: f.n(to.key.Reading.Value), Ref: f.n(ref)}},
	}
	for _, o := range opts {
		o(&e)
	}
	f.edges = append(f.edges, e)
}

// with makes an edge of f wait on node at of fragment to as well.
func (f *tf) with(to *tf, at uint32) func(*graph.Edge) {
	end := graph.Local(at)
	if to != f {
		end = graph.Endpoint{Remote: &graph.Remote{
			Language: f.n(to.key.Language.Value), Package: f.n(to.key.Package.Value), Reading: f.n(to.key.Reading.Value),
			Ref: f.n(to.names[to.nodes[at].Ref].Value),
		}}
	}
	return func(e *graph.Edge) { e.With = append(e.With, end) }
}

func use(u graph.Use) func(*graph.Edge)       { return func(e *graph.Edge) { e.Use = u } }
func tier(t graph.Tier) func(*graph.Edge)     { return func(e *graph.Edge) { e.Tier = t } }
func when(fs ...graph.Fact) func(*graph.Edge) { return func(e *graph.Edge) { e.When = fs } }
func gives(fs ...graph.Fact) func(*graph.Edge) {
	return func(e *graph.Edge) { e.Gives = fs }
}

// root roots n at tier with an observed caller.
func (f *tf) root(n uint32, t graph.Tier, fs ...graph.Fact) {
	f.roots = append(f.roots, graph.Root{Node: n, Tier: t, Caller: graph.CallerObserved, Gives: fs, Reason: f.n("main")})
}

// library marks n as exposed surface.
func (f *tf) library(n uint32) {
	f.roots = append(f.roots, graph.Root{Node: n, Tier: graph.TierCaller, Caller: graph.CallerHypothetical, Reason: f.n("library-api")})
}

// cand adds a candidate on n with code's conjunction; candidates are added in
// node order.
func (f *tf) cand(n uint32, code string, details ...string) uint32 {
	id := uint32(len(f.cands))
	c := graph.Candidate{ID: id, Subject: graph.Subject{Node: n}, Code: f.n(code), Site: graph.Site{Path: f.n("a.go"), Line: n + 1, Column: 1}}
	c.Finding = graph.Spelling{Kind: "function", Name: f.n(code), EndLine: n + 1, Message: f.n(code + " finding")}
	c.Condition = slices.Clone(conditionsOf[code])
	for i := 0; i+1 < len(details); i += 2 {
		c.Details = append(c.Details, graph.Detail{Key: f.n(details[i]), Value: f.n(details[i+1])})
	}
	f.cands = append(f.cands, c)
	return id
}

// conditionsOf is graph.md's conjunction of the codes the tests use.
var conditionsOf = map[string][]graph.Predicate{
	"DS1001": {{Op: graph.OpDead}},
	"DS1602": {{Op: graph.OpDead}},
	"DS1002": {{Op: graph.OpDead}},
	"DS1003": {{Op: graph.OpDead}},
	"DS1102": {{Op: graph.OpTestOnly}},
	"DS1103": {{Op: graph.OpTestOnly}, {Op: graph.OpDead}},
	"DS1201": {{Op: graph.OpDead}},
	"DS1401": {{Op: graph.OpAlways}},
	"DS1301": {{Op: graph.OpNoUse, Uses: []graph.Use{graph.UseCall, graph.UseRead, graph.UseType, graph.UseAssert, graph.UseDiscardResult, graph.UseOther}}, {Op: graph.OpHasUse, Uses: []graph.Use{graph.UseWrite}}},
	"DS1403": {{Op: graph.OpResultsDiscarded}, {Op: graph.OpCallersComplete}},
	"DS1501": {{Op: graph.OpNoOutsideUse}},
	"DS1502": {{Op: graph.OpNoOutsideUse, Module: true}},
}

func (f *tf) question(nodes ...uint32) {
	q := graph.Question{Scope: graph.ScopeNodes, Nodes: nodes, Site: graph.Site{Path: f.n("a.go"), Line: 1, Column: 1}, Reason: f.n("computed-name")}
	if len(nodes) == 0 {
		q.Scope = graph.ScopePackage
	}
	f.questions = append(f.questions, q)
}

func (f *tf) mark(exact bool, nodes, cands []uint32, codes ...string) {
	m := graph.Mark{
		Exact: exact, Nodes: nodes, Candidates: cands, Record: graph.Site{Path: f.n("a.go"), Line: 1, Column: 1},
		Text: f.n("deadset:ignore"), Mechanism: f.n("inline"), Reason: f.n("kept"),
	}
	for _, c := range codes {
		m.Codes = append(m.Codes, f.n(c))
	}
	f.marks = append(f.marks, m)
}

// send writes the fragments through one builder per language into c, in the
// order given, and gives c each language's coverage: each fragment's own
// entries, or loaded for its package in each configuration.
func send(t *testing.T, c *Core, frags ...*tf) {
	t.Helper()
	var langs []string
	byLang := map[string][]*tf{}
	for _, f := range frags {
		l := f.key.Language.Value
		if _, ok := byLang[l]; !ok {
			langs = append(langs, l)
		}
		byLang[l] = append(byLang[l], f)
	}
	for _, l := range langs {
		b := graph.NewBuilder(l, c.Fold)
		var cov []graph.CoverageEntry
		seen := map[[2]string]bool{}
		for _, f := range byLang[l] {
			sendOne(t, b, f)
			cov = append(cov, f.coverage...)
			if f.noCoverage || len(f.coverage) > 0 {
				continue
			}
			for _, cfg := range f.configs {
				if k := [2]string{f.key.Package.Value, cfg.Value}; !seen[k] {
					seen[k] = true
					cov = append(cov, graph.CoverageEntry{Subject: f.key.Package, Configuration: cfg, State: graph.StateLoaded})
				}
			}
		}
		if err := b.Coverage(0, 1, cov); err != nil {
			t.Fatal(err)
		}
		if err := b.End(); err != nil {
			t.Fatal(err)
		}
		entries, err := b.Covered()
		if err != nil {
			t.Fatal(err)
		}
		c.Coverage(l, entries)
	}
}

func sendOne(t *testing.T, b *graph.Builder, f *tf) {
	t.Helper()
	fb, err := b.Fragment(&graph.Fragment{Key: f.key, Configurations: f.configs, Module: graph.Text(f.module)})
	if err != nil {
		t.Fatal(err)
	}
	counts := graph.Counts{Names: 1}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(fb.Names(0, f.names))
	for i := range f.nodes {
		check(fb.Node(&f.nodes[i]))
		counts.Nodes++
	}
	for i := range f.edges {
		check(fb.Edge(&f.edges[i]))
		counts.Edges++
	}
	for i := range f.roots {
		check(fb.Root(&f.roots[i]))
		counts.Roots++
	}
	for i := range f.cands {
		check(fb.Candidate(&f.cands[i]))
		counts.Candidates++
	}
	for i := range f.questions {
		check(fb.Question(&f.questions[i]))
		counts.Questions++
	}
	for i := range f.unread {
		check(fb.Unread(&f.unread[i]))
		counts.Unread++
	}
	for i := range f.marks {
		check(fb.Mark(&f.marks[i]))
		counts.Marks++
	}
	for i := range f.notes {
		check(fb.Note(&f.notes[i]))
		counts.Notes++
	}
	check(fb.Complete(counts))
}

// solve folds the fragments into a new core and solves it.
func solve(t *testing.T, frags ...*tf) *Result {
	t.Helper()
	c := New()
	send(t, c, frags...)
	r, err := c.Solve()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// liveRef reports whether ref is live in the unmarked view.
func liveRef(r *Result, ref string) bool { return r.Live(graph.Text(ref)) }

// published is the unmarked view's answer for the candidate of code on ref.
func published(t *testing.T, r *Result, code, ref string) (unmarked, marked bool) {
	t.Helper()
	for _, f := range r.Findings() {
		if f.Code == code && f.Ref.Value == ref {
			return f.Published, f.Marked
		}
	}
	t.Fatalf("no %s candidate on %s", code, ref)
	return false, false
}

// holding is the tier node n of ref holds fact at, or "" when it holds none.
func holding(r *Result, ref string, fact graph.Fact) graph.Tier {
	for _, n := range r.Nodes(graph.Text(ref)) {
		for _, h := range r.Holds(r.fate(n)) {
			if h.Fact == fact {
				return h.Tier
			}
		}
	}
	return ""
}
