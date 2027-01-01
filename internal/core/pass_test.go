package core

import (
	"cmp"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
)

const (
	pkgA = "go://example.com/m/a"
	pkgB = "go://example.com/m/b"
)

// An edge that waits on a further declaration fires only where that one is live too,
// at the weakest tier of all, in whatever order the two become live.
func TestAnEdgeWaitsOnTheDeclarationsBesideItsSource(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		other func(a, b *tf, main, target, other uint32) // what holds the other declaration
		want  graph.Tier
	}{
		"the other is dead": {other: func(*tf, *tf, uint32, uint32, uint32) {}},
		"the other is live": {want: graph.TierCaller, other: func(a, b *tf, main, _, _ uint32) { a.remote(main, b, pkgB+"#other") }},
		"the other is live at a weaker tier": {
			want:  graph.TierMark,
			other: func(_, b *tf, _, _, other uint32) { b.root(other, graph.TierMark, graph.FactReached) },
		},
		"only test code reaches the other": {
			other: func(_, b *tf, _, _, other uint32) { b.root(other, graph.TierCaller, graph.FactTest) },
		},
		"an outside caller reaches the source, and the other is live": {
			want: graph.TierCaller,
			other: func(a, b *tf, main, _, other uint32) {
				a.roots = nil
				a.library(main)
				b.root(other, graph.TierCaller, graph.FactReached)
			},
		},
		"an outside caller reaches the source, and the other is dead": {
			other: func(a, _ *tf, main, _, _ uint32) {
				a.roots = nil
				a.library(main)
			},
		},
		"the other is a library's published API": {
			want:  graph.TierCaller,
			other: func(_, b *tf, _, _, other uint32) { b.library(other) },
		},
		"only what the edge would hold reaches the other": {
			other: func(a, b *tf, _, target, _ uint32) { a.remote(target, b, pkgB+"#other") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, b := newTF("go", "example.com/m/a", "linux-amd64"), newTF("go", "example.com/m/b", "linux-amd64")
			main, target := a.node(pkgA+"#main"), a.node(pkgA+"#target")
			other := b.node(pkgB + "#other")
			a.root(main, graph.TierCaller, graph.FactReached)
			a.edge(main, target, a.with(b, other), use(graph.UseOther))
			a.cand(target, "DS1002")
			c.other(a, b, main, target, other)
			r := solve(t, a, b)
			if got := holding(r, pkgA+"#target", graph.FactReached); got != c.want {
				t.Errorf("the target holds %s at %q, want %q", graph.FactReached, got, c.want)
			}
			if got, _ := published(t, r, "DS1002", pkgA+"#target"); got != (c.want == "" || c.want == graph.TierMark) {
				t.Errorf("the target's finding is published: %t", got)
			}
			if steps := r.Explain(r.Nodes(graph.Text(pkgA + "#target"))[0]); (len(steps) > 0) != (c.want != "") || len(steps) > 0 && !steps[len(steps)-1].Seed {
				t.Errorf("explain gives %+v, want a path to a seed only where the target is live", steps)
			}
		})
	}
}

// A copy of the core waits on the same declarations, however often one is solved.
func TestACopyWaitsOnTheSameDeclarations(t *testing.T) {
	t.Parallel()
	a, b := newTF("go", "example.com/m/a", "linux-amd64"), newTF("go", "example.com/m/b", "linux-amd64")
	b.node(pkgB + "#first")
	main, target := a.node(pkgA+"#main"), a.node(pkgA+"#target")
	other := a.node(pkgA + "#other")
	a.root(main, graph.TierCaller, graph.FactReached)
	a.root(other, graph.TierCaller, graph.FactReached)
	a.edge(main, target, a.with(a, other), use(graph.UseOther))
	c := New()
	send(t, c, b, a)
	for round := range 3 {
		r, err := c.Clone().Solve()
		if err != nil {
			t.Fatal(err)
		}
		if got := holding(r, pkgA+"#target", graph.FactReached); got != graph.TierCaller {
			t.Fatalf("solve %d: the target holds %s at %q, want %q", round, graph.FactReached, got, graph.TierCaller)
		}
	}
}

// A declaration two readings share keeps the callee only one reading of it
// calls: the Linux reading's root reaches it, and the node both share passes
// that to the Windows node, which calls the Windows-only callee.
func TestOneDeclarationKeepsEveryOccurrencesCallees(t *testing.T) {
	t.Parallel()
	linux := newTF("go", "example.com/m/a", "linux-amd64")
	main := linux.node(pkgA + "#main")
	shared := linux.node(pkgA + "#Render")
	linux.root(main, graph.TierCaller, graph.FactReached)
	linux.edge(main, shared)
	windows := newTF("go", "example.com/m/a", "windows-amd64")
	wshared := windows.node(pkgA+"#Render", func(n *graph.Node) {
		n.Spans = []graph.Span{{Path: windows.n("a.go"), Start: 10, End: 15, Line: 2, EndLine: 2, Column: 1}}
	})
	only := windows.node(pkgA + "#renderConsole")
	dead := windows.node(pkgA + "#unused")
	windows.edge(wshared, only)
	windows.cand(only, "DS1002")
	windows.cand(dead, "DS1002")
	r := solve(t, linux, windows)
	if !liveRef(r, pkgA+"#renderConsole") || !liveRef(r, pkgA+"#Render") {
		t.Fatal("the Windows-only callee of a shared ref is dead")
	}
	if p, _ := published(t, r, "DS1002", pkgA+"#renderConsole"); p {
		t.Error("the Windows-only callee is reported")
	}
	if p, _ := published(t, r, "DS1002", pkgA+"#unused"); !p {
		t.Error("the dead declaration of the Windows reading is not reported")
	}
}

// An edge gives the weakest of its own tier and the tier its source holds
// the facts it fires on at, and an edge waiting on a fact fires only once the
// source holds it.
func TestAnEdgeGivesTheWeakestTierItFiresOn(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux-amd64")
	held := f.node(pkgA + "#Held")
	callee := f.node(pkgA + "#callee")
	marked := f.node(pkgA + "#Marked")
	init := f.node(pkgA + "#init")
	gated := f.node(pkgA + "#gated")
	f.root(held, graph.TierExemption, graph.FactReached)
	f.edge(held, callee)
	f.edge(callee, marked, tier(graph.TierMark))
	f.root(init, graph.TierCaller, graph.FactReached)
	f.edge(init, gated, when(graph.FactEvaluated), gives(graph.FactReached))
	r := solve(t, f)
	for _, c := range []struct {
		ref  string
		fact graph.Fact
		want graph.Tier
	}{
		{"#callee", graph.FactReached, graph.TierExemption},
		{"#Marked", graph.FactReached, graph.TierMark},
		{"#gated", graph.FactReached, ""},
	} {
		if got := holding(r, pkgA+c.ref, c.fact); got != c.want {
			t.Errorf("%s holds %s at %q, want %q", c.ref, c.fact, got, c.want)
		}
	}

	f = newTF("go", "example.com/m/a", "linux-amd64")
	init = f.node(pkgA + "#init")
	gated = f.node(pkgA + "#gated")
	f.root(init, graph.TierMark, graph.FactEvaluated)
	f.root(init, graph.TierCaller, graph.FactReached)
	f.edge(init, gated, when(graph.FactEvaluated, graph.FactReached), gives(graph.FactReached))
	r = solve(t, f)
	if got := holding(r, pkgA+"#gated", graph.FactReached); got != graph.TierMark {
		t.Errorf("an edge waiting on two facts gives reached at %q, want mark, the weaker fact's tier", got)
	}
}

// An edge that names no facts to give, and waits on used, gives reached as one that waits
// on nothing does: code the analysis does not see uses the source, and not its callee.
func TestAReferenceThatWaitsOnUsedGivesReached(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	first := a.node(pkgA + "#first")
	second := a.node(pkgA + "#second")
	third := a.node(pkgA + "#third")
	a.root(first, graph.TierCaller, graph.FactUsed)
	a.edge(first, second, when(graph.FactUsed))
	a.edge(second, third, when(graph.FactReached))
	r := solve(t, a)
	if got := holding(r, pkgA+"#third", graph.FactReached); got != graph.TierCaller {
		t.Errorf("the callee's callee holds reached at %q, want %q", got, graph.TierCaller)
	}
}

// Test code reaches what it names and nothing further, whichever fragment states the
// reference of the production code it names.
func TestATestReachesNoFurtherThroughAReferenceAnotherFragmentStates(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	test := a.node(pkgA+"#TestCaller", inTest)
	caller := a.node(pkgA + "#caller")
	a.root(test, graph.TierCaller, graph.FactTest)
	a.edge(test, caller)
	b := newTF("go", "example.com/m/b", "linux-amd64")
	callee := b.node(pkgB + "#callee")
	b.remote(callee, a, pkgA+"#caller", func(e *graph.Edge) { e.From, e.To = e.To, e.From })
	r := solve(t, a, b)
	if got := holding(r, pkgA+"#caller", graph.FactTest); got != graph.TierCaller {
		t.Fatalf("what the test names holds test at %q, want %q", got, graph.TierCaller)
	}
	if got := holding(r, pkgB+"#callee", graph.FactTest); got != "" {
		t.Errorf("what that calls holds test at %q, want no fact", got)
	}
}

// A question's answer could use what the question names and, over every kind of edge,
// what that reaches, so none of it is reported as dead. What keeps the rest is no
// answer's to give.
func TestAQuestionKeepsWhatItsAnswerCouldReach(t *testing.T) {
	t.Parallel()
	a := newTF("ts", "a.ts", "default")
	asked := a.node("ts://a.ts#Options")
	method := a.node("ts://a.ts#Options.create")
	exported := a.node("ts://a.ts#exported")
	dead := a.node("ts://a.ts#dead")
	a.question(asked)
	a.edge(asked, method, tier(graph.TierExemption), when(graph.FactReached), gives(graph.FactReached, graph.FactUsed))
	a.edge(asked, exported, when(graph.FactUsed), gives(graph.FactReached, graph.FactWhole))
	a.cand(asked, "DS1002")
	a.cand(method, "DS1003")
	a.cand(exported, "DS1001")
	a.cand(dead, "DS1002")
	r := solve(t, a)
	if got := holding(r, "ts://a.ts#Options.create", graph.FactUsed); got != graph.TierQuestion {
		t.Errorf("the method a question's answer could reach holds used at %q, want %q", got, graph.TierQuestion)
	}
	for ref, code := range map[string]string{"#Options": "DS1002", "#Options.create": "DS1003", "#exported": "DS1001"} {
		if p, m := published(t, r, code, "ts://a.ts"+ref); p || m {
			t.Errorf("%s of %s is reported, which a question's answer could use", code, ref)
		}
	}
	if p, _ := published(t, r, "DS1002", "ts://a.ts#dead"); !p {
		t.Error("a declaration no answer could reach is not reported")
	}
}

// A narrowing finding holds where no answer could be a use from outside: one whose only
// further user is a neighbour a question names is reported, one with such a user in
// another package is not.
func TestAnAnswerDecidesOnlyTheUsesItCouldGive(t *testing.T) {
	t.Parallel()
	for _, outside := range []bool{false, true} {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		b := newTF("go", "example.com/m/b", "linux-amd64")
		exported := a.node(pkgA + "#Exported")
		a.cand(exported, "DS1501")
		main := a.node(pkgA + "#main")
		a.root(main, graph.TierCaller, graph.FactReached)
		a.edge(main, exported)
		if outside {
			b.question(b.node(pkgB + "#Asked"))
			b.remote(0, a, pkgA+"#Exported")
		} else {
			near := a.node(pkgA + "#near")
			a.question(near)
			a.edge(near, exported)
		}
		if p, _ := published(t, solve(t, a, b), "DS1501", pkgA+"#Exported"); p == outside {
			t.Errorf("used by an asked declaration of another package %t: DS1501 published %t", outside, p)
		}
	}
}

// DS1501 needs a live subject a live source uses: a dead export and one
// only a question holds are no narrowing subject.
func TestNoOutsideUseNeedsALiveUse(t *testing.T) {
	t.Parallel()
	for _, held := range []bool{true, false} {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		exported := a.node(pkgA + "#Exported")
		if held {
			a.question(exported)
		}
		a.cand(exported, "DS1501")
		if p, _ := published(t, solve(t, a), "DS1501", pkgA+"#Exported"); p {
			t.Errorf("held %v: DS1501 published with no live use", held)
		}
	}
}

// The conditions read the live in-edges by use: DS1301 needs a write and no
// read, DS1501 no use from another package, DS1403 only discarded results of
// a signature-free function nothing outside the analysis can call.
func TestTheConditionsReadTheLiveUses(t *testing.T) {
	t.Parallel()
	build := func(extra func(a *tf, main, field, fn uint32), library bool) *Result {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		main := a.node(pkgA + "#main")
		field := a.node(pkgA + "#T.field")
		fn := a.node(pkgA + "#Compute")
		a.root(main, graph.TierCaller, graph.FactReached)
		a.edge(main, field, use(graph.UseWrite))
		a.edge(main, fn, use(graph.UseDiscardResult))
		if library {
			a.library(fn)
		}
		if extra != nil {
			extra(a, main, field, fn)
		}
		a.cand(field, "DS1301")
		a.cand(fn, "DS1403", "signature-free", "true")
		a.cand(fn, "DS1501")
		return solve(t, a)
	}
	r := build(nil, false)
	for _, code := range []string{"DS1403", "DS1501"} {
		if p, _ := published(t, r, code, pkgA+"#Compute"); !p {
			t.Errorf("%s is not published", code)
		}
	}
	if p, _ := published(t, r, "DS1301", pkgA+"#T.field"); !p {
		t.Error("a written field nothing reads is not reported")
	}
	r = build(func(a *tf, main, field, fn uint32) {
		a.edge(main, field, use(graph.UseRead))
		a.edge(main, fn)
	}, false)
	if p, _ := published(t, r, "DS1301", pkgA+"#T.field"); p {
		t.Error("a field a live source reads is reported")
	}
	if p, _ := published(t, r, "DS1403", pkgA+"#Compute"); p {
		t.Error("a function whose result a caller uses is reported")
	}
	r = build(nil, true)
	if p, _ := published(t, r, "DS1403", pkgA+"#Compute"); p {
		t.Error("an exposed function's discarded result is reported")
	}
}

// A reference from another package makes DS1501 not hold, whether its
// source is live or dead: either names the export from outside.
func TestAnOutsideReferenceWithholdsDS1501(t *testing.T) {
	t.Parallel()
	for _, live := range []bool{true, false} {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		b := newTF("go", "example.com/m/b", "linux-amd64")
		exported := a.node(pkgA + "#Exported")
		local := a.node(pkgA + "#local")
		a.root(local, graph.TierCaller, graph.FactReached)
		a.edge(local, exported)
		a.cand(exported, "DS1501")
		caller := b.node(pkgB + "#Caller")
		if live {
			b.root(caller, graph.TierCaller, graph.FactReached)
		}
		b.remote(caller, a, pkgA+"#Exported")
		r := solve(t, a, b)
		if p, _ := published(t, r, "DS1501", pkgA+"#Exported"); p {
			t.Errorf("caller live %v: DS1501 published %v", live, p)
		}
	}
}

// A failed or missing target reading holds its language's whole target; a
// declared consumer's does not.
func TestALostReadingHoldsItsTarget(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		state    graph.State
		consumer bool
		held     bool
	}{
		{"missing", graph.StateMissing, false, true},
		{"failed", graph.StateFailed, false, true},
		{"consumer", graph.StateFailed, true, false},
	} {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		dead := a.node(pkgA + "#dead")
		a.cand(dead, "DS1002")
		lost := graph.CoverageEntry{Subject: graph.Text("example.com/m/b"), Configuration: graph.Text("linux-amd64"), State: c.state, Consumer: c.consumer}
		if c.state == graph.StateFailed {
			lost.Class = graph.Text("type-check")
		}
		a.coverage = []graph.CoverageEntry{{Subject: graph.Text("example.com/m/a"), Configuration: graph.Text("linux-amd64"), State: graph.StateLoaded}, lost}
		core := New()
		send(t, core, a)
		r, err := core.Solve()
		if err != nil {
			t.Fatal(err)
		}
		if p, _ := published(t, r, "DS1002", pkgA+"#dead"); p == c.held {
			t.Errorf("%s: the dead declaration published %v", c.name, p)
		}
	}
}

// A test-only declaration holds test and nothing else; DS1103 also needs
// every node its test tests dead.
func TestTestOnlyReadsTheTestFact(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	helper := a.node(pkgA + "#helper")
	target := a.node(pkgA + "#target")
	test := a.node(pkgA+"#TestTarget", inTest)
	a.root(test, graph.TierCaller, graph.FactTest)
	a.edge(test, helper)
	a.cand(helper, "DS1102")
	a.cand(target, "DS1002")
	a.cand(test, "DS1103", "target", pkgA+"#target")
	r := solve(t, a)
	if p, _ := published(t, r, "DS1102", pkgA+"#helper"); !p {
		t.Error("a declaration only a test reaches is not test-only")
	}
	if p, _ := published(t, r, "DS1103", pkgA+"#TestTarget"); !p {
		t.Error("a test of a dead declaration is not reported")
	}
	a.root(target, graph.TierCaller, graph.FactReached)
	r = solve(t, a)
	if p, _ := published(t, r, "DS1103", pkgA+"#TestTarget"); p {
		t.Error("a test of a live declaration is reported")
	}
}

// A library's published function holds no fact, so it is reported, but what
// it calls is reached, as an outside caller would reach it, and explained
// through the published function's edge.
func TestAPublishedRootReachesWhatItCalls(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	api := a.node(pkgA + "#API")
	helper := a.node(pkgA + "#helper")
	a.library(api)
	a.edge(api, helper)
	a.cand(api, "DS1001")
	a.cand(helper, "DS1002")
	r := solve(t, a)
	if p, _ := published(t, r, "DS1001", pkgA+"#API"); !p {
		t.Error("a published function nothing calls is not reported")
	}
	if p, _ := published(t, r, "DS1002", pkgA+"#helper"); p {
		t.Error("what a published function calls is reported")
	}
	steps := r.Explain(r.Nodes(graph.Text(pkgA + "#helper"))[0])
	if len(steps) != 2 || steps[0].Reason != "reference" || !steps[1].Seed || steps[1].Reason != "library-api" || r.Ref(steps[0].From).Value != pkgA+"#API" {
		t.Errorf("explain gives %+v, want the reference from API then the library-api root", steps)
	}
}

// A member of a dead type falls with it: only the type is reported.
func TestAMemberFallsWithItsDeadOwner(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	typ := a.node(pkgA + "#ledger")
	field := a.node(pkgA+"#ledger.total", func(n *graph.Node) { n.Owner = &typ })
	a.cand(typ, "DS1002")
	a.cand(field, "DS1003")
	r := solve(t, a)
	for _, f := range r.Findings() {
		if f.Marked != (f.Code == "DS1002") {
			t.Errorf("%s %s reported %v", f.Code, f.Ref.Value, f.Marked)
		}
	}
}

// Code the analysis does not see may read a field an exemption holds, so a
// write-only candidate on it is not published.
func TestAnUnseenUseHoldsAgainstNoUse(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	main := a.node(pkgA + "#main")
	field := a.node(pkgA + "#T.F")
	a.root(main, graph.TierCaller, graph.FactReached)
	a.edge(main, field, func(e *graph.Edge) { e.Use = graph.UseWrite })
	a.cand(field, "DS1301")
	if p, _ := published(t, solve(t, a), "DS1301", pkgA+"#T.F"); !p {
		t.Error("a field only written is not write-only")
	}
	a.root(field, graph.TierExemption, graph.FactUsed)
	if p, _ := published(t, solve(t, a), "DS1301", pkgA+"#T.F"); p {
		t.Error("a field unseen code uses is write-only")
	}
}

// A declaration test code reads whole holds test and test-whole, and is still
// test-only; one production code also reaches is not.
func TestTestOnlyAllowsAWholeRead(t *testing.T) {
	t.Parallel()
	a := newTF("ts", "src/a.ts", "tsconfig.json")
	test := a.node("ts://p/src/a.ts#suite", inTest)
	table := a.node("ts://p/src/a.ts#table")
	a.root(test, graph.TierCaller, graph.FactTest)
	a.edge(test, table, func(e *graph.Edge) { e.Gives = []graph.Fact{graph.FactTest, graph.FactTestWhole} })
	a.cand(table, "DS1102")
	if p, _ := published(t, solve(t, a), "DS1102", "ts://p/src/a.ts#table"); !p {
		t.Error("a declaration only a test reads whole is not test-only")
	}
	a.root(table, graph.TierCaller, graph.FactReached)
	if p, _ := published(t, solve(t, a), "DS1102", "ts://p/src/a.ts#table"); p {
		t.Error("a declaration production code reaches is test-only")
	}
}

// A declaration mark withholds its subject and the subject's callees in the
// marked view only; a part mark withholds only the candidates it binds.
func TestAMarkWithholdsOnlyInTheMarkedView(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	kept := a.node(pkgA + "#kept")
	callee := a.node(pkgA + "#callee")
	other := a.node(pkgA + "#other")
	a.edge(kept, callee)
	a.cand(kept, "DS1002")
	a.cand(callee, "DS1002")
	part := a.cand(other, "DS1002")
	a.mark(true, []uint32{kept}, nil, "DS1002")
	a.mark(false, nil, []uint32{part}, "DS1002")
	r := solve(t, a)
	for _, ref := range []string{"#kept", "#callee", "#other"} {
		p, m := published(t, r, "DS1002", pkgA+ref)
		if !p || m {
			t.Errorf("%s: unmarked %v marked %v, want true false", ref, p, m)
		}
	}
}

// A declaration mark makes its subject live under both relations: an edge
// that fires on reach alone, as the TypeScript front end writes them, gives
// its target the fact in the marked view.
func TestADeclarationMarkGivesReach(t *testing.T) {
	t.Parallel()
	a := newTF("ts", "src/a.ts", "tsconfig.json")
	kept := a.node("ts://p/src/a.ts#kept")
	callee := a.node("ts://p/src/a.ts#callee")
	a.edge(kept, callee, func(e *graph.Edge) {
		e.When = []graph.Fact{graph.FactReached}
		e.Gives = []graph.Fact{graph.FactReached}
	})
	a.cand(callee, "DS1002")
	a.mark(true, []uint32{kept}, nil, "DS1002")
	if p, m := published(t, solve(t, a), "DS1002", "ts://p/src/a.ts#callee"); !p || m {
		t.Errorf("callee of a marked declaration: unmarked %v marked %v, want true false", p, m)
	}
}

// Explain walks the predecessors from a node back to the seed that holds it.
func TestExplainEndsAtTheSeed(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	b := newTF("go", "example.com/m/b", "linux-amd64")
	main := a.node(pkgA + "#main")
	mid := a.node(pkgA + "#mid")
	a.root(main, graph.TierCaller, graph.FactReached)
	a.edge(main, mid)
	a.remote(mid, b, pkgB+"#Leaf")
	b.node(pkgB + "#Leaf")
	r := solve(t, a, b)
	steps := r.Explain(r.Nodes(graph.Text(pkgB + "#Leaf"))[0])
	if len(steps) != 3 || !steps[2].Seed || steps[2].Reason != "main" || steps[0].Reason != "reference" {
		t.Fatalf("explain gives %+v, want two references then the main root", steps)
	}
	if r.Ref(steps[0].From).Value != pkgA+"#mid" || r.Ref(steps[1].From).Value != pkgA+"#main" {
		t.Errorf("explain names %s and %s", r.Ref(steps[0].From).Value, r.Ref(steps[1].From).Value)
	}
}

// DS1502 reads another module where DS1501 reads another package: a use from
// another package of the same module keeps the DS1501 out and the DS1502
// in, and a use from another module keeps both out.
func TestNoOutsideUseReadsModulesForDS1502(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name               string
		callerModule       string
		want1501, want1502 bool
	}{
		{name: "same module", callerModule: "example.com/m", want1502: true},
		{name: "other module", callerModule: "example.com/other"},
		{name: "own package", callerModule: "", want1501: true},
	} {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		if c.callerModule == "" {
			a = newTF("go", "example.com/m/b", "linux-amd64-caller")
			a.key.Package = graph.Text("example.com/m/b")
		}
		b := newTF("go", "example.com/m/b", "linux-amd64")
		a.module, b.module = cmp.Or(c.callerModule, "example.com/m"), "example.com/m"
		caller := a.node(pkgA + "#Caller")
		a.root(caller, graph.TierCaller, graph.FactReached)
		exported := b.node(pkgB + "#Exported")
		a.remote(caller, b, pkgB+"#Exported")
		b.cand(exported, "DS1501")
		b.cand(exported, "DS1502")
		r := solve(t, a, b)
		if p, _ := published(t, r, "DS1501", pkgB+"#Exported"); p != c.want1501 {
			t.Errorf("%s: DS1501 published = %t, want %t", c.name, p, c.want1501)
		}
		if p, _ := published(t, r, "DS1502", pkgB+"#Exported"); p != c.want1502 {
			t.Errorf("%s: DS1502 published = %t, want %t", c.name, p, c.want1502)
		}
	}
}

// A DS1403 candidate about one result reads that result alone: a call that
// reads the first result and drops the second drops only the second.
func TestAResultCandidateReadsItsOwnIndex(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	main := a.node(pkgA + "#main")
	fn := a.node(pkgA + "#Save")
	a.root(main, graph.TierCaller, graph.FactReached)
	a.edge(main, fn, use(graph.UseCall), func(e *graph.Edge) { e.Discards = []uint32{0} })
	for i := range uint32(2) {
		k := a.cand(fn, "DS1403", "signature-free", "true", "ref", pkgA+"#Save.result"+string(rune('0'+i)))
		a.cands[k].Subject.Part = &graph.Span{Path: a.n("a.go"), Start: 11 + i, End: 12 + i, Line: 2, EndLine: 2, Column: 2 + i}
		a.cands[k].Condition[0].Result = &i
	}
	r := solve(t, a)
	got := map[string]bool{}
	for _, f := range r.Findings() {
		got[r.PartRef(f.Candidate)] = f.Published
	}
	if !got[pkgA+"#Save.result0"] || got[pkgA+"#Save.result1"] {
		t.Errorf("published = %v, want the dropped result 0 alone", got)
	}
}

// A constant a function body declares is a node of its own whose candidate
// names the enclosing declaration's ref: the core decides it by its own
// fate, and a declaration mark on the enclosing node withholds it.
func TestALocalDeclarationIsReportedUnderItsEnclosingRef(t *testing.T) {
	t.Parallel()
	build := func(marked bool) *Result {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		main := a.node(pkgA + "#main")
		used := a.node("a.go:2:8")
		unused := a.node("a.go:3:8")
		a.root(main, graph.TierCaller, graph.FactReached)
		a.edge(main, used, use(graph.UseRead))
		a.cand(main, "DS1002")
		a.cand(used, "DS1002", "ref", pkgA+"#main")
		a.cand(unused, "DS1002", "ref", pkgA+"#main")
		if marked {
			a.mark(true, []uint32{main}, nil, "DS1002")
		}
		return solve(t, a)
	}
	for _, marked := range []bool{false, true} {
		r := build(marked)
		var got []string
		for _, f := range r.Findings() {
			if f.Marked {
				got = append(got, f.Ref.Value+"@"+r.PartRef(f.Candidate))
			}
		}
		want := []string{"a.go:3:8@" + pkgA + "#main"}
		if marked {
			want = nil
		}
		if !slices.Equal(got, want) {
			t.Errorf("marked %t: published %q, want %q", marked, got, want)
		}
	}
}
