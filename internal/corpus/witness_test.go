package corpus_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// TestWitness holds each fixture's witnesses to the core, one subtest per
// language the fixture renders a witness for, named <language>/<fixture>: the
// fixture's rendering, analyzed in process as the host analyzes it, must hold
// each live subject live and leave each dead neighbour dead in production,
// dead or live only through test code, and the live
// subject's explanation must carry the witness reason. A fixture that should
// name a witness and names none fails here too.
func TestWitness(t *testing.T) {
	for _, err := range corpus.Check(contract.Corpus()) {
		if errors.Is(err, corpus.ErrMissingWitness) {
			t.Error(err)
		}
	}
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: corpus.Load: %v", err)
	}
	for _, language := range []string{string(vocab.Go), string(vocab.TS)} {
		t.Run(language, func(t *testing.T) {
			if _, ok := commands[language]; !ok && language == string(vocab.TS) {
				t.Skipf("%s names no deadset-ts executable", tsVariable)
			}
			for i := range fixtures {
				fixture := &fixtures[i]
				if !slices.Contains(fixture.Expect.Languages, language) || !slices.ContainsFunc(fixture.Expect.Witnesses, func(w corpus.Witness) bool { return w.AppliesTo(language) }) {
					continue
				}
				t.Run(fixture.Name, func(t *testing.T) {
					t.Parallel()
					checkWitness(t, fixture, language)
				})
			}
		})
	}
}

func checkWitness(t *testing.T, fixture *corpus.Fixture, language string) {
	t.Helper()
	res, err := corpus.Solve(t.Context(), hostRegistry(t), fixture, language, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sites := map[string][]siteNode{}
	for _, ref := range res.Refs() {
		for _, n := range res.Nodes(ref) {
			if spans := res.Spans(n); len(spans) > 0 {
				key := siteKey(filepath.ToSlash(spans[0].Path), spans[0].Line)
				sites[key] = append(sites[key], siteNode{ref: ref.Value, kind: res.Kind(n)})
			}
		}
	}
	kinds := map[string]string{}
	for _, row := range fixture.Expect.Expect {
		kinds[row.Symbol] = row.SymbolKind
	}
	manifest := &fixture.Renderings[language].Manifest
	for i := range fixture.Expect.Witnesses {
		if w := &fixture.Expect.Witnesses[i]; w.AppliesTo(language) {
			checkOneWitness(t, res, sites, kinds, manifest, w)
		}
	}
}

func checkOneWitness(t *testing.T, res *core.Result, sites map[string][]siteNode, kinds map[string]string, manifest *corpus.Manifest, w *corpus.Witness) {
	t.Helper()
	for _, ref := range witnessRefs(t, sites, manifest, w.Dead, kinds[w.Dead]) {
		if !res.Live(graph.Bytes(ref)) {
			continue
		}
		for _, n := range res.Nodes(graph.Bytes(ref)) {
			if production(res.Holds(n)) {
				t.Errorf("dead neighbour %s (%s) is live in production: %+v", w.Dead, ref, res.Holds(n))
			}
		}
	}
	for _, ref := range witnessRefs(t, sites, manifest, w.Live, kinds[w.Live]) {
		if !res.Live(graph.Bytes(ref)) {
			t.Errorf("live subject %s (%s) is dead", w.Live, ref)
			continue
		}
		var got [][]core.Step
		for _, n := range res.Nodes(graph.Bytes(ref)) {
			steps := res.Explain(n)
			if carries(steps, w.Reason) {
				got = nil
				break
			}
			got = append(got, steps)
		}
		if got != nil {
			t.Errorf("live subject %s (%s): no explanation carries %+v: %+v", w.Live, ref, w.Reason, got)
		}
	}
}

// siteNode is one node that starts on a line: its public ref and kind.
type siteNode struct {
	ref, kind string
}

// siteRank orders the nodes that start on one line by what a logical name
// there names: the symbol kind its row states, else a declaration, else the
// file, else an import binding.
func siteRank(kind, want string) int {
	if want != "" && kind == want {
		return 3
	}
	switch subject, _ := vocab.SubjectOf(kind); subject {
	case vocab.SubjectDeclaration:
		return 2
	case vocab.SubjectFile:
		return 1
	default:
		return 0
	}
}

// production reports whether a node holds a production fact in the unmarked
// view: any but test, and whole, which says how test code reads it.
func production(holds []core.Holding) bool {
	return slices.ContainsFunc(holds, func(h core.Holding) bool {
		return h.Fact != graph.FactTest && h.Fact != graph.FactTestWhole && h.Tier != graph.TierMark
	})
}

// witnessRefs is the refs of the nodes declared at a logical name's file and
// line, which the rendering's manifest gives from the rendering root and the
// core from the target root: those siteRank puts first for the symbol kind
// want the name's row states, where several start on the line.
func witnessRefs(t *testing.T, sites map[string][]siteNode, manifest *corpus.Manifest, name, want string) []string {
	t.Helper()
	at := manifest.Symbols[name]
	if at.Line == nil {
		t.Fatalf("%s has no line in the manifest", name)
	}
	file := strings.TrimPrefix(at.File, corpus.TargetDir+"/")
	var refs []string
	best := -1
	for _, s := range sites[siteKey(file, uint32(*at.Line))] {
		switch r := siteRank(s.kind, want); {
		case r > best:
			best, refs = r, []string{s.ref}
		case r == best && !slices.Contains(refs, s.ref):
			refs = append(refs, s.ref)
		}
	}
	if len(refs) == 0 {
		t.Fatalf("no node of the graph is declared at %s:%d (%s)", file, *at.Line, name)
	}
	return refs
}

// carries reports whether an explanation carries a witness reason: a root is
// the reason of the seed it starts at, at tier caller, or question for a type
// error's; an exemption the
// reason of that seed or of an edge it follows, at tier exemption; a boundary
// role the role of an endpoint one of its steps crosses.
func carries(steps []core.Step, reason corpus.WitnessReason) bool {
	if len(steps) == 0 {
		return false
	}
	seed := steps[len(steps)-1]
	switch {
	case reason.Root != "":
		return seed.Seed && seed.Reason == reason.Root && (seed.Tier == graph.TierCaller || seed.Tier == graph.TierQuestion)
	case reason.Exemption != "":
		return slices.ContainsFunc(steps, func(s core.Step) bool { return s.Reason == reason.Exemption && s.Tier == graph.TierExemption })
	}
	return slices.ContainsFunc(steps, func(s core.Step) bool { return s.Role == graph.Role(reason.Boundary) })
}
