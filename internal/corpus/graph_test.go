package corpus_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/proto/protocorpus"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// graphUpdate, set, rewrites each fixture's graph.json entry from what its
// front end emits, keeping its live and dead lists; the diff is then reviewed.
const graphUpdate = "DEADSET_GRAPH_UPDATE"

// graphWant is one language's expected graph, by public ref and reason: every
// distinct edge, root, candidate, question and unread record of the target's
// fragments, the coverage, and the refs the core decides live and dead over
// it.
type graphWant struct {
	Edges      []graphEdge      `json:"edges"`
	Roots      []graphRoot      `json:"roots"`
	Candidates []graphCandidate `json:"candidates"`
	Coverage   []graphCoverage  `json:"coverage"`
	Questions  []graphQuestion  `json:"questions,omitempty"`
	Unread     []graphUnread    `json:"unread,omitempty"`
	Live       []string         `json:"live"`
	Dead       []string         `json:"dead"`
}

type graphEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"`
	Use    string `json:"use,omitempty"`
	Tier   string `json:"tier"`
	Reason string `json:"reason"`
	Test   bool   `json:"test,omitempty"`
}

type graphRoot struct {
	Ref    string   `json:"ref"`
	Reason string   `json:"reason"`
	Tier   string   `json:"tier"`
	Caller string   `json:"caller"`
	Gives  []string `json:"gives,omitempty"`
}

type graphCandidate struct {
	Ref  string `json:"ref"`
	Code string `json:"code"`
}

type graphQuestion struct {
	Scope  string   `json:"scope"`
	Reason string   `json:"reason"`
	Refs   []string `json:"refs,omitempty"`
}

type graphUnread struct {
	Scope string   `json:"scope"`
	Class string   `json:"class"`
	Paths []string `json:"paths"`
}

type graphCoverage struct {
	Subject       string `json:"subject"`
	Configuration string `json:"configuration"`
	State         string `json:"state"`
}

// TestGraphConformance runs each fixture carrying a graph.json entry for a
// language through that language's front end, one subtest each, named
// <language>/<fixture>, and holds the transfer it emits to the entry.
func TestGraphConformance(t *testing.T) {
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: corpus.Load: %v", err)
	}
	byLanguage := map[string][]string{}
	wants := map[[2]string]graphWant{}
	for _, f := range fixtures {
		raw, err := fs.ReadFile(contract.Corpus(), path.Join(corpus.FixturesDir, f.Name, corpus.GraphFile))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		var per map[string]graphWant
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&per); err != nil {
			t.Fatalf("%s/%s: %v", f.Name, corpus.GraphFile, err)
		}
		for language, want := range per {
			if !slices.Contains(f.Expect.Languages, language) {
				t.Errorf("%s/%s names %s, which the fixture does not render", f.Name, corpus.GraphFile, language)
			}
			byLanguage[language] = append(byLanguage[language], f.Name)
			wants[[2]string{language, f.Name}] = want
		}
	}
	for _, language := range []string{string(vocab.Go), string(vocab.Proto), string(vocab.TS)} {
		t.Run(language, func(t *testing.T) {
			if _, ok := commands[language]; !ok && language == string(vocab.TS) {
				t.Skipf("%s names no deadset-ts executable", tsVariable)
			}
			for _, name := range byLanguage[language] {
				fixture := fixtures[slices.IndexFunc(fixtures, func(f corpus.Fixture) bool { return f.Name == name })]
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					checkGraph(t, &fixture, language, wants[[2]string{language, name}])
				})
			}
		})
	}
}

// emitted is one front end's transfer of a fixture, solved by the core, the
// refs of the nodes whose first span starts at each path and line, and each
// fragment's input record by package and reading.
type emitted struct {
	got    graphWant
	result *core.Result
	sites  map[string][]string
	inputs map[[2]string]graph.Inputs
}

func checkGraph(t *testing.T, fixture *corpus.Fixture, language string, want graphWant) {
	t.Helper()
	got, err := emitGraph(t, fixture, language)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv(graphUpdate) != "" {
		writeGraphWant(t, fixture.Name, language, want, &got.got)
		return
	}
	same := func(what string, w, g any) {
		wj, _ := json.MarshalIndent(w, "", " ")
		gj, _ := json.MarshalIndent(g, "", " ")
		if !bytes.Equal(wj, gj) {
			t.Errorf("%s: got\n%s\nwant\n%s", what, gj, wj)
		}
	}
	same("edges", sortedJSON(want.Edges), sortedJSON(got.got.Edges))
	same("roots", sortedJSON(want.Roots), sortedJSON(got.got.Roots))
	same("candidates", sortedJSON(want.Candidates), sortedJSON(got.got.Candidates))
	same("coverage", sortedJSON(want.Coverage), sortedJSON(got.got.Coverage))
	same("questions", sortedJSON(want.Questions), sortedJSON(got.got.Questions))
	same("unread", sortedJSON(want.Unread), sortedJSON(got.got.Unread))
	for _, ref := range want.Live {
		if len(got.result.Nodes(graph.Bytes(ref))) == 0 || !got.result.Live(graph.Bytes(ref)) {
			t.Errorf("%s: want live", ref)
		}
	}
	for _, ref := range want.Dead {
		if len(got.result.Nodes(graph.Bytes(ref))) == 0 || got.result.Live(graph.Bytes(ref)) {
			t.Errorf("%s: want dead", ref)
		}
	}
}

// sortedJSON is xs as distinct JSON values, sorted, so a record several
// configurations emit compares once.
func sortedJSON[T any](xs []T) []string {
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		b, _ := json.Marshal(x)
		out = append(out, string(b))
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// emitGraph runs the fixture's analysis with the graph transfer asked for,
// folds the transfer into a core and solves it.
func emitGraph(t *testing.T, fixture *corpus.Fixture, language string) (*emitted, error) {
	t.Helper()
	dir := t.TempDir()
	options, err := corpus.Render(fixture, language, dir)
	if err != nil {
		return nil, err
	}
	return emitRendered(t, dir, options, language, nil)
}

// emitRendered is emitGraph over a fixture rendered into dir with options,
// the analyzer run with env added to its environment.
func emitRendered(t *testing.T, dir string, options []string, language string, env []string) (*emitted, error) {
	t.Helper()
	transfer := filepath.Join(dir, "graph.frames")
	args := append([]string{"analyze"}, options...)
	args = append(args, "--report="+filepath.Join(dir, "report.json"), "--graph-transfer="+transfer)
	if language == string(vocab.Proto) {
		_, stderr, code := protocorpus.Answer(t.Context(), dir, args)
		if code != vocab.ExitClean && code != vocab.ExitFindings {
			return nil, fmt.Errorf("analyze: exit %d: %s", code, stderr)
		}
		return foldTransfer(transfer, language)
	}
	cmd := exec.CommandContext(t.Context(), commands[language], args...)
	cmd.Dir = dir
	cmd.Env = slices.Concat(cmd.Environ(), corpus.HostEnvironment, env)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || (exit.ExitCode() != vocab.ExitClean && exit.ExitCode() != vocab.ExitFindings) {
			return nil, fmt.Errorf("analyze: %w: %s", err, stderr.String())
		}
	}
	return foldTransfer(transfer, language)
}

// foldTransfer reads a transfer file: frames, or for deadset-ts, whose host
// writes text documents only, one frame payload per line.
func foldTransfer(transfer, language string) (*emitted, error) {
	data, err := os.ReadFile(transfer)
	if err != nil {
		return nil, err
	}
	var payloads [][]byte
	if language == string(vocab.TS) {
		payloads = bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	} else if payloads, err = frontend.ReadTransfer(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	c := core.New()
	var got graphWant
	sites := map[string][]string{}
	inputs := map[[2]string]graph.Inputs{}
	b := graph.NewBuilder(language, func(f *graph.Built) error {
		got.add(f)
		inputs[[2]string{f.Fragment.Key.Package.Value, f.Fragment.Key.Reading.Value}] = f.Fragment.Inputs
		for _, n := range f.Nodes {
			if len(n.Spans) > 0 {
				at := siteKey(f.Names[n.Spans[0].Path].Value, n.Spans[0].Line)
				sites[at] = append(sites[at], f.Names[n.Ref].Value)
			}
		}
		return c.Fold(f)
	})
	if err := frontend.Feed(b, payloads); err != nil {
		return nil, err
	}
	covered, err := b.Covered()
	if err != nil {
		return nil, err
	}
	for _, e := range covered {
		got.Coverage = append(got.Coverage, graphCoverage{Subject: e.Subject.Value, Configuration: e.Configuration.Value, State: string(e.State)})
	}
	c.Coverage(language, covered)
	plan, err := os.ReadFile(transfer + ".plan")
	if err != nil {
		return nil, err
	}
	var expected []struct {
		Subject, Configuration string
		Consumer               bool
	}
	if err := json.Unmarshal(plan, &expected); err != nil {
		return nil, err
	}
	for _, e := range expected {
		c.Expect(language, e.Subject, e.Configuration, e.Consumer)
	}
	r, err := c.Solve()
	if err != nil {
		return nil, err
	}
	return &emitted{got: got, result: r, sites: sites, inputs: inputs}, nil
}

// siteKey is the key of a path and line in emitted.sites.
func siteKey(path string, line uint32) string { return fmt.Sprintf("%s:%d", path, line) }

// add records one fragment's edges, roots and candidates by public ref.
func (g *graphWant) add(f *graph.Built) {
	ref := func(e graph.Endpoint) string {
		switch {
		case e.Node != nil:
			return f.Names[f.Nodes[*e.Node].Ref].Value
		case e.Remote != nil:
			return f.Names[e.Remote.Ref].Value
		}
		return string(e.Boundary.Role) + ":" + f.Names[e.Boundary.Name].Value
	}
	for _, e := range f.Edges {
		g.Edges = append(g.Edges, graphEdge{From: ref(e.From), To: ref(e.To), Kind: string(e.Kind), Use: string(e.Use), Tier: string(e.Tier), Reason: f.Names[e.Reason].Value, Test: e.Test})
	}
	for _, r := range f.Roots {
		gives := make([]string, 0, len(r.Gives))
		for _, x := range r.Gives {
			gives = append(gives, string(x))
		}
		g.Roots = append(g.Roots, graphRoot{Ref: f.Names[f.Nodes[r.Node].Ref].Value, Reason: f.Names[r.Reason].Value, Tier: string(r.Tier), Caller: string(r.Caller), Gives: gives})
	}
	for _, c := range f.Candidates {
		g.Candidates = append(g.Candidates, graphCandidate{Ref: f.Names[f.Nodes[c.Subject.Node].Ref].Value, Code: f.Names[c.Code].Value})
	}
	for _, q := range f.Questions {
		refs := make([]string, 0, len(q.Nodes))
		for _, n := range q.Nodes {
			refs = append(refs, f.Names[f.Nodes[n].Ref].Value)
		}
		g.Questions = append(g.Questions, graphQuestion{Scope: string(q.Scope), Reason: f.Names[q.Reason].Value, Refs: refs})
	}
	for _, u := range f.Unread {
		paths := make([]string, 0, len(u.Paths))
		for _, p := range u.Paths {
			paths = append(paths, f.Names[p].Value)
		}
		g.Unread = append(g.Unread, graphUnread{Scope: string(u.Scope), Class: f.Names[u.Class].Value, Paths: paths})
	}
}

func writeGraphWant(t *testing.T, fixture, language string, want graphWant, got *graphWant) {
	t.Helper()
	root, err := contract.Root()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, filepath.FromSlash(corpus.FixturesDir), fixture, corpus.GraphFile)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	per := map[string]graphWant{}
	if err := json.Unmarshal(raw, &per); err != nil {
		t.Fatal(err)
	}
	entry := graphWant{Live: want.Live, Dead: want.Dead}
	entry.Edges = distinct(got.Edges)
	entry.Roots = distinct(got.Roots)
	entry.Candidates = distinct(got.Candidates)
	entry.Coverage = distinct(got.Coverage)
	entry.Questions = distinct(got.Questions)
	entry.Unread = distinct(got.Unread)
	per[language] = entry
	out, err := json.MarshalIndent(per, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(out, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// distinct is xs once each, in sortedJSON's order.
func distinct[T any](xs []T) []T {
	var out []T
	for _, s := range sortedJSON(xs) {
		var x T
		_ = json.Unmarshal([]byte(s), &x)
		out = append(out, x)
	}
	return out
}
