package core

import (
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// confidences is each published finding's confidence by ref name.
func confidences(r *Result) map[string]vocab.Class {
	out := map[string]vocab.Class{}
	for _, f := range r.Findings() {
		if f.Published {
			ref := f.Ref.Value
			out[ref[strings.LastIndex(ref, "#")+1:]] = f.Confidence
		}
	}
	return out
}

// capNode gives node n an evidence cap at class.
func (f *tf) capNode(n uint32, class string) {
	f.nodes[n].Caps = append(f.nodes[n].Caps, graph.Cap{Class: f.n(class), Row: f.n("unlisted")})
}

// solveWith folds the fragments, lets plan add the host's records, then solves.
func solveWith(t *testing.T, plan func(*Core), frags ...*tf) *Result {
	t.Helper()
	c := New()
	send(t, c, frags...)
	plan(c)
	r, err := c.Solve()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The exposed surface takes G3's class: possible with no declared consumer,
// probable when a declared consumer was not read, certain when every one was.
func TestTheExposedSurfaceTakesItsConsumersClass(t *testing.T) {
	t.Parallel()
	build := func(consumer graph.State) []*tf {
		f := newTF("go", "example.com/m/a", "linux-amd64")
		api := f.node(pkgA + "#API")
		f.library(api)
		f.cand(api, "DS1002")
		switch consumer {
		case graph.StateLoaded:
			u := newTF("go", "example.com/user", "linux-amd64")
			u.node("go://example.com/user#main")
			u.coverage = []graph.CoverageEntry{{Subject: u.key.Package, Configuration: u.configs[0], State: consumer, Consumer: true}}
			return []*tf{f, u}
		case graph.StateMissing:
			f.coverage = []graph.CoverageEntry{
				{Subject: f.key.Package, Configuration: f.configs[0], State: graph.StateLoaded},
				{Subject: graph.Text("example.com/user"), Configuration: f.configs[0], State: consumer, Consumer: true},
			}
		default:
		}
		return []*tf{f}
	}
	for _, tc := range []struct {
		name  string
		r     *Result
		class vocab.Class
	}{
		{"no consumer", solve(t, build("")...), vocab.Possible},
		{"consumer loaded", solve(t, build(graph.StateLoaded)...), vocab.Certain},
		{"consumer missing", solve(t, build(graph.StateMissing)...), vocab.Probable},
	} {
		if got := confidences(tc.r)["API"]; got != tc.class {
			t.Errorf("%s: the exposed declaration is %q, want %q", tc.name, got, tc.class)
		}
	}
}

// A root's cap reaches every member of its component; an unread scope lowers
// its package's findings and no other's.
func TestCapsAndUnreadScopesLowerTheClass(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux-amd64")
	root := f.node(pkgA + "#Named")
	callee := f.node(pkgA + "#callee")
	f.edge(root, callee)
	f.capNode(root, "possible")
	f.cand(root, "DS1002")
	f.cand(callee, "DS1002")
	g := newTF("go", "example.com/m/b", "linux-amd64")
	inB := g.node(pkgB + "#dead")
	g.cand(inB, "DS1002")
	h := newTF("go", "example.com/m/c", "linux-amd64")
	inC := h.node("go://example.com/m/c#dead")
	h.cand(inC, "DS1002")
	used := h.node("go://example.com/m/c#used")
	h.root(used, graph.TierCaller, graph.FactReached)
	h.cands[h.cand(used, "DS1401")].Subject.Part = &graph.Span{Path: h.n("a.go"), Start: 1, End: 2, Line: 1, EndLine: 1, Column: 2}
	h.unread = []graph.Unread{{Scope: graph.ScopePackage, Paths: []graph.Name{h.n("c/_x/x.go")}, Class: h.n("unlisted")}}
	got := confidences(solve(t, f, g, h))
	if got["Named"] != vocab.Possible || got["callee"] != vocab.Possible {
		t.Errorf("a capped root's component is %v, want possible throughout", got)
	}
	if got["dead"] == "" {
		t.Fatal("no finding on the dead declarations")
	}
	r := solve(t, f, g, h)
	for _, fd := range r.Findings() {
		want := vocab.Certain
		if strings.HasPrefix(fd.Ref.Value, "go://example.com/m/c#") {
			want = vocab.Possible
		}
		if fd.Ref.Value != pkgA+"#Named" && fd.Ref.Value != pkgA+"#callee" && fd.Confidence != want {
			t.Errorf("%s is %q, want %q", fd.Ref.Value, fd.Confidence, want)
		}
	}
}

// Production code only tests use is possible as its own finding: the root of
// its component keeps its class.
func TestTestOnlyUseIsTheFindingsOwnPossible(t *testing.T) {
	t.Parallel()
	f := newTF("go", "example.com/m/a", "linux-amd64")
	root := f.node(pkgA + "#Root")
	helper := f.node(pkgA + "#helper")
	test := f.node(pkgA+"#TestHelper", inTest)
	f.root(test, graph.TierCaller, graph.FactTest)
	f.edge(test, helper)
	f.edge(root, helper)
	f.cand(root, "DS1002")
	f.cand(helper, "DS1102")
	got := confidences(solve(t, f))
	if got["Root"] != vocab.Certain || got["helper"] != vocab.Possible {
		t.Errorf("confidences %v, want Root certain and helper possible", got)
	}
}

// What the top-level code of a file only tests use calls is in that set too,
// in another file a production declaration reaches: deleting it breaks the
// test, so its finding is possible, whether or not an exemption holds a
// declaration of the file.
func TestTopLevelCallOfATestUsedFileIsPossible(t *testing.T) {
	t.Parallel()
	const app = "ts://@example/app/"
	for _, exempt := range []bool{false, true} {
		f := newTF("ts", "@example/app", "tsconfig.json")
		main := f.node(app + "main.ts#main")
		live := f.node(app + "lib.ts#live")
		warm := f.node(app + "lib.ts#warm")
		file := f.node(app+"support/loader.ts#", func(n *graph.Node) { n.Kind = f.n("file") })
		load := f.node(app + "support/loader.ts#load")
		test := f.node(app+"loader.test.ts#testLoad", inTest)
		f.root(main, graph.TierCaller, graph.FactReached)
		f.root(test, graph.TierCaller, graph.FactTest)
		f.edge(main, live)
		f.edge(test, load)
		f.edge(test, file)
		f.edge(file, warm, when(graph.FactReached), gives(graph.FactReached))
		if exempt {
			f.roots = append(f.roots, graph.Root{Node: file, Tier: graph.TierExemption, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactEvaluated}, Reason: f.n(string(vocab.SerializationContract))})
		}
		f.cand(warm, "DS1001")
		for _, fd := range solve(t, f).Findings() {
			if fd.Node == int(warm) && (fd.Class != vocab.Possible || fd.Confidence != vocab.Possible) {
				t.Errorf("warm is class %q at %q with an exemption in its file %t, want possible at possible", fd.Class, fd.Confidence, exempt)
			}
		}
	}
}

// A file only tests use stays one where an answer might call another declaration of it:
// what may be called lifts no cap.
func TestAnAskedNeighbourLiftsNoTestOnlyCap(t *testing.T) {
	t.Parallel()
	const app = "ts://@example/app/"
	for _, called := range []bool{false, true} {
		f := newTF("ts", "@example/app", "tsconfig.json")
		load := f.node(app + "support.ts#load")
		other := f.node(app + "support.ts#other")
		test := f.node(app+"a.test.ts#testLoad", inTest)
		f.root(test, graph.TierCaller, graph.FactTest)
		f.edge(test, load, when(graph.FactTest), gives(graph.FactTest))
		f.question(other)
		want := vocab.Possible
		if called {
			f.root(other, graph.TierCaller, graph.FactReached)
			want = vocab.Certain
		}
		f.cand(load, "DS1102")
		for _, fd := range solve(t, f).Findings() {
			if !fd.Published || fd.Confidence != want {
				t.Errorf("neighbour called %t: published %t at %q, want %q", called, fd.Published, fd.Confidence, want)
			}
		}
	}
}

// A type a test names in a file only tests use is possible too, though the
// naming keeps no type; one of a file production code reaches keeps its class.
func TestATypeATestNamesInATestUsedFileIsPossible(t *testing.T) {
	t.Parallel()
	const app = "ts://@example/app/"
	f := newTF("ts", "@example/app", "tsconfig.json")
	main := f.node(app + "main.ts#main")
	live := f.node(app + "lib.ts#live")
	named := func(n *graph.Node) { n.Kind, n.TestNamed = f.n("interface"), true }
	helped := f.node(app+"recorded.ts#Frames", named)
	shared := f.node(app+"lib.ts#Shared", named)
	f.root(main, graph.TierCaller, graph.FactReached)
	f.edge(main, live)
	f.cand(helped, "DS1201")
	f.cand(shared, "DS1201")
	got := confidences(solve(t, f))
	if got["Frames"] != vocab.Possible || got["Shared"] != vocab.Certain {
		t.Errorf("confidences %v, want Frames possible and Shared certain", got)
	}
}

// Two dead roots share a component, and with it the lower root's confidence, where the
// node both reference is dead. A node an exemption or a caller holds joins nothing.
func TestTheComponentCapEndsAtALiveNode(t *testing.T) {
	t.Parallel()
	for held, want := range map[graph.Tier]vocab.Class{
		"":                  vocab.Possible,
		graph.TierExemption: vocab.Certain,
		graph.TierCaller:    vocab.Certain,
	} {
		f := newTF("go", "example.com/m/a", "linux-amd64")
		outer := f.node(pkgA + "#outer")
		shared := f.node(pkgA + "#Embedded")
		other := f.node(pkgA + "#other")
		if held != "" {
			f.root(shared, held, graph.FactUsed)
		}
		f.edge(outer, shared)
		f.edge(other, shared)
		f.capNode(outer, "possible")
		f.cand(outer, "DS1002")
		f.cand(other, "DS1002")
		if got := confidences(solve(t, f)); got["outer"] != vocab.Possible || got["other"] != want {
			t.Errorf("shared held at %q: confidences %v, want outer possible and other %q", held, got, want)
		}
	}
}

// confidence.25: a dead declaration dead code references is probable at most
// until the roots are complete, and a computed load lifts no cap.
func TestUnseenRootsCapDeclarationsOnlyDeadCodeReferences(t *testing.T) {
	t.Parallel()
	build := func(note bool) *tf {
		f := newTF("ts", "web", "tsconfig.json")
		head := f.node("ts://web/a.ts#head")
		tail := f.node("ts://web/a.ts#tail")
		f.edge(head, tail)
		f.cand(head, "DS1002")
		f.cand(tail, "DS1002")
		if note {
			f.notes = append(f.notes, graph.Note{Code: f.n("computed-load"), Path: f.n("a.ts"), Text: f.n("import(x)")})
		}
		return f
	}
	for _, tc := range []struct {
		name     string
		complete bool
		note     bool
		want     vocab.Class
	}{
		{"roots incomplete", false, false, vocab.Probable},
		{"roots complete", true, false, vocab.Certain},
		{"computed load", true, true, vocab.Probable},
	} {
		got := confidences(solveWith(t, func(c *Core) { c.RootsCap("ts", tc.complete) }, build(tc.note)))
		if got["tail"] != tc.want {
			t.Errorf("%s: the referenced dead declaration is %q, want %q", tc.name, got["tail"], tc.want)
		}
		if got["head"] != vocab.Certain {
			t.Errorf("%s: the declaration nothing references is %q, want certain", tc.name, got["head"])
		}
	}
}
