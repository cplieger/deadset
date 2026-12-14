package core

import (
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// An ignore entry naming a dead declaration by code, ref and path is an exact
// mark: the marked view holds the declaration and what it reaches, the
// unmarked view still publishes its finding. An entry whose path names
// another file, and a part entry, bind as their code and path say.
func TestRecordsResolveByCodeRefAndPath(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux/amd64")
	kept := f.node(pkgA + "#Kept")
	callee := f.node(pkgA + "#Callee")
	other := f.node(pkgA + "#Other")
	f.edge(kept, callee)
	f.cand(kept, "DS1001")
	f.cand(callee, "DS1001")
	f.cand(other, "DS1001")
	part := f.cand(other, "DS1401", "ref", pkgA+"#Other.result")
	f.cands[part].Subject.Part = &graph.Span{Path: f.n("a.go"), Start: 31, End: 32, Line: 4, EndLine: 4, Column: 2}
	f.cands[part].Condition = []graph.Predicate{{Op: graph.OpAlways}}

	c := New()
	send(t, c, f)
	c.Record("DS1001", pkgA+"#Kept", "a.go", "kept", "ignore", 0)
	c.Record("DS1001", pkgA+"#Other", "b.go", "elsewhere", "ignore", 1)
	c.Record("DS1401", pkgA+"#Other.result", "a.go", "wanted", "baseline", 2)
	r, err := c.Solve()
	if err != nil {
		t.Fatal(err)
	}
	if un, marked := published(t, r, "DS1001", pkgA+"#Kept"); !un || marked {
		t.Errorf("Kept published = %t, marked = %t, want true and false", un, marked)
	}
	if un, marked := published(t, r, "DS1001", pkgA+"#Callee"); !un || marked {
		t.Errorf("Callee published = %t, marked = %t, want the mark to hold what Kept reaches", un, marked)
	}
	if un, marked := published(t, r, "DS1001", pkgA+"#Other"); !un || !marked {
		t.Errorf("Other published = %t, marked = %t, want an entry naming b.go to bind nothing", un, marked)
	}
	for _, fd := range r.Findings() {
		if fd.Code == "DS1401" && (!fd.Published || fd.Marked) {
			t.Errorf("DS1401 part published = %t, marked = %t, want the part row to withhold it", fd.Published, fd.Marked)
		}
	}
	marks := r.Marks()
	if len(marks) != 3 {
		t.Fatalf("Marks = %+v, want the three records", marks)
	}
	want := [][]string{{pkgA + "#Kept"}, nil, {pkgA + "#Other"}}
	for i, m := range marks {
		if m.Record != i || !slices.Equal(m.Bound, want[i]) {
			t.Errorf("Marks[%d] = record %d bound %q, want record %d bound %q", i, m.Record, m.Bound, i, want[i])
		}
	}
	if !marks[0].Exact || marks[2].Exact {
		t.Errorf("Marks exact = %t, %t, want the declaration record exact and the part record not", marks[0].Exact, marks[2].Exact)
	}
}

// An ignore entry naming a code whose subject kinds.json's remedies give no
// suppression, a file's DS1602, binds nothing: the finding stays published in
// both views.
func TestARecordOfAnUnnameableCodeBindsNothing(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux/amd64")
	file := f.node(pkgA+"#File", func(n *graph.Node) { n.Kind = f.n("file") })
	f.cand(file, "DS1602")

	c := New()
	send(t, c, f)
	c.Record("DS1602", pkgA+"#File", "a.go", "kept for a tool", "ignore", 0)
	r, err := c.Solve()
	if err != nil {
		t.Fatal(err)
	}
	if un, marked := published(t, r, "DS1602", pkgA+"#File"); !un || !marked {
		t.Errorf("DS1602 published = %t, marked = %t, want both views to publish it", un, marked)
	}
	if marks := r.Marks(); len(marks) != 1 || marks[0].Bound != nil || len(marks[0].Withholds) != 0 {
		t.Errorf("Marks = %+v, want one record binding nothing", marks)
	}
}

// A question's hold is a gap: Held reports it for the ref it holds and a
// code one of its candidates carries, which a record of that code could match.
func TestHeldNamesWhatAQuestionHolds(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux/amd64")
	held := f.node(pkgA + "#Held")
	f.cand(held, "DS1002")
	f.cand(f.node(pkgA+"#Free"), "DS1002")
	f.question(held)
	r := solve(t, f)
	if !r.Held("DS1002", pkgA+"#Held") || r.Held("DS1002", pkgA+"#Free") || r.Held("DS1001", pkgA+"#Held") {
		t.Errorf("Held = %t, %t, %t, want true for the question's node under its candidate's code only",
			r.Held("DS1002", pkgA+"#Held"), r.Held("DS1002", pkgA+"#Free"), r.Held("DS1001", pkgA+"#Held"))
	}
}

// A clone solves on its own: records added to it reach neither the core it
// was cloned from nor another clone.
func TestCloneSolvesApart(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux/amd64")
	n := f.node(pkgA + "#Dead")
	f.cand(n, "DS1001")
	c := New()
	send(t, c, f)
	one := c.Clone()
	one.Record("DS1001", pkgA+"#Dead", "a.go", "kept", "baseline", 0)
	r1, err := one.Solve()
	if err != nil {
		t.Fatal(err)
	}
	r0, err := c.Solve()
	if err != nil {
		t.Fatal(err)
	}
	if _, marked := published(t, r1, "DS1001", pkgA+"#Dead"); marked {
		t.Error("the clone's record does not withhold the clone's finding")
	}
	if _, marked := published(t, r0, "DS1001", pkgA+"#Dead"); !marked || len(r0.Marks()) != 0 {
		t.Error("the clone's record reached the core it was cloned from")
	}
}
