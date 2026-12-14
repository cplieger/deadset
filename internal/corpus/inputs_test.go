package corpus_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// inputCase changes one input of a rendered fixture: a file under the
// target, the analyzer's environment, or the configuration. changes says
// whether the reading changes, so that every reusable fragment's input record
// must change with it; a case that changes no reading must leave every
// record as it was.
type inputCase struct {
	name    string
	edit    func(t *testing.T, target, config string)
	env     []string
	changes bool
}

// TestInputRecord varies one input of a fixture at a time and holds each
// fragment's input record to it, one subtest per language and case, named
// <language>/<case>: a source byte or a new file in a listed directory
// changes every reusable record; GOFLAGS, which the Go front end replaces
// for every go command it runs, and a setting that only shapes the report
// change none.
func TestInputRecord(t *testing.T) {
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: corpus.Load: %v", err)
	}
	reportOnly := inputCase{name: "report-only setting", edit: func(t *testing.T, _, config string) {
		t.Helper()
		editJSON(t, config, func(doc map[string]any) {
			doc["reporters"] = map[string]any{"max_findings": 1}
			analysis, _ := doc["analysis"].(map[string]any)
			if analysis == nil {
				analysis = map[string]any{}
			}
			analysis["min_confidence"] = "possible"
			doc["analysis"] = analysis
		})
	}}
	for _, lang := range []struct {
		language, fixture string
		cases             []inputCase
	}{
		{string(vocab.Go), "generated-code-keeps-a-hand-written-helper", []inputCase{
			{name: "source byte", changes: true, edit: appendTo("pad.go", "\n// One more line.\n")},
			{name: "new file in a listed directory", changes: true, edit: writeFile("notes.txt", "a file the build reads no byte of\n")},
			{name: "GOFLAGS", env: []string{"GOFLAGS=-tags=extra"}},
			reportOnly,
		}},
		{string(vocab.TS), "namespace-object-read-whole", []inputCase{
			{name: "source byte", changes: true, edit: appendTo("named.ts", "\n// One more line.\n")},
			{name: "tsconfig paths entry", changes: true, edit: func(t *testing.T, target, _ string) {
				t.Helper()
				editJSON(t, filepath.Join(target, "tsconfig.json"), func(doc map[string]any) {
					options, _ := doc["compilerOptions"].(map[string]any)
					options["paths"] = map[string]any{"#lib/*": []any{"./lib/*"}}
				})
			}},
			{name: "new file in a listed directory", changes: true, edit: writeFile("extra.ts", "export const extra = 1;\n")},
			reportOnly,
		}},
	} {
		t.Run(lang.language, func(t *testing.T) {
			if _, ok := commands[lang.language]; !ok && lang.language == string(vocab.TS) {
				t.Skipf("%s names no deadset-ts executable", tsVariable)
			}
			fixture := &fixtures[slices.IndexFunc(fixtures, func(f corpus.Fixture) bool { return f.Name == lang.fixture })]
			base := inputsOf(t, fixture, lang.language, inputCase{})
			for _, c := range lang.cases {
				t.Run(c.name, func(t *testing.T) {
					if c.env == nil {
						t.Parallel()
					}
					checkInputs(t, base, inputsOf(t, fixture, lang.language, c), c.changes)
				})
			}
		})
	}
}

func checkInputs(t *testing.T, base, got map[[2]string]graph.Inputs, changes bool) {
	t.Helper()
	compared := 0
	for key, was := range base {
		now, ok := got[key]
		if ok {
			compared++
		}
		switch {
		case !ok:
		case changes && was.Reusable && reflect.DeepEqual(was, now):
			t.Errorf("%v: a reusable input record is unchanged where its reading changed", key)
		case !changes && !reflect.DeepEqual(was, now):
			t.Errorf("%v: the input record changed where no reading did:\n%+v\n%+v", key, was, now)
		}
	}
	if compared == 0 {
		t.Error("no fragment of the base run is in the changed run")
	}
}

// inputsOf renders the fixture, applies the case and returns each fragment's
// input record.
func inputsOf(t *testing.T, fixture *corpus.Fixture, language string, c inputCase) map[[2]string]graph.Inputs {
	t.Helper()
	dir := t.TempDir()
	options, err := corpus.Render(fixture, language, dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.edit != nil {
		c.edit(t, filepath.Join(dir, "rendering", corpus.TargetDir), filepath.Join(dir, "deadset.json"))
	}
	e, err := emitRendered(t, dir, options, language, c.env, languagesOf(fixture))
	if err != nil {
		t.Fatal(err)
	}
	return e.inputs
}

func appendTo(file, text string) func(*testing.T, string, string) {
	return func(t *testing.T, target, _ string) {
		t.Helper()
		f, err := os.OpenFile(filepath.Join(target, file), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(text); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFile(file, text string) func(*testing.T, string, string) {
	return func(t *testing.T, target, _ string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(target, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func editJSON(t *testing.T, file string, edit func(map[string]any)) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	edit(doc)
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, out, 0o600); err != nil {
		t.Fatal(err)
	}
}
