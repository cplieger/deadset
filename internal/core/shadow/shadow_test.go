package shadow_test

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/core/shadow"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/proto/protocorpus"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// outVariable, set, names the file the corpus's rows are written to as TSV.
const outVariable = "DEADSET_SHADOW_OUT"

// tsVariable names the deadset-ts worker; without it the TypeScript
// renderings are skipped.
const tsVariable = "DEADSET_TS"

// tsOldVariable names a deadset-ts executable of the command line the
// worker replaced, which writes the published report the TypeScript
// renderings are compared with.
const tsOldVariable = "DEADSET_TS_OLD"

var commands = map[string]string{}

// worker is the deadset-ts worker the TypeScript graph is read from.
var worker string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "deadset-shadow")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create the binary directory: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binary := filepath.Join(dir, "deadset-go")
	build := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", binary, "../../../cmd/deadset-go")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build deadset-go: %v\n%s", err, out)
		return 1
	}
	commands[string(vocab.Go)] = binary
	if ts, old := os.Getenv(tsVariable), os.Getenv(tsOldVariable); ts != "" && old != "" {
		commands[string(vocab.TS)] = old
		worker = ts
	}
	return m.Run()
}

// TestShadow answers every corpus fixture in each language it renders with
// every finding asked for, one subtest each, named <language>/<fixture>, and
// compares the published report with the core's findings over the graph the
// same run emitted. Every difference must be a fail-closed superset change.
func TestShadow(t *testing.T) {
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: corpus.Load: %v", err)
	}
	var mu sync.Mutex
	var rows []shadow.Row
	for _, language := range []string{string(vocab.Go), string(vocab.Proto), string(vocab.TS)} {
		t.Run(language, func(t *testing.T) {
			if _, ok := commands[language]; !ok && language == string(vocab.TS) {
				t.Skipf("%s and %s name no deadset-ts executables", tsVariable, tsOldVariable)
			}
			for i := range fixtures {
				fixture := &fixtures[i]
				if !slices.Contains(fixture.Expect.Languages, language) || fixture.Expect.SetupFailure != nil {
					continue
				}
				t.Run(fixture.Name, func(t *testing.T) {
					t.Parallel()
					got := shadowOf(t, fixture, language)
					for _, r := range got {
						if r.Class == shadow.Unclassified {
							t.Errorf("%s %s %s %s: old %s, core %s", r.Code, r.Ref, r.Site, r.Field, r.Old, r.Core)
						}
					}
					mu.Lock()
					rows = append(rows, got...)
					mu.Unlock()
				})
			}
		})
	}
	t.Cleanup(func() {
		out := os.Getenv(outVariable)
		if out == "" {
			return
		}
		slices.SortFunc(rows, func(a, b shadow.Row) int {
			return strings.Compare(a.Target+"\x00"+a.Language+"\x00"+a.Code+"\x00"+a.Ref+"\x00"+a.Site+"\x00"+a.Field, b.Target+"\x00"+b.Language+"\x00"+b.Code+"\x00"+b.Ref+"\x00"+b.Site+"\x00"+b.Field)
		})
		f, err := os.Create(out)
		if err != nil {
			t.Error(err)
			return
		}
		if err := shadow.Write(f, rows); err != nil {
			t.Error(err)
		}
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
}

// shadowOf renders the fixture, asks for every finding, runs its analysis
// with the graph transfer and compares the two answers.
func shadowOf(t *testing.T, fixture *corpus.Fixture, language string) []shadow.Row {
	t.Helper()
	r, report, decls, off := answer(t, fixture, language)
	rows, err := shadow.Compare(fixture.Name, language, report, decls, r, off)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// answer renders the fixture, asks for every finding and runs its analysis
// with the graph transfer: the core's result over the graph, the report, how
// today's sweep holds each declaration, and the codes the fixture's severity
// turns off.
func answer(t *testing.T, fixture *corpus.Fixture, language string) (*core.Result, []byte, []shadow.Declaration, func(string) bool) {
	t.Helper()
	dir := t.TempDir()
	options, err := corpus.Render(fixture, language, dir)
	if err != nil {
		t.Fatal(err)
	}
	possible(t, filepath.Join(dir, "deadset.json"))
	report, transfer := filepath.Join(dir, "report.json"), filepath.Join(dir, "graph.frames")
	args := slices.Concat([]string{"analyze"}, options, []string{"--report=" + report, "--graph-transfer=" + transfer})
	if language == string(vocab.Proto) {
		if _, stderr, code := protocorpus.Answer(t.Context(), dir, args); !reported(code) {
			t.Fatalf("analyze: exit %d: %s", code, stderr)
		}
	} else {
		cmd := exec.CommandContext(t.Context(), commands[language], args...)
		cmd.Dir = dir
		cmd.Env = slices.Concat(cmd.Environ(), corpus.HostEnvironment)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || !reported(exit.ExitCode()) {
				t.Fatalf("analyze: %v: %s", err, stderr.String())
			}
		}
	}
	target := dir
	for _, o := range options {
		if v, ok := strings.CutPrefix(o, "--target="); ok {
			target = filepath.Join(dir, v)
		}
	}
	config := filepath.Join(dir, "deadset.json")
	var r *core.Result
	if language == string(vocab.TS) {
		r, err = shadow.SolveFed(language, func(b *graph.Builder) error { return runWorker(t, dir, options, b) }, transfer+".plan", target, config)
	} else {
		r, err = shadow.Solve(language, transfer, target, config)
	}
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	off, err := shadow.Off(filepath.Join(dir, "deadset.json"))
	if err != nil {
		t.Fatal(err)
	}
	// The proto front end has no sweep of its own: the published report
	// decides its declarations through the host's merge.
	var decls []shadow.Declaration
	if language != string(vocab.Proto) {
		if decls, err = shadow.Declarations(transfer); err != nil {
			t.Fatal(err)
		}
	}
	return r, data, decls, off
}

// runWorker runs the TS worker over the rendering options name, as the host
// does: in the target root, the scope document's paths made absolute, the
// fixture's configuration as the configuration document.
func runWorker(t *testing.T, dir string, options []string, b *graph.Builder) error {
	t.Helper()
	in := &frontend.Input{Root: dir}
	for _, o := range options {
		name, value, _ := strings.Cut(o, "=")
		switch name {
		case "--target":
			in.Root = filepath.Join(dir, value)
		case "--config":
			text, err := os.ReadFile(value)
			if err != nil {
				return err
			}
			in.Config = text
		case "--scope":
			text, err := absoluteScope(value)
			if err != nil {
				return err
			}
			in.Scope = text
		}
	}
	w := &frontend.Worker{Lang: vocab.TS, Command: worker, Identity: cmp.Or(os.Getenv("DEADSET_TS_BUILD"), "unbuilt")}
	return w.Analyze(t.Context(), in, b)
}

// absoluteScope is the scope document at file with each module path made
// absolute against the document's directory, as the worker reads relative
// paths from the target root.
func absoluteScope(file string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	absolute := func(m any) {
		if module, ok := m.(map[string]any); ok {
			if p, ok := module["path"].(string); ok && !filepath.IsAbs(p) {
				module["path"] = filepath.Join(filepath.Dir(file), p)
			}
		}
	}
	absolute(doc["target"])
	if consumers, ok := doc["consumers"].([]any); ok {
		for _, c := range consumers {
			absolute(c)
		}
	}
	return json.Marshal(doc)
}

// reported reports whether an analysis exit leaves a report: clean, with
// findings, or with findings a declared edge leaves pending.
func reported(code int) bool {
	return code == vocab.ExitClean || code == vocab.ExitFindings || code == vocab.ExitPending
}

// possible sets analysis.min_confidence to possible in a configuration file,
// so the report holds every finding the core decides.
func possible(t *testing.T, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	analysis, _ := doc["analysis"].(map[string]any)
	if analysis == nil {
		analysis = map[string]any{}
	}
	analysis["min_confidence"] = string(vocab.Possible)
	doc["analysis"] = analysis
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, out, 0o600); err != nil {
		t.Fatal(err)
	}
}
