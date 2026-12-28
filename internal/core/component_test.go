package core

import (
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// grouped is one component by the names of its members and roots.
type grouped struct{ members, roots string }

// groups is the deletion components of a solved run, by name.
func groups(r *Result) []grouped {
	comps, _ := r.componentsOf(r.deletionSubgraph(r.Findings()))
	name := func(ns []int) string {
		var out []string
		for _, n := range ns {
			ref := r.Ref(n).Value
			out = append(out, ref[strings.LastIndex(ref, "#")+1:])
		}
		return strings.Join(out, " ")
	}
	var out []grouped
	for i := range comps {
		out = append(out, grouped{members: name(comps[i].Members), roots: name(comps[i].Roots)})
	}
	return out
}

// chain is a fragment whose nodes are named and called as given.
func chain(names ...string) (*tf, map[string]uint32) {
	f := newTF("go", "example.com/m/a", "linux-amd64")
	ids := map[string]uint32{}
	for _, n := range names {
		ids[n] = f.node(pkgA + "#" + n)
	}
	return f, ids
}

func owned(by uint32) func(*graph.Node) { return func(n *graph.Node) { n.Owner = &by } }

func TestComponentsGroupACycleAndReportEveryMemberAsARoot(t *testing.T) {
	t.Parallel()
	f, id := chain("alpha", "beta")
	f.edge(id["alpha"], id["beta"])
	f.edge(id["beta"], id["alpha"])
	want := []grouped{{members: "alpha beta", roots: "alpha beta"}}
	if got := groups(solve(t, f)); !slices.Equal(got, want) {
		t.Errorf("a dead cycle of two gives components %+v, want %+v", got, want)
	}
}

func TestComponentsHoldEverySymbolThatFallsWithTheRoot(t *testing.T) {
	t.Parallel()
	f, id := chain("head", "first", "second", "third")
	f.edge(id["head"], id["first"])
	f.edge(id["first"], id["second"])
	f.edge(id["second"], id["third"])
	want := []grouped{{members: "head first second third", roots: "head"}}
	if got := groups(solve(t, f)); !slices.Equal(got, want) {
		t.Errorf("a dead chain gives components %+v, want %+v", got, want)
	}
}

func TestComponentsJoinTwoRootsThatReachOneDeclaration(t *testing.T) {
	t.Parallel()
	f, id := chain("leftRoot", "rightRoot", "shared")
	f.edge(id["leftRoot"], id["shared"])
	f.edge(id["rightRoot"], id["shared"])
	want := []grouped{{members: "leftRoot rightRoot shared", roots: "leftRoot rightRoot"}}
	if got := groups(solve(t, f)); !slices.Equal(got, want) {
		t.Errorf("two roots sharing a helper give components %+v, want %+v", got, want)
	}
}

func TestComponentsPlaceADeadMemberInsideItsDeadContainer(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux-amd64")
	box := f.node(pkgA + "#box")
	f.node(pkgA+"#box.lid", owned(box))
	f.node(pkgA+"#box.side", owned(box))
	open := f.node(pkgA+"#box.open", owned(box))
	fetcher := f.node(pkgA + "#fetcher")
	f.node(pkgA+"#fetcher.fetch", owned(fetcher))
	f.edge(open, box)
	f.edge(open, 1)
	want := []grouped{
		{members: "box box.lid box.side box.open", roots: "box"},
		{members: "fetcher fetcher.fetch", roots: "fetcher"},
	}
	if got := groups(solve(t, f)); !slices.Equal(got, want) {
		t.Errorf("a dead type and a dead interface give components %+v, want %+v", got, want)
	}
}

func TestComponentsOrderPlacesEachComponentAtItsFirstRoot(t *testing.T) {
	t.Parallel()
	f, id := chain("lateTail", "earlyTail", "lateHead", "earlyHead")
	f.edge(id["lateHead"], id["lateTail"])
	f.edge(id["earlyHead"], id["earlyTail"])
	f.edge(id["earlyTail"], id["earlyHead"])
	want := []grouped{
		{members: "earlyTail earlyHead", roots: "earlyTail earlyHead"},
		{members: "lateTail lateHead", roots: "lateHead"},
	}
	if got := groups(solve(t, f)); !slices.Equal(got, want) {
		t.Errorf("components %+v, want %+v", got, want)
	}
}

func TestComponentsOrderIsTheSameOnEveryCall(t *testing.T) {
	t.Parallel()
	f, id := chain("head", "first", "second", "third")
	f.edge(id["head"], id["first"])
	f.edge(id["first"], id["second"])
	f.edge(id["second"], id["third"])
	f.edge(id["third"], id["head"])
	r := solve(t, f)
	first, second := groups(r), groups(r)
	if !slices.Equal(first, second) {
		t.Errorf("a second call gives %+v, the first %+v", second, first)
	}
	want := []grouped{{members: "head first second third", roots: "head first second third"}}
	if !slices.Equal(first, want) {
		t.Errorf("a chain closed into a cycle gives components %+v, want %+v", first, want)
	}
}

func TestComponentsMarkNoMemberOfAReachedCycleAsARoot(t *testing.T) {
	t.Parallel()
	f, id := chain("caller", "ping", "pong")
	f.edge(id["caller"], id["ping"])
	f.edge(id["ping"], id["pong"])
	f.edge(id["pong"], id["ping"])
	want := []grouped{{members: "caller ping pong", roots: "caller"}}
	if got := groups(solve(t, f)); !slices.Equal(got, want) {
		t.Errorf("a dead caller of a dead cycle gives components %+v, want %+v", got, want)
	}
}

// A positional dependent the run keeps holds the dead declaration it depends
// on and every dead node that one holds: the held component is no deletion.
func TestComponentsHoldADeclarationALiveDependentNeeds(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux-amd64")
	reader := f.node(pkgA + "#Reader")
	live := f.node(pkgA + "#Second")
	first := f.node(pkgA+"#First", func(n *graph.Node) { n.Dependents = []uint32{1} })
	helper := f.node(pkgA + "#helper")
	f.root(reader, graph.TierCaller, graph.FactReached)
	f.edge(reader, live)
	f.edge(first, helper)
	f.cand(first, "DS1002")
	f.cand(helper, "DS1002")
	r := solve(t, f)
	comps, _ := r.componentsOf(r.deletionSubgraph(r.Findings()))
	if len(comps) != 1 || !comps[0].Held {
		t.Fatalf("components %+v, want one held component", comps)
	}
	for _, fd := range r.Findings() {
		if fd.Deletable {
			t.Errorf("%s in a held component is deletable", fd.Ref.Value)
		}
	}
}

// A hazard on a member vetoes deletion of every finding in its component, and
// so does a together edge to a live node.
func TestComponentsVetoDeletionOnAHazardOrALiveTogetherSide(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux-amd64")
	init := f.node(pkgA+"#setup", func(n *graph.Node) { n.Hazards = []graph.Hazard{graph.HazardInitializer} })
	callee := f.node(pkgA + "#callee")
	main := f.node(pkgA + "#main")
	pair := f.node(pkgA + "#pair")
	plain := f.node(pkgA + "#plain")
	f.root(main, graph.TierCaller, graph.FactReached)
	f.edge(init, callee)
	f.edge(main, pair, func(e *graph.Edge) { e.Kind, e.Use = graph.EdgeTogether, "" })
	f.cand(init, "DS1002")
	f.cand(callee, "DS1002")
	f.cand(pair, "DS1002")
	f.cand(plain, "DS1002")
	r := solve(t, f)
	got := map[string]bool{}
	for _, fd := range r.Findings() {
		got[fd.Ref.Value] = fd.Deletable
	}
	if got[pkgA+"#setup"] || got[pkgA+"#callee"] {
		t.Errorf("a hazard's component is deletable: %v", got)
	}
	if got[pkgA+"#pair"] {
		t.Errorf("a dead node a together edge links to a live one is deletable: %v", got)
	}
	if !got[pkgA+"#plain"] {
		t.Errorf("a plain dead function is not deletable: %v", got)
	}
}

// A finding about a generated declaration is never deletable, and a
// hand-written helper only that declaration calls keeps its deletion.
func TestComponentsLeaveAGeneratedDeclarationUndeletable(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux-amd64")
	table := f.node(pkgA+"#table", func(n *graph.Node) { n.Generated = true })
	pad := f.node(pkgA + "#pad")
	f.edge(table, pad)
	f.cand(table, "DS1002")
	f.cand(pad, "DS1002")
	r := solve(t, f)
	got := map[string]bool{}
	for _, fd := range r.Findings() {
		if !fd.Published {
			t.Fatalf("%s is not published", fd.Ref.Value)
		}
		got[fd.Ref.Value] = fd.Deletable
	}
	if got[pkgA+"#table"] {
		t.Errorf("a generated declaration is deletable: %v", got)
	}
	if !got[pkgA+"#pad"] {
		t.Errorf("the hand-written helper is not deletable: %v", got)
	}
}
