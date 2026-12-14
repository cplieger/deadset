package graph

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/report"
)

// fixture is one fragment's records, sent through a builder in the order given.
type fixture struct {
	fragment   Fragment
	names      []Str
	nodes      []Node
	edges      []Edge
	roots      []Root
	candidates []Candidate
	questions  []Question
	unread     []Unread
	marks      []Mark
	notes      []Note
}

const zeros = "0000000000000000000000000000000000000000000000000000000000000000"

// sample is a fragment of two functions, a call between them, a root and a
// candidate on the callee. names must hold every string the records index.
//
//go:fix inline
func sample(names []string) fixture {
	idx := map[string]Name{}
	strs := make([]Str, len(names))
	for i, n := range names {
		idx[n] = Name(i)
		strs[i] = Text(n)
	}
	span := func(start, end, line uint32) []Span {
		return []Span{{Path: idx["a.go"], Start: start, End: end, Line: line, EndLine: line, Column: 1}}
	}
	return fixture{
		fragment: Fragment{
			Key:            FragmentKey{Language: Text("go"), Package: Text("example.com/a"), Reading: Text("linux/amd64")},
			Configurations: []Str{Text("linux/amd64")},
			Inputs: Inputs{
				FrontEnd: Text("devel+abc"), Conventions: Text("1"),
				InputsPart: InputsPart{Files: []FileDigest{{Path: Text("a.go"), SHA256: zeros}}},
			},
		},
		names: strs,
		nodes: []Node{
			{ID: 0, Ref: idx["go://example.com/a#main"], Kind: idx["function"], Spans: span(10, 40, 2), Reportable: true},
			{ID: 1, Ref: idx["go://example.com/a#helper"], Kind: idx["function"], Spans: span(50, 90, 6), Reportable: true},
		},
		edges: []Edge{
			{
				From: Local(0), To: Local(1), Kind: EdgeRuntime, Use: UseCall, Tier: TierCaller, Gives: []Fact{FactReached}, Reason: idx["reference"],
				Site: &Site{Path: idx["a.go"], Line: 3, Column: 2},
			},
			{From: Local(1), To: Local(0), Kind: EdgeRequires, Tier: TierCaller, When: []Fact{FactReached}, Gives: []Fact{FactReached, FactTest}, Reason: idx["reference"]},
		},
		roots: []Root{
			{Node: 0, Gives: []Fact{FactReached}, Tier: TierCaller, Caller: CallerObserved, Reason: idx["main"]},
			{Node: 1, Tier: TierExemption, Caller: CallerHypothetical, Reason: idx["library-api"]},
		},
		candidates: []Candidate{
			{
				ID: 0, Subject: Subject{Node: 1}, Code: idx["DS1002"], Site: Site{Path: idx["a.go"], Line: 6, Column: 6},
				Condition: []Predicate{{Op: OpDead}},
				Finding:   Spelling{Kind: "function", Name: idx["helper"], EndLine: 8, Message: idx["function helper is never used"]},
			},
		},
		notes: []Note{
			{Code: idx["n2"], Path: idx["a.go"], Text: idx["second"]},
			{Code: idx["n1"], Path: idx["a.go"], Text: idx["first"]},
		},
		marks: []Mark{{
			Record: Site{Path: idx["a.go"], Line: 5, Column: 1}, Text: idx["main"], Mechanism: idx["inline"], Reason: idx["reference"],
			Codes: []Name{idx["DS1002"], idx["n1"]}, Exact: true, Nodes: []uint32{1},
		}},
	}
}

var sampleNames = []string{"a.go", "go://example.com/a#main", "go://example.com/a#helper", "function", "reference", "main", "library-api", "DS1002", "n1", "n2", "first", "second", "inline", "helper", "function helper is never used"}

// transfer is what a collecting builder's fold received, and its coverage.
type transfer struct {
	Fragments []*Built
	Coverage  []CoverageEntry
}

// collecting is a builder whose fold keeps every fragment in got.
func collecting() (b *Builder, got *transfer) {
	got = &transfer{}
	return NewBuilder("test", func(f *Built) error { got.Fragments = append(got.Fragments, f); return nil }), got
}

// newBuilder is a builder whose fold keeps nothing.
func newBuilder() *Builder { return NewBuilder("test", func(*Built) error { return nil }) }

// send writes f into a fresh builder, completes it with its own counts, and
// ends the transfer.
func send(t *testing.T, f fixture, chunk int) (*transfer, error) {
	t.Helper()
	b, got := collecting()
	fb, err := b.Fragment(&f.fragment)
	if err != nil {
		return nil, err
	}
	var counts Counts
	for first := 0; first < len(f.names); first += chunk {
		end := min(first+chunk, len(f.names))
		if err := fb.Names(uint32(first), f.names[first:end]); err != nil {
			return nil, err
		}
		counts.Names++
	}
	steps := []func() error{}
	for _, n := range f.nodes {
		steps = append(steps, func() error { counts.Nodes++; return fb.Node(&n) })
	}
	for _, e := range f.edges {
		steps = append(steps, func() error { counts.Edges++; return fb.Edge(&e) })
	}
	for _, r := range f.roots {
		steps = append(steps, func() error { counts.Roots++; return fb.Root(&r) })
	}
	for _, c := range f.candidates {
		steps = append(steps, func() error { counts.Candidates++; return fb.Candidate(&c) })
	}
	for _, q := range f.questions {
		steps = append(steps, func() error { counts.Questions++; return fb.Question(&q) })
	}
	for _, u := range f.unread {
		steps = append(steps, func() error { counts.Unread++; return fb.Unread(&u) })
	}
	for _, m := range f.marks {
		steps = append(steps, func() error { counts.Marks++; return fb.Mark(&m) })
	}
	for _, n := range f.notes {
		steps = append(steps, func() error { counts.Notes++; return fb.Note(&n) })
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	if err := fb.Complete(counts); err != nil {
		return nil, err
	}
	if err := b.Coverage(0, 1, []CoverageEntry{{Subject: Text("example.com/a"), Configuration: Text("linux/amd64"), State: StateLoaded}}); err != nil {
		return nil, err
	}
	if err := b.End(); err != nil {
		return nil, err
	}
	cov, err := b.Covered()
	got.Coverage = cov
	return got, err
}

func TestABuilderAcceptsACompleteTransfer(t *testing.T) {
	t.Parallel()
	g, err := send(t, sample(sampleNames), 4)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(g.Fragments) != 1 || len(g.Fragments[0].Nodes) != 2 || len(g.Coverage) != 1 {
		t.Fatalf("graph holds %d fragments and %d coverage entries, want 1 and 1", len(g.Fragments), len(g.Coverage))
	}
}

// reversed is f discovered in the opposite order: its string table, edges,
// roots, notes and every list field reversed. Node and candidate ids are the
// canonical order, so they stay.
func reversed(f fixture) fixture {
	n := len(f.names)
	remap := func(x Name) Name { return Name(n - 1 - int(x)) }
	out := f
	out.names = make([]Str, n)
	for i, s := range f.names {
		out.names[n-1-i] = s
	}
	out.nodes = nil
	for _, nd := range f.nodes {
		nd.Ref, nd.Kind = remap(nd.Ref), remap(nd.Kind)
		nd.Spans = append([]Span(nil), nd.Spans...)
		for i := range nd.Spans {
			nd.Spans[i].Path = remap(nd.Spans[i].Path)
		}
		out.nodes = append(out.nodes, nd)
	}
	out.edges = nil
	for _, e := range slices.Backward(f.edges) {
		e.Reason = remap(e.Reason)
		if e.Site != nil {
			s := *e.Site
			s.Path = remap(s.Path)
			e.Site = &s
		}
		e.Gives = reverse(e.Gives)
		out.edges = append(out.edges, e)
	}
	out.roots = nil
	for _, r := range slices.Backward(f.roots) {
		r.Reason = remap(r.Reason)
		out.roots = append(out.roots, r)
	}
	out.candidates = nil
	for _, c := range f.candidates {
		c.Code, c.Site.Path = remap(c.Code), remap(c.Site.Path)
		c.Finding.Name, c.Finding.Message = remap(c.Finding.Name), remap(c.Finding.Message)
		out.candidates = append(out.candidates, c)
	}
	out.marks = nil
	for _, m := range f.marks {
		m.Record.Path, m.Text, m.Mechanism, m.Reason = remap(m.Record.Path), remap(m.Text), remap(m.Mechanism), remap(m.Reason)
		codes := []Name{}
		for _, v := range slices.Backward(m.Codes) {
			codes = append(codes, remap(v))
		}
		m.Codes = codes
		out.marks = append(out.marks, m)
	}
	out.notes = nil
	for _, nt := range slices.Backward(f.notes) {
		nt.Code, nt.Path, nt.Text = remap(nt.Code), remap(nt.Path), remap(nt.Text)
		out.notes = append(out.notes, nt)
	}
	return out
}

func reverse[T any](s []T) []T {
	out := make([]T, 0, len(s))
	for _, v := range slices.Backward(s) {
		out = append(out, v)
	}
	return out
}

// digestOf is a fragment's digest: the SHA-256 of its canonical encoding
// (graph.md "Digest").
func digestOf(t *testing.T, b *Built) [sha256.Size]byte {
	t.Helper()
	data, err := canonical(b)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(data)
}

func TestTwoDiscoveryOrdersGiveOneDigest(t *testing.T) {
	t.Parallel()
	f := sample(sampleNames)
	first, err := send(t, f, 3)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	second, err := send(t, reversed(f), 5)
	if err != nil {
		t.Fatalf("send reversed: %v", err)
	}
	if digestOf(t, first.Fragments[0]) != digestOf(t, second.Fragments[0]) {
		a, _ := canonical(first.Fragments[0])
		b, _ := canonical(second.Fragments[0])
		t.Fatalf("digests differ across discovery orders:\n%s\n%s", a, b)
	}
}

// TestTheCanonicalEncodingIsPinned holds the sample's canonical bytes and
// digest to testdata/sample.canonical.json, so a second implementation of
// graph.md "Digest" can be checked byte for byte.
func TestTheCanonicalEncodingIsPinned(t *testing.T) {
	t.Parallel()
	g, err := send(t, sample(sampleNames), 4)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "sample.canonical.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := canonical(g.Fragments[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, bytes.TrimSuffix(want, []byte("\n"))) {
		t.Errorf("canonical encoding\n%s\nwant\n%s", got, want)
	}
	if digest := digestOf(t, g.Fragments[0]); hex.EncodeToString(digest[:]) != "bbf4cd2d758e5d9770afbf557f1ca53cf0bff49a3de1147d31eedeff6b25c7a0" {
		t.Errorf("digest %x", digest)
	}
}

func TestADigestMovesWithEveryRecordAndStringForm(t *testing.T) {
	t.Parallel()
	base, err := send(t, sample(sampleNames), 4)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	changes := map[string]func(*fixture){
		"an edge's use":     func(f *fixture) { f.edges[0].Use = UseRead },
		"a root's tier":     func(f *fixture) { f.roots[0].Tier = TierMark },
		"a node's test bit": func(f *fixture) { f.nodes[1].Test = true },
		"a dropped note":    func(f *fixture) { f.notes = f.notes[:1] },
		"an input file":     func(f *fixture) { f.fragment.Inputs.Files[0].SHA256 = strings.Repeat("1", 64) },
		"a byte name":       func(f *fixture) { f.names[11] = Str{Value: "second\xff", Form: FormBytes} },
		"a utf16 name":      func(f *fixture) { f.names[11] = Str{Value: "\x00s\xd8\x00", Form: FormUTF16} },
	}
	for name, change := range changes {
		f := sample(sampleNames)
		f.fragment.Inputs.Files = append([]FileDigest(nil), f.fragment.Inputs.Files...)
		change(&f)
		g, err := send(t, f, 4)
		if err != nil {
			t.Errorf("%s: send: %v", name, err)
			continue
		}
		if digestOf(t, g.Fragments[0]) == digestOf(t, base.Fragments[0]) {
			t.Errorf("%s leaves the digest unchanged", name)
		}
	}
}

func TestABuilderRefusesAnIncompleteOrMisorderedTransfer(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*testing.T) error{
		"a node out of canonical order": func(t *testing.T) error {
			f := sample(sampleNames)
			f.nodes[0].Spans, f.nodes[1].Spans = f.nodes[1].Spans, f.nodes[0].Spans
			_, err := send(t, f, 4)
			return err
		},
		"a node id skipped": func(t *testing.T) error {
			f := sample(sampleNames)
			f.nodes[1].ID = 2
			_, err := send(t, f, 4)
			return err
		},
		"an edge to a node outside the fragment": func(t *testing.T) error {
			f := sample(sampleNames)
			f.edges[0].To = Local(7)
			_, err := send(t, f, 4)
			return err
		},
		"a name index outside the table": func(t *testing.T) error {
			f := sample(sampleNames)
			f.roots[0].Reason = 99
			_, err := send(t, f, 4)
			return err
		},
		"a together edge that gives a fact": func(t *testing.T) error {
			f := sample(sampleNames)
			f.edges[1].Kind = EdgeTogether
			_, err := send(t, f, 4)
			return err
		},
		"a hypothetical root that gives a fact": func(t *testing.T) error {
			f := sample(sampleNames)
			f.roots[1].Gives = []Fact{FactReached}
			_, err := send(t, f, 4)
			return err
		},
		"a candidate with no condition": func(t *testing.T) error {
			f := sample(sampleNames)
			f.candidates[0].Condition = nil
			_, err := send(t, f, 4)
			return err
		},
		"a mark binding an unknown candidate": func(t *testing.T) error {
			f := sample(sampleNames)
			f.marks[0].Candidates = []uint32{3}
			_, err := send(t, f, 4)
			return err
		},
		"a text string that is a lone surrogate": func(t *testing.T) error {
			f := sample(sampleNames)
			f.names[11] = Str{Value: "\xed\xa0\x80"}
			_, err := send(t, f, 4)
			return err
		},
		"a names chunk out of order": func(t *testing.T) error {
			b := newBuilder()
			fb, err := b.Fragment(new(sample(sampleNames).fragment))
			if err != nil {
				return nil
			}
			return fb.Names(2, []Str{Text("x")})
		},
		"complete counts that differ": func(t *testing.T) error {
			b := newBuilder()
			fb, err := b.Fragment(new(sample(sampleNames).fragment))
			if err != nil {
				return nil
			}
			return fb.Complete(Counts{Nodes: 1})
		},
		"a record after complete": func(t *testing.T) error {
			b := newBuilder()
			fb, _ := b.Fragment(new(sample(sampleNames).fragment))
			if err := fb.Complete(Counts{}); err != nil {
				return nil
			}
			return fb.Names(0, []Str{Text("x")})
		},
		"a fragment before the last is complete": func(t *testing.T) error {
			b := newBuilder()
			f := sample(sampleNames).fragment
			_, _ = b.Fragment(&f)
			f.Key.Package = Text("example.com/b")
			_, err := b.Fragment(&f)
			return err
		},
		"one key sent twice": func(t *testing.T) error {
			b := newBuilder()
			f := sample(sampleNames).fragment
			fb, _ := b.Fragment(&f)
			if err := fb.Complete(Counts{}); err != nil {
				return nil
			}
			_, err := b.Fragment(&f)
			return err
		},
		"end with no coverage": func(t *testing.T) error {
			b := newBuilder()
			fb, _ := b.Fragment(new(sample(sampleNames).fragment))
			if err := fb.Complete(Counts{}); err != nil {
				return nil
			}
			return b.End()
		},
		"end while a fragment is open": func(t *testing.T) error {
			b := newBuilder()
			_, _ = b.Fragment(new(sample(sampleNames).fragment))
			return b.End()
		},
		"a fragment after coverage": func(t *testing.T) error {
			b := newBuilder()
			if err := b.Coverage(0, 1, nil); err != nil {
				return nil
			}
			_, err := b.Fragment(new(sample(sampleNames).fragment))
			return err
		},
		"a failed reading with no class": func(t *testing.T) error {
			return newBuilder().Coverage(0, 1, []CoverageEntry{{Subject: Text("p"), Configuration: Text("c"), State: StateFailed}})
		},
		"a remote endpoint naming no fragment of the transfer": func(t *testing.T) error {
			f := sample(append(append([]string(nil), sampleNames...), "go", "example.com/b", "linux/amd64"))
			n := Name(len(sampleNames))
			f.edges[0].To = Endpoint{Remote: &Remote{Language: n, Package: n + 1, Reading: n + 2, Ref: 2}}
			_, err := send(t, f, 4)
			return err
		},
		"a candidate whose finding kind is no symbol kind": func(t *testing.T) error {
			f := sample(sampleNames)
			f.candidates[0].Finding.Kind = "widget"
			_, err := send(t, f, 4)
			return err
		},
		"a report item before the coverage": func(t *testing.T) error {
			return newBuilder().Report(&ReportItem{Target: &ReportTarget{Identity: "example.com/a"}})
		},
		"a report item with two members": func(t *testing.T) error {
			b := newBuilder()
			if err := b.Coverage(0, 1, nil); err != nil {
				return nil
			}
			cgo := "a.go"
			return b.Report(&ReportItem{Target: &ReportTarget{Identity: "example.com/a"}, ExcludedByCgo: &cgo})
		},
		"a report item after end": func(t *testing.T) error {
			b := newBuilder()
			if b.Coverage(0, 1, nil) != nil || b.End() != nil {
				return nil
			}
			return b.Report(&ReportItem{Target: &ReportTarget{Identity: "example.com/a"}})
		},
		"a loaded reading no complete fragment serves": func(t *testing.T) error {
			return newBuilder().Coverage(0, 1, []CoverageEntry{{Subject: Text("p"), Configuration: Text("c"), State: StateLoaded}})
		},
		"one reading with two entries": func(t *testing.T) error {
			entry := CoverageEntry{Subject: Text("p"), Configuration: Text("c"), State: StateMissing}
			return newBuilder().Coverage(0, 1, []CoverageEntry{entry, entry})
		},
		"a coverage chunk out of order": func(t *testing.T) error {
			return newBuilder().Coverage(1, 2, nil)
		},
		"a coverage chunk past its total": func(t *testing.T) error {
			b := newBuilder()
			if err := b.Coverage(0, 1, nil); err != nil {
				return nil
			}
			return b.Coverage(1, 1, nil)
		},
		"end with a coverage chunk lost": func(t *testing.T) error {
			b := newBuilder()
			if err := b.Coverage(0, 2, nil); err != nil {
				return nil
			}
			return b.End()
		},
		"a remote endpoint naming a ref no node of its fragment carries": func(t *testing.T) error {
			return sendPair(t, "go://example.com/b#gone")
		},
		"two equal roots": func(t *testing.T) error {
			f := sample(sampleNames)
			f.roots = append(f.roots, f.roots[0])
			_, err := send(t, f, 4)
			return err
		},
		"a dead code with another code's condition": func(t *testing.T) error {
			f := sample(sampleNames)
			f.candidates[0].Condition = []Predicate{{Op: OpAlways}}
			_, err := send(t, f, 4)
			return err
		},
		"a host code as a candidate": func(t *testing.T) error {
			f := sample(append(append([]string(nil), sampleNames...), "DS9001"))
			f.candidates[0].Code = Name(len(sampleNames))
			_, err := send(t, f, 4)
			return err
		},
		"a DS1103 candidate with no target": func(t *testing.T) error {
			f := sample(append(append([]string(nil), sampleNames...), "DS1103"))
			f.candidates[0].Code = Name(len(sampleNames))
			f.candidates[0].Condition = []Predicate{{Op: OpDead}, {Op: OpTestOnly}}
			_, err := send(t, f, 4)
			return err
		},
		"an unknown protocol": func(t *testing.T) error {
			return sendBoundary(t, "grpc", "message", RoleDeclares, nil)
		},
		"a proto namespace outside the six": func(t *testing.T) error {
			return sendBoundary(t, "proto", "widget", RoleDeclares, nil)
		},
		"a fallback scope that is not all or types": func(t *testing.T) error {
			return sendBoundary(t, "proto", "message", RoleFallback, new("message"))
		},
		"an edge-side endpoint from a front end": func(t *testing.T) error {
			return sendBoundary(t, "edge", "pair", RoleEdgeSide, nil)
		},
		"a cap on an endpoint that does not bind": func(t *testing.T) error {
			return sendCap(t, RoleUses, "possible")
		},
		"a cap that is no class": func(t *testing.T) error {
			return sendCap(t, RoleBinds, "persistence")
		},
		"an input digest that is not hex": func(t *testing.T) error {
			f := sample(sampleNames).fragment
			f.Inputs.Files = []FileDigest{{Path: Text("a.go"), SHA256: "nope"}}
			_, err := newBuilder().Fragment(&f)
			return err
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := run(t)
			if !errors.Is(err, ErrIncomplete) {
				t.Fatalf("got %v, want ErrIncomplete", err)
			}
			if !strings.Contains(err.Error(), "front end test") {
				t.Errorf("%v does not name the front end", err)
			}
		})
	}
}

// sendBoundary sends the sample with its call edge pointed at a boundary
// identity of the given protocol, namespace, role and fallback scope.
func sendBoundary(t *testing.T, protocol, namespace string, role Role, scope *string) error {
	t.Helper()
	names := append(append([]string(nil), sampleNames...), protocol, namespace, "pkg.M", "v1/m.proto")
	n := Name(len(sampleNames))
	bd := &Boundary{Role: role, Protocol: n, Namespace: n + 1, Name: n + 2, File: n + 3}
	if scope != nil {
		names = append(names, *scope)
		bd.Scope = new(n + 4)
	}
	f := sample(names)
	f.edges[0].To = Endpoint{Boundary: bd}
	_, err := send(t, f, 4)
	return err
}

// sendCap sends the sample with its call edge pointed at a proto message
// identity of the given role, naming cap.
func sendCap(t *testing.T, role Role, class string) error {
	t.Helper()
	names := append(append([]string(nil), sampleNames...), "proto", "message", "pkg.M", "v1/m.proto", class)
	n := Name(len(sampleNames))
	f := sample(names)
	f.edges[0].To = Endpoint{Boundary: &Boundary{Role: role, Protocol: n, Namespace: n + 1, Name: n + 2, File: n + 3, Cap: new(n + 4)}}
	_, err := send(t, f, 4)
	return err
}

// sendPair sends the sample and a second fragment, example.com/b holding one
// node with ref go://example.com/b#kept, with the sample's call edge pointed
// at ref in the second fragment.
func sendPair(t *testing.T, ref string) error {
	t.Helper()
	b := newBuilder()
	other := Fragment{
		Key:            FragmentKey{Language: Text("go"), Package: Text("example.com/b"), Reading: Text("linux/amd64")},
		Configurations: []Str{Text("linux/amd64")},
	}
	fb, err := b.Fragment(&other)
	if err != nil {
		return err
	}
	if err := fb.Names(0, []Str{Text("b.go"), Text("go://example.com/b#kept"), Text("function")}); err != nil {
		return err
	}
	if err := fb.Node(&Node{Ref: 1, Kind: 2, Spans: []Span{{Path: 0, Start: 0, End: 9, Line: 1, EndLine: 1, Column: 1}}}); err != nil {
		return err
	}
	if err := fb.Complete(Counts{Names: 1, Nodes: 1}); err != nil {
		return err
	}
	names := append(append([]string(nil), sampleNames...), "go", "example.com/b", "linux/amd64", ref)
	n := Name(len(sampleNames))
	f := sample(names)
	f.edges[0].To = Endpoint{Remote: &Remote{Language: n, Package: n + 1, Reading: n + 2, Ref: n + 3}}
	if fb, err = b.Fragment(&f.fragment); err != nil {
		return err
	}
	if err := fb.Names(0, f.names); err != nil {
		return err
	}
	counts := Counts{Names: 1}
	for i := range f.nodes {
		counts.Nodes++
		if err := fb.Node(&f.nodes[i]); err != nil {
			return err
		}
	}
	for i := range f.edges {
		counts.Edges++
		if err := fb.Edge(&f.edges[i]); err != nil {
			return err
		}
	}
	if err := fb.Complete(counts); err != nil {
		return err
	}
	loaded := []CoverageEntry{
		{Subject: Text("example.com/a"), Configuration: Text("linux/amd64"), State: StateLoaded},
		{Subject: Text("example.com/b"), Configuration: Text("linux/amd64"), State: StateLoaded},
	}
	if err := b.Coverage(0, 1, loaded); err != nil {
		return err
	}
	return b.End()
}

// Report items follow the coverage and come back with it once End accepts.
func TestABuilderKeepsTheReportItems(t *testing.T) {
	t.Parallel()
	b := newBuilder()
	item := ReportItem{TypeErrorSkip: &report.TypeErrorSkip{Path: "a.go", Line: 3, Message: "undefined: x"}}
	if err := b.Coverage(0, 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Report(&item); err != nil {
		t.Fatal(err)
	}
	item.TypeErrorSkip.Line = 9
	if err := b.End(); err != nil {
		t.Fatal(err)
	}
	got, err := b.Reported()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].TypeErrorSkip.Line != 3 {
		t.Errorf("reported %+v, want the one skip at line 3", got)
	}
}

// A declared consumer's reading is loaded with no fragment of its own: its
// uses may arrive as roots of target nodes.
// Two directives a line directive renders at one position are two marks
// where each names where it is written.
func TestTwoMarksOnePositionRendersAreTwoRecords(t *testing.T) {
	t.Parallel()
	f := sample(append(append([]string(nil), sampleNames...), "a.go@10", "b.go@10"))
	second := f.marks[0]
	first, other := Name(len(sampleNames)), Name(len(sampleNames)+1)
	f.marks[0].Written, second.Written = &first, &other
	f.marks = append(f.marks, second)
	g, err := send(t, f, 4)
	if err != nil {
		t.Fatalf("send(two marks written apart) = %v, want both kept", err)
	}
	if got := len(g.Fragments[0].Marks); got != 2 {
		t.Errorf("the fragment holds %d marks, want 2", got)
	}
}

func TestAConsumerReadingNeedsNoFragment(t *testing.T) {
	t.Parallel()
	b := newBuilder()
	if err := b.Coverage(0, 1, []CoverageEntry{{Subject: Text("consumer"), Configuration: Text("."), State: StateLoaded, Consumer: true}}); err != nil {
		t.Fatal(err)
	}
	if err := b.End(); err != nil {
		t.Fatal(err)
	}
}

func TestARemoteEndpointResolvesToANodeOfAnotherFragment(t *testing.T) {
	t.Parallel()
	if err := sendPair(t, "go://example.com/b#kept"); err != nil {
		t.Fatal(err)
	}
}

// TestABuilderCopiesWhatItKeeps changes every buffer and pointer a caller
// handed over after each call, and requires the accepted fragment unchanged.
func TestABuilderCopiesWhatItKeeps(t *testing.T) {
	t.Parallel()
	want, err := send(t, sample(sampleNames), 4)
	if err != nil {
		t.Fatal(err)
	}
	f := sample(sampleNames)
	b, kept := collecting()
	fb, err := b.Fragment(&f.fragment)
	if err != nil {
		t.Fatal(err)
	}
	f.fragment.Configurations[0] = Text("changed")
	f.fragment.Inputs.Files[0].SHA256 = strings.Repeat("1", 64)
	counts := Counts{Names: 1}
	if err := fb.Names(0, f.names); err != nil {
		t.Fatal(err)
	}
	for i := range f.nodes {
		counts.Nodes++
		if err := fb.Node(&f.nodes[i]); err != nil {
			t.Fatal(err)
		}
		f.nodes[i].Spans[0].Line = 99
	}
	for i := range f.edges {
		counts.Edges++
		if err := fb.Edge(&f.edges[i]); err != nil {
			t.Fatal(err)
		}
		*f.edges[i].From.Node = 1 - *f.edges[i].From.Node
		f.edges[i].Gives[0] = FactHeld
	}
	for i := range f.roots {
		counts.Roots++
		if err := fb.Root(&f.roots[i]); err != nil {
			t.Fatal(err)
		}
	}
	f.roots[0].Gives[0] = FactHeld
	for i := range f.candidates {
		counts.Candidates++
		if err := fb.Candidate(&f.candidates[i]); err != nil {
			t.Fatal(err)
		}
		f.candidates[i].Condition[0].Op = OpAlways
	}
	for i := range f.marks {
		counts.Marks++
		if err := fb.Mark(&f.marks[i]); err != nil {
			t.Fatal(err)
		}
		f.marks[i].Nodes[0] = 0
	}
	for i := range f.notes {
		counts.Notes++
		if err := fb.Note(&f.notes[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err := fb.Complete(counts); err != nil {
		t.Fatal(err)
	}
	got := kept.Fragments[0]
	if digestOf(t, got) != digestOf(t, want.Fragments[0]) {
		t.Fatal("a buffer changed after its call reached the accepted fragment")
	}
}

func TestABuilderAcceptsEachBoundaryScheme(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		protocol, namespace string
		role                Role
		scope               *string
	}{
		{"proto", "rpc", RoleProvides, nil},
		{"proto", "message", RoleFallback, new("types")},
		{"edge", "pair", RoleUses, nil},
	} {
		if err := sendBoundary(t, c.protocol, c.namespace, c.role, c.scope); err != nil {
			t.Errorf("%s %s %s: %v", c.protocol, c.namespace, c.role, err)
		}
	}
	if err := sendCap(t, RoleBinds, "possible"); err != nil {
		t.Errorf("a binds endpoint naming a cap: %v", err)
	}
}

func TestARefusalStaysTheBuildersAnswer(t *testing.T) {
	t.Parallel()
	b := newBuilder()
	fb, _ := b.Fragment(new(sample(sampleNames).fragment))
	first := fb.Names(5, nil)
	if !errors.Is(first, ErrIncomplete) {
		t.Fatalf("got %v, want ErrIncomplete", first)
	}
	if err := fb.Names(0, []Str{Text("x")}); err != first {
		t.Errorf("a later record gives %v, want the first refusal %v", err, first)
	}
	if _, err := b.Covered(); err != first {
		t.Errorf("Covered gives %v, want the first refusal", err)
	}
}
