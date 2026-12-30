package core

import (
	"fmt"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
	"pgregory.net/rapid"
)

// state is every ref's holdings and explanation and every candidate's two
// answers, by public ref, never by node id.
func state(r *Result) map[string]string {
	out := map[string]string{}
	for _, ref := range r.Refs() {
		ns := r.Nodes(ref)
		var parts []string
		for _, n := range ns {
			var why []string
			for _, s := range r.Explain(n) {
				from := ""
				if !s.Seed {
					from = r.Ref(s.From).Value
				}
				why = append(why, fmt.Sprint(s.Fact, s.Tier, s.Reason, from))
			}
			parts = append(parts, fmt.Sprint(r.Holds(n), why))
		}
		out[ref.Value] = fmt.Sprint(parts)
	}
	for _, f := range r.Findings() {
		out[fmt.Sprint(f.Code, f.Ref.Value, f.Line)] = fmt.Sprint(f.Published, f.Marked)
	}
	return out
}

var (
	drawFacts = []graph.Fact{graph.FactReached, graph.FactTest, graph.FactEvaluated, graph.FactUsed, graph.FactGenerated}
	drawTiers = []graph.Tier{graph.TierCaller, graph.TierExemption, graph.TierMark}
)

// drawGraph draws up to three fragments of one language with edges within
// and across them, roots at every tier and edges waiting on facts and on other
// declarations.
func drawGraph(t *rapid.T) []*tf {
	nfrag := rapid.IntRange(1, 3).Draw(t, "fragments")
	frags := make([]*tf, nfrag)
	sizes := make([]int, nfrag)
	for i := range frags {
		frags[i] = newTF("go", fmt.Sprintf("example.com/m/p%d", i), "linux-amd64")
		sizes[i] = rapid.IntRange(1, 6).Draw(t, "nodes")
		for n := range sizes[i] {
			// A ref two fragments both carry is a shared ref.
			ref := fmt.Sprintf("go://example.com/m/p%d#n%d", i, n)
			if rapid.Bool().Draw(t, "shared") {
				ref = fmt.Sprintf("go://example.com/m#shared%d", n)
			}
			id := frags[i].node(ref)
			frags[i].cand(id, "DS1002")
		}
	}
	seen := map[string]bool{}
	for i, f := range frags {
		for range rapid.IntRange(0, 2).Draw(t, "roots") {
			node, tr, fact := rapid.IntRange(0, sizes[i]-1).Draw(t, "root"), rapid.SampledFrom(drawTiers).Draw(t, "tier"), rapid.SampledFrom(drawFacts).Draw(t, "fact")
			if k := fmt.Sprint("root", i, node, tr, fact); !seen[k] {
				seen[k] = true
				f.root(uint32(node), tr, fact)
			}
		}
		for n := range sizes[i] {
			if rapid.IntRange(0, 3).Draw(t, "published") == 0 {
				f.library(uint32(n))
			}
		}
		for range rapid.IntRange(0, 8).Draw(t, "edges") {
			from := uint32(rapid.IntRange(0, sizes[i]-1).Draw(t, "from"))
			et := rapid.SampledFrom(drawTiers).Draw(t, "edge tier")
			opts := []func(*graph.Edge){tier(et)}
			key := fmt.Sprint("edge", i, from, et)
			if rapid.Bool().Draw(t, "gated") {
				w, g := rapid.SampledFrom(drawFacts).Draw(t, "when"), rapid.SampledFrom(drawFacts).Draw(t, "gives")
				opts = append(opts, when(w), gives(g))
				key += fmt.Sprint(w, g)
			}
			if rapid.Bool().Draw(t, "waits") {
				other := rapid.IntRange(0, nfrag-1).Draw(t, "with fragment")
				at := rapid.IntRange(0, sizes[other]-1).Draw(t, "with")
				opts = append(opts, f.with(frags[other], uint32(at)))
				key += fmt.Sprint("with", other, at)
			}
			to := rapid.IntRange(0, nfrag-1).Draw(t, "to fragment")
			at := rapid.IntRange(0, sizes[to]-1).Draw(t, "to")
			if key += fmt.Sprint(to, at); seen[key] {
				continue
			}
			seen[key] = true
			if to == i {
				f.edge(from, uint32(at), opts...)
			} else {
				f.remote(from, frags[to], frags[to].names[frags[to].nodes[at].Ref].Value, opts...)
			}
		}
	}
	return frags
}

// The pass's result is independent of arrival order: the fragments folded in
// the opposite order, each fragment's edges and roots sent in the opposite order, and
// the worklist taken last-in first-out give the same holdings, explanations
// and findings.
func TestTheResultIsIndependentOfArrivalOrder(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(rt *rapid.T) {
		frags := drawGraph(rt)
		forward := New()
		send(t, forward, frags...)
		want, err := forward.Solve()
		if err != nil {
			rt.Fatal(err)
		}
		backward := New()
		reversed := slices.Clone(frags)
		slices.Reverse(reversed)
		for _, f := range reversed {
			slices.Reverse(f.edges)
			slices.Reverse(f.roots)
		}
		send(t, backward, reversed...)
		got, err := backward.solve(true)
		if err != nil {
			rt.Fatal(err)
		}
		ws, gs := state(want), state(got)
		for k, v := range ws {
			if gs[k] != v {
				rt.Fatalf("%s: forward %s, reversed %s", k, v, gs[k])
			}
		}
		if len(ws) != len(gs) {
			rt.Fatalf("forward states %d keys, reversed %d", len(ws), len(gs))
		}
	})
}

// A weaker tier of a fact arriving first and the stronger one later, through
// a longer path, leave the state the opposite arrival leaves.
func TestAStrongerFactLaterChangesNothing(t *testing.T) {
	t.Parallel()
	build := func(reverse bool) *Result {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		x := a.node(pkgA + "#x")
		y := a.node(pkgA + "#y")
		main := a.node(pkgA + "#main")
		mid := a.node(pkgA + "#mid")
		a.root(x, graph.TierMark, graph.FactReached)
		a.root(x, graph.TierExemption, graph.FactGenerated)
		a.root(main, graph.TierCaller, graph.FactReached)
		a.edge(main, mid)
		a.edge(mid, x)
		a.edge(x, y)
		c := New()
		send(t, c, a)
		r, err := c.solve(reverse)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	forward, backward := build(false), build(true)
	if a, b := fmt.Sprint(state(forward)), fmt.Sprint(state(backward)); a != b {
		t.Fatalf("forward %s, reversed %s", a, b)
	}
	if holding(forward, pkgA+"#y", graph.FactReached) != graph.TierCaller || holding(forward, pkgA+"#y", graph.FactGenerated) != graph.TierExemption {
		t.Errorf("y holds %v", forward.Holds(forward.Nodes(graph.Text(pkgA + "#y"))[0]))
	}
}
