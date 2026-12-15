package core

import (
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// bd is a proto boundary endpoint of f.
func (f *tf) bd(role graph.Role, namespace, name, file string) graph.Endpoint {
	return graph.Endpoint{Boundary: &graph.Boundary{Role: role, Protocol: f.n("proto"), Namespace: f.n(namespace), Name: f.n(name), File: f.n(file)}}
}

// link adds a runtime edge between two endpoints of f.
func (f *tf) link(from, to graph.Endpoint) {
	f.edges = append(f.edges, graph.Edge{From: from, To: to, Kind: graph.EdgeRuntime, Use: graph.UseOther, Tier: graph.TierCaller, Reason: f.n("boundary")})
}

const schema = "proto/v1/service.proto"

// protoFile is a proto fragment declaring a message, its field, a service
// and an RPC, each with its DS18xx candidate.
func protoFile() *tf {
	p := newTF("proto", schema, "proto")
	for _, d := range []struct{ name, ns, code string }{
		{"v1.Ping", "message", "DS1801"},
		{"v1.Ping.number", "field", "DS1802"},
		{"v1.Svc", "service", "DS1804"},
		{"v1.Svc/Call", "rpc", "DS1805"},
	} {
		n := p.node("proto://" + d.name)
		p.link(p.bd(graph.RoleDeclares, d.ns, d.name, schema), graph.Local(n))
		p.cand(n, d.code)
	}
	return p
}

// goGen is a Go fragment with a hand-written caller, when live is true a
// rooted one, of a generated declaration bound to name over file.
func goGen(live bool, namespace, name, file string) *tf {
	g := newTF("go", "example.com/m/a", "linux-amd64")
	hand := g.node(pkgA + "#send")
	gen := g.node(pkgA+"#Gen", func(n *graph.Node) { n.Generated, n.Reportable = true, false })
	if live {
		g.root(hand, graph.TierCaller, graph.FactReached)
	}
	g.edge(hand, gen)
	g.link(graph.Local(gen), g.bd(graph.RoleBinds, namespace, name, file))
	g.cand(hand, "DS1002")
	return g
}

func publishedRefs(r *Result) []string {
	var out []string
	for _, f := range r.Findings() {
		if f.Published {
			out = append(out, f.Ref.Value)
		}
	}
	return out
}

func init() {
	for _, c := range []string{"DS1801", "DS1802", "DS1804", "DS1805"} {
		conditionsOf[c] = []graph.Predicate{{Op: graph.OpDead}}
	}
}

func TestABindingHandCodeReachesKeepsTheDeclaration(t *testing.T) {
	t.Parallel()
	p := protoFile()
	got := publishedRefs(solve(t, p, goGen(true, "field", "v1.Ping.number", "v1/service.proto")))
	if slices.Contains(got, "proto://v1.Ping.number") {
		t.Errorf("a field a live binding keeps is reported: %v", got)
	}
	if slices.Contains(got, "proto://v1.Svc/Call") {
		t.Errorf("an RPC nothing in the run binds is reported: %v", got)
	}
}

// An explanation that crosses a boundary names each endpoint's role.
func TestExplainNamesTheBoundaryRolesItCrosses(t *testing.T) {
	t.Parallel()
	p := protoFile()
	r := solve(t, p, goGen(true, "field", "v1.Ping.number", "v1/service.proto"))
	var roles []graph.Role
	for _, s := range r.Explain(r.Nodes(graph.Text("proto://v1.Ping.number"))[0]) {
		if s.Role != "" {
			roles = append(roles, s.Role)
		}
	}
	if !slices.Equal(roles, []graph.Role{graph.RoleDeclares, graph.RoleBinds}) {
		t.Errorf("explain crosses roles %v, want declares then binds", roles)
	}
}

func TestEveryBindingUnreferencedReportsTheDeclaration(t *testing.T) {
	t.Parallel()
	p := protoFile()
	got := publishedRefs(solve(t, p, goGen(false, "field", "v1.Ping.number", "v1/service.proto")))
	if !slices.Contains(got, "proto://v1.Ping.number") {
		t.Errorf("a field whose only binding nothing reaches is not reported: %v", got)
	}
	if slices.Contains(got, "proto://v1.Ping") {
		t.Errorf("an unbound message is reported: %v", got)
	}
}

// binding-fallback-suffix-match: a file matches by whole segments only.
func TestASchemaFileMatchesByWholeSegments(t *testing.T) {
	t.Parallel()
	p := protoFile()
	ts := newTF("ts", "web", "tsconfig.json")
	gen := ts.node("ts://web/gen.ts#", func(n *graph.Node) { n.Generated, n.Reportable = true, false })
	fb := ts.bd(graph.RoleFallback, "message", "", "1/service.proto")
	fb.Boundary.Scope = new(ts.n("all"))
	ts.link(graph.Local(gen), fb)
	got := publishedRefs(solve(t, p, goGen(false, "field", "v1.Ping.number", "v1/service.proto"), ts))
	if !slices.Contains(got, "proto://v1.Ping.number") {
		t.Errorf("a fallback whose file is a suffix but not by segments binds the field: %v", got)
	}
	mismatch := publishedRefs(solve(t, mustProto(), goGen(false, "field", "v1.Ping.number", "1/service.proto")))
	if slices.Contains(mismatch, "proto://v1.Ping.number") {
		t.Errorf("a binding of another schema file binds the field: %v", mismatch)
	}
}

func mustProto() *tf { return protoFile() }

// binding-fallback-types-scope: a types fallback holds the messages and no
// RPC.
func TestATypesFallbackHoldsNoRPC(t *testing.T) {
	t.Parallel()
	p := protoFile()
	ts := newTF("ts", "web", "tsconfig.json")
	gen := ts.node("ts://web/gen.ts#", func(n *graph.Node) { n.Generated, n.Reportable = true, false })
	fb := ts.bd(graph.RoleFallback, "message", "", "v1/service.proto")
	fb.Boundary.Scope = new(ts.n("types"))
	ts.link(graph.Local(gen), fb)
	got := publishedRefs(solve(t, p, goGen(false, "rpc", "v1.Svc/Call", "v1/service.proto"), ts))
	if slices.Contains(got, "proto://v1.Ping") || slices.Contains(got, "proto://v1.Ping.number") {
		t.Errorf("a types fallback leaves a message reported: %v", got)
	}
	if !slices.Contains(got, "proto://v1.Svc/Call") {
		t.Errorf("a types fallback holds the RPC: %v", got)
	}
}

// implementer returns a Go fragment with a method providing the RPC, rooted
// by other hand code when live.
func implementer(live bool, rpc string) *tf {
	g := goGen(false, "rpc", "v1.Svc/Call", "v1/service.proto")
	m := g.node(pkgA + "#Server.Call")
	g.link(g.bd(graph.RoleProvides, "rpc", rpc, "v1/service.proto"), graph.Local(m))
	g.cand(m, "DS1002")
	if live {
		caller := g.node(pkgA + "#main")
		g.root(caller, graph.TierCaller, graph.FactReached)
		g.edge(caller, m)
	}
	return g
}

func TestAnImplementerFallsWithItsUncalledRPC(t *testing.T) {
	t.Parallel()
	r := solve(t, mustProto(), implementer(false, "v1.Svc/Call"))
	var rpc, method *Finding
	fs := r.Findings()
	for i := range fs {
		switch fs[i].Ref.Value {
		case "proto://v1.Svc/Call":
			rpc = &fs[i]
		case pkgA + "#Server.Call":
			method = &fs[i]
		}
	}
	if !rpc.Published || !method.Published {
		t.Fatalf("an uncalled RPC and its dead implementer: rpc %v, method %v", rpc.Published, method.Published)
	}
	if rpc.Component != method.Component {
		t.Errorf("the RPC and its implementer are components %d and %d, want one", rpc.Component, method.Component)
	}
	live := publishedRefs(solve(t, mustProto(), implementer(true, "v1.Svc/Call")))
	if !slices.Contains(live, "proto://v1.Svc/Call") || slices.Contains(live, pkgA+"#Server.Call") {
		t.Errorf("a live implementer is no call: %v", live)
	}
	orphan := publishedRefs(solve(t, mustProto(), implementer(false, "v1.Svc/Missing")))
	if slices.Contains(orphan, pkgA+"#Server.Call") {
		t.Errorf("an implementer of an RPC no schema declares is reported: %v", orphan)
	}
}

// A dead Go function and the proto declaration only its generated code
// binds are one deletion, rooted at the function.
func TestComponentsJoinADeadChainAcrossLanguages(t *testing.T) {
	t.Parallel()
	r := solve(t, mustProto(), goGen(false, "field", "v1.Ping.number", "v1/service.proto"))
	comp := map[string]int{}
	root := map[string]bool{}
	for _, f := range r.Findings() {
		comp[f.Ref.Value], root[f.Ref.Value] = f.Component, f.Root
	}
	if comp[pkgA+"#send"] < 0 || comp[pkgA+"#send"] != comp["proto://v1.Ping.number"] {
		t.Errorf("components %v, want send and the field in one", comp)
	}
	if !root[pkgA+"#send"] || root["proto://v1.Ping.number"] {
		t.Errorf("roots %v, want send alone", root)
	}
}

func TestABindsCapLowersTheDeclaredNode(t *testing.T) {
	t.Parallel()
	g := goGen(false, "field", "v1.Ping.number", "v1/service.proto")
	g.edges[len(g.edges)-1].To.Boundary.Cap = new(g.n("possible"))
	got := confidences(solve(t, mustProto(), g))
	if got["proto://v1.Ping.number"] != vocab.Possible {
		t.Errorf("a capped binding leaves the field %q", got["proto://v1.Ping.number"])
	}
}

// edgesRun is a Go fragment with a provider and a user of an edges entry,
// each live when asked.
func edgesRun(provider, user bool) *tf {
	g := newTF("go", "example.com/m/a", "linux-amd64")
	p := g.node(pkgA + "#Provider")
	u := g.node(pkgA + "#user")
	main := g.node(pkgA + "#main")
	g.root(main, graph.TierCaller, graph.FactReached)
	if provider {
		g.edge(main, p)
	}
	if user {
		g.edge(main, u)
	}
	g.cand(p, "DS1002")
	g.cand(u, "DS1002")
	return g
}

func TestAnEdgesEntryHoldsEachSideFromTheOther(t *testing.T) {
	t.Parallel()
	entry := func(c *Core) { c.EdgesEntry("pair", pkgA+"#Provider", pkgA+"#user") }
	for _, tc := range []struct {
		name           string
		provider, user bool
	}{
		{"live provider, dead user", true, false},
		{"dead provider, live user", false, true},
	} {
		if got := publishedRefs(solveWith(t, entry, edgesRun(tc.provider, tc.user))); len(got) != 0 {
			t.Errorf("%s: %v reported", tc.name, got)
		}
	}
	if got := publishedRefs(solveWith(t, entry, edgesRun(false, false))); len(got) != 2 {
		t.Errorf("both sides dead: %v, want both reported", got)
	}
}

// An edges-file side in a generated file is judged by its references: the
// generated-file class holds no side, and still holds what no side names.
func TestAGeneratedFileHoldsNoEdgesSide(t *testing.T) {
	t.Parallel()
	g := newTF("go", "example.com/m/a", "linux-amd64")
	other := g.node(pkgA + "#Checksum")
	side := g.node(pkgA + "#Encode")
	user := g.node(pkgA + "#user")
	for _, n := range []uint32{other, side} {
		g.roots = append(g.roots, graph.Root{Node: n, Tier: graph.TierExemption, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactGenerated}, Reason: g.n(string(vocab.GeneratedFile))})
	}
	for _, n := range []uint32{other, side, user} {
		g.cand(n, "DS1002")
	}
	r := solveWith(t, func(c *Core) { c.EdgesEntry("pair", pkgA+"#Encode", pkgA+"#user") }, g)
	if got, want := publishedRefs(r), []string{pkgA + "#Encode", pkgA + "#user"}; !slices.Equal(got, want) {
		t.Errorf("published %v, want %v: the dead pair, not the file's other declaration", got, want)
	}
}

// An edges-file side is used from outside its package by the other side, so
// a live export only its own package also uses is not unnecessarily exposed.
func TestAnEdgesSideIsNoUnnecessaryExport(t *testing.T) {
	t.Parallel()
	g := newTF("go", "example.com/m/a", "linux-amd64")
	exported := g.node(pkgA + "#Exported")
	main := g.node(pkgA + "#main")
	g.root(main, graph.TierCaller, graph.FactReached)
	g.edge(main, exported)
	g.cand(exported, "DS1501")
	if p, _ := published(t, solve(t, g), "DS1501", pkgA+"#Exported"); !p {
		t.Fatal("Setup: an export only its own package uses is not reported")
	}
	g = newTF("go", "example.com/m/a", "linux-amd64")
	exported = g.node(pkgA + "#Exported")
	main = g.node(pkgA + "#main")
	g.root(main, graph.TierCaller, graph.FactReached)
	g.edge(main, exported)
	g.cand(exported, "DS1501")
	r := solveWith(t, func(c *Core) { c.EdgesEntry("pair", pkgA+"#Exported", "ts://@example/web/src/a.ts#Exported") }, g)
	if p, _ := published(t, r, "DS1501", pkgA+"#Exported"); p {
		t.Error("an edges-file side is reported as unnecessarily exported")
	}
}

// An explanation through an edges-file entry names its edge-side role, both
// where the other side holds it and where the other side is absent.
func TestExplainNamesTheEdgeSideRole(t *testing.T) {
	t.Parallel()
	for name, entry := range map[string]func(*Core){
		"a live side":    func(c *Core) { c.EdgesEntry("pair", pkgA+"#Provider", pkgA+"#user") },
		"an absent side": func(c *Core) { c.EdgesEntry("pair", pkgA+"#Gone", pkgA+"#user") },
	} {
		r := solveWith(t, entry, edgesRun(true, false))
		var roles []graph.Role
		for _, s := range r.Explain(r.Nodes(graph.Text(pkgA + "#user"))[0]) {
			roles = append(roles, s.Role)
		}
		if !slices.Contains(roles, graph.RoleEdgeSide) {
			t.Errorf("%s: explain roles %v, want edge-side", name, roles)
		}
	}
}

func TestAWithheldEdgesSideReadsLiveForTheOther(t *testing.T) {
	t.Parallel()
	g := edgesRun(false, false)
	g.capNode(0, "possible")
	r := solveWith(t, func(c *Core) {
		c.EdgesEntry("pair", pkgA+"#Provider", pkgA+"#user")
		c.Publication(vocab.Probable, nil)
	}, g)
	if got := publishedRefs(r); slices.Contains(got, pkgA+"#user") {
		t.Errorf("the user of a withheld provider is reported: %v", got)
	}
}

func TestAnAbsentSideIsStaleOnlyWhenItsPackageWasRead(t *testing.T) {
	t.Parallel()
	read := solveWith(t, func(c *Core) { c.EdgesEntry("pair", pkgA+"#Gone", pkgA+"#user") }, edgesRun(false, false))
	if got := read.StaleEdges(); !slices.Equal(got, []string{"pair"}) {
		t.Errorf("an absent side of a read package gives stale %v", got)
	}
	if slices.Contains(publishedRefs(read), pkgA+"#user") {
		t.Error("the other side of an absent one is reported")
	}
	unread := solveWith(t, func(c *Core) { c.EdgesEntry("pair", "go://example.com/m/z#Gone", pkgA+"#user") }, edgesRun(false, false))
	if got := unread.StaleEdges(); len(got) != 0 {
		t.Errorf("an unread package's side gives stale %v", got)
	}
	if slices.Contains(publishedRefs(unread), pkgA+"#user") {
		t.Error("the other side of an unread one is reported")
	}
}

func TestAConfiguredRootPatternRootsWhatItMatches(t *testing.T) {
	t.Parallel()
	r := solveWith(t, func(c *Core) {
		c.UserRoot(pkgA+"#Prov*", "DS9004")
		c.UserRoot("go://nowhere#X", "DS9004")
	}, edgesRun(false, false))
	if got := publishedRefs(r); slices.Contains(got, pkgA+"#Provider") {
		t.Errorf("a declaration a root pattern matches is reported: %v", got)
	}
	if got := r.UnmatchedRoots(); len(got) != 1 || got[0].Pattern != "go://nowhere#X" {
		t.Errorf("unmatched roots %v", got)
	}
}

// binding-library-language-withheld-rpc: an RPC the dials withhold reads
// live for its implementer, and an implementer they withhold reads live for
// its RPC.
func TestAWithheldRPCOrImplementerReadsLiveForTheOther(t *testing.T) {
	t.Parallel()
	dial := func(c *Core) { c.Publication(vocab.Probable, nil) }
	g := implementer(false, "v1.Svc/Call")
	g.edges[1].To.Boundary.Cap = new(g.n("possible"))
	if got := publishedRefs(solveWith(t, dial, mustProto(), g)); slices.Contains(got, pkgA+"#Server.Call") {
		t.Errorf("the implementer of a withheld RPC is reported: %v", got)
	}
	h := implementer(false, "v1.Svc/Call")
	h.capNode(2, "possible")
	if got := publishedRefs(solveWith(t, dial, mustProto(), h)); slices.Contains(got, "proto://v1.Svc/Call") {
		t.Errorf("the RPC of a withheld implementer is reported: %v", got)
	}
}
