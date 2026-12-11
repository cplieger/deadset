package corpus_test

import (
	"errors"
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
// front end's graph of the fixture, solved in process, must hold each live
// subject live and each dead neighbour without a production fact, and the
// live subject's explanation must carry the witness reason. A fixture that
// should name a witness and names none fails here too.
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
	for _, language := range []string{string(vocab.Go), string(vocab.Proto), string(vocab.TS)} {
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
	e, err := emitGraph(t, fixture, language)
	if err != nil {
		t.Fatal(err)
	}
	manifest := &fixture.Renderings[language].Manifest
	for i := range fixture.Expect.Witnesses {
		if w := &fixture.Expect.Witnesses[i]; w.AppliesTo(language) {
			checkOneWitness(t, e, manifest, w)
		}
	}
}

func checkOneWitness(t *testing.T, e *emitted, manifest *corpus.Manifest, w *corpus.Witness) {
	t.Helper()
	for _, ref := range witnessRefs(t, e, manifest, w.Dead) {
		for _, n := range e.result.Nodes(graph.Bytes(ref)) {
			if production(e.result.Holds(n)) {
				t.Errorf("dead neighbour %s (%s) holds a production fact: %+v", w.Dead, ref, e.result.Holds(n))
			}
		}
	}
	for _, ref := range witnessRefs(t, e, manifest, w.Live) {
		if !e.result.Live(graph.Bytes(ref)) {
			t.Errorf("live subject %s (%s) is dead", w.Live, ref)
			continue
		}
		var got [][]core.Step
		for _, n := range e.result.Nodes(graph.Bytes(ref)) {
			steps := e.result.Explain(n)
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

// production reports whether a node holds a production fact in the unmarked
// view: any but test, and whole, which says how test code reads it.
func production(holds []core.Holding) bool {
	return slices.ContainsFunc(holds, func(h core.Holding) bool {
		return h.Fact != graph.FactTest && h.Fact != graph.FactWhole && h.Tier != graph.TierMark
	})
}

// witnessRefs is the refs of the nodes declared at a logical name's file and
// line, which the rendering's manifest gives from the rendering root and the
// front end from the target root.
func witnessRefs(t *testing.T, e *emitted, manifest *corpus.Manifest, name string) []string {
	t.Helper()
	at := manifest.Symbols[name]
	if at.Line == nil {
		t.Fatalf("%s has no line in the manifest", name)
	}
	file := strings.TrimPrefix(at.File, corpus.TargetDir+"/")
	refs := e.sites[siteKey(file, uint32(*at.Line))]
	if len(refs) == 0 {
		t.Fatalf("no node of the graph is declared at %s:%d (%s)", file, *at.Line, name)
	}
	return refs
}

// carries reports whether an explanation carries a witness reason: a root is
// the reason of the seed it starts at, at tier caller; an exemption the
// reason of that seed or of an edge it follows, at tier exemption; a boundary
// role the role of an endpoint one of its steps crosses.
func carries(steps []core.Step, reason corpus.WitnessReason) bool {
	if len(steps) == 0 {
		return false
	}
	seed := steps[len(steps)-1]
	switch {
	case reason.Root != "":
		return seed.Seed && seed.Reason == reason.Root && seed.Tier == graph.TierCaller
	case reason.Exemption != "":
		return slices.ContainsFunc(steps, func(s core.Step) bool { return s.Reason == reason.Exemption && s.Tier == graph.TierExemption })
	}
	return slices.ContainsFunc(steps, func(s core.Step) bool { return s.Role == graph.Role(reason.Boundary) })
}
