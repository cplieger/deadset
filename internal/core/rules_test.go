package core

import (
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// rootOf reports whether the published finding of code on ref is a root of
// its component.
func rootOf(t *testing.T, r *Result, code, ref string) bool {
	t.Helper()
	for _, f := range r.Findings() {
		if f.Code == code && f.Ref.Value == ref && f.Published {
			return f.Root
		}
	}
	t.Fatalf("no published %s on %s", code, ref)
	return false
}

// A published export another production declaration names, dead or live,
// stays out of the findings: a dead chain into it is reported one link at a
// time.
func TestAPublishedExportAReferenceNamesIsHeld(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	caller := a.node(pkgA + "#Caller")
	api := a.node(pkgA + "#API")
	a.library(caller)
	a.library(api)
	a.edge(caller, api)
	a.cand(caller, "DS1001")
	a.cand(api, "DS1001")
	r := solve(t, a)
	if p, _ := published(t, r, "DS1001", pkgA+"#API"); p {
		t.Error("a published export a reference names is reported")
	}
	if p, _ := published(t, r, "DS1001", pkgA+"#Caller"); !p {
		t.Error("the published export nothing names is not reported")
	}
}

// A published test of dead code withholds its node's dead-code candidate:
// the test of dead code stands for it.
func TestATestOfDeadCodeWithholdsItsDeadCodeFinding(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	test := a.node(pkgA+"#TestOld", inTest)
	old := a.node(pkgA + "#Old")
	a.edge(test, old)
	a.cand(test, "DS1002")
	a.cand(test, "DS1103", "target", pkgA+"#Old")
	a.cand(old, "DS1001")
	r := solve(t, a)
	if p, _ := published(t, r, "DS1103", pkgA+"#TestOld"); !p {
		t.Fatal("the test of dead code is not reported")
	}
	if p, _ := published(t, r, "DS1002", pkgA+"#TestOld"); p {
		t.Error("the test of dead code is also reported as unused")
	}
}

// A test sharing a test-support declaration with a test of live code is no
// test of dead code.
func TestSharedSupportCountsAsALiveTarget(t *testing.T) {
	t.Parallel()
	a := newTF("go", "example.com/m/a", "linux-amd64")
	live := a.node(pkgA + "#Live")
	dead := a.node(pkgA + "#Dead")
	helper := a.node(pkgA+"#helper", inTest)
	testLive := a.node(pkgA+"#TestLive", inTest)
	testDead := a.node(pkgA+"#TestDead", inTest)
	a.root(live, graph.TierCaller, graph.FactReached)
	for _, test := range []uint32{testLive, testDead} {
		a.root(test, graph.TierCaller, graph.FactTest)
		a.edge(test, helper)
	}
	a.edge(testLive, live)
	a.edge(testDead, dead)
	a.cand(testLive, "DS1103", "target", pkgA+"#Live", "support", pkgA+"#helper")
	a.cand(testDead, "DS1103", "target", pkgA+"#Dead", "support", pkgA+"#helper")
	r := solve(t, a)
	if p, _ := published(t, r, "DS1103", pkgA+"#TestDead"); p {
		t.Error("a test sharing support with a live test is reported as a test of dead code")
	}
}

// A module node no finding is about joins its declarations' component only
// while neither it nor any of them holds a fact.
func TestALiveModuleIsNoDeletionOwner(t *testing.T) {
	t.Parallel()
	for _, moduleLive := range []bool{true, false} {
		a := newTF("ts", "a.ts", "default")
		module := a.node("ts://a.ts#", func(n *graph.Node) { n.Reportable = false })
		used := a.node("ts://a.ts#used", func(n *graph.Node) { n.Owner = &module })
		spare := a.node("ts://a.ts#spare", func(n *graph.Node) { n.Owner = &module })
		if moduleLive {
			a.root(used, graph.TierCaller, graph.FactReached)
		}
		a.cand(used, "DS1001")
		a.cand(spare, "DS1001")
		r := solve(t, a)
		if got := rootOf(t, r, "DS1001", "ts://a.ts#spare"); got != moduleLive {
			t.Errorf("module with a live member %v: spare is a root %v", moduleLive, got)
		}
	}
}

// DS1301 counts a call through a variable as a read, and needs a subject
// production code holds.
func TestWriteOnlyReadsEveryUseButAWrite(t *testing.T) {
	t.Parallel()
	for _, u := range []graph.Use{graph.UseCall, graph.UseWrite} {
		a := newTF("go", "example.com/m/a", "linux-amd64")
		main := a.node(pkgA + "#main")
		v := a.node(pkgA + "#v")
		a.root(main, graph.TierCaller, graph.FactReached)
		a.edge(main, v, use(graph.UseWrite))
		if u != graph.UseWrite {
			a.edge(main, v, use(u))
		}
		a.cand(v, "DS1301")
		r := solve(t, a)
		if p, _ := published(t, r, "DS1301", pkgA+"#v"); p != (u == graph.UseWrite) {
			t.Errorf("use %s besides a write: DS1301 published %v", u, p)
		}
	}
}
