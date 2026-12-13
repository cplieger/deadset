package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/document"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// printedCensus is the document print-languages prints, as contract/census.schema.json
// spells it.
type printedCensus struct {
	Languages []printedLanguage `json:"languages"`
	Analyzers []printedAnalyzer `json:"analyzers"`
	LeftOut   []json.RawMessage `json:"left_out"`
}

type printedLanguage struct {
	Language   string `json:"language"`
	Provenance string `json:"provenance"`
}

type printedAnalyzer struct {
	Name      string   `json:"name"`
	Languages []string `json:"languages"`
}

func printLanguages(t *testing.T, target string, extra ...string) analyzeRun {
	t.Helper()

	var stdout, stderr bytes.Buffer
	args := append([]string{"print-languages", "--target=" + target}, extra...)
	code := (&command{}).dispatch(args, &stdout, &stderr)
	return analyzeRun{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

// decodedCensus holds what print-languages printed to the census schema and
// to the layout the schema states, one indented object ending in a newline,
// and decodes it.
func decodedCensus(t *testing.T, printed string) printedCensus {
	t.Helper()

	schema, err := document.Compile(contract.FS, "contract/census.schema.json")
	if err != nil {
		t.Fatalf("Setup: compile the census schema: %v", err)
	}
	value, err := document.Decode([]byte(printed))
	if err != nil {
		t.Fatalf("print-languages printed %q, which does not decode: %v", printed, err)
	}
	if refused := schema.FirstRefusal(value); refused != nil {
		t.Errorf("print-languages printed %q, which the census schema refuses: %v", printed, refused)
	}
	var compact, indented bytes.Buffer
	if err := json.Compact(&compact, []byte(printed)); err != nil {
		t.Fatalf("compact the census %q: %v", printed, err)
	}
	if err := json.Indent(&indented, compact.Bytes(), "", "  "); err != nil || indented.String()+"\n" != printed {
		t.Errorf("print-languages printed %q, want one object indented by two spaces ending in a newline", printed)
	}
	var got printedCensus
	if err := json.Unmarshal([]byte(printed), &got); err != nil {
		t.Fatalf("decode the census %q: %v", printed, err)
	}
	return got
}

// opened is a command whose analyze records the language of every code front
// end it runs, each failing, so the run ends before any report.
func opened(planned *[]string) *command {
	var mu sync.Mutex
	record := func(language vocab.Language) frontend.FrontEnd {
		return &recording{language: language, ran: func() { mu.Lock(); *planned = append(*planned, string(language)); mu.Unlock() }}
	}
	return &command{frontEnds: func(io.Writer) (*frontend.Registry, error) {
		return frontend.NewRegistry(record(vocab.Go), record(vocab.TS))
	}}
}

// recording is a front end that records that it ran, and fails.
type recording struct {
	ran      func()
	language vocab.Language
}

func (r *recording) Language() vocab.Language { return r.language }

func (r *recording) Analyze(context.Context, *frontend.Input, graph.Sink) error {
	r.ran()
	return errors.New("not opened")
}

// writeFile writes one file a test's setup needs.
func writeFile(t *testing.T, path string, body []byte) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("Setup: create the directory of %s: %v", path, err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatalf("Setup: write %s: %v", path, err)
	}
}

// provider is one entry of a provider list.
type provider struct {
	Name      string   `json:"name"`
	Command   string   `json:"command"`
	Languages []string `json:"languages"`
}

// goTarget is a target tree holding a Go module and the repository
// configuration naming the target kind, the given provider list and any extra
// members.
func goTarget(t *testing.T, providers []provider, extra string) string {
	t.Helper()

	target := filepath.Join(t.TempDir(), "target")
	list, err := json.Marshal(providers)
	if err != nil {
		t.Fatalf("Setup: encode the provider list: %v", err)
	}
	writeFile(t, filepath.Join(target, "go.mod"), []byte("module example.com/app\n\ngo 1.27\n"))
	writeFile(t, filepath.Join(target, "deadset.json"),
		[]byte(`{"target": {"kind": "application"}, "providers": {"analyzers": `+string(list)+`}`+extra+`}`))
	return target
}

// both is the provider list of a Go and a TypeScript analyzer.
var both = []provider{
	{Name: "deadset-go", Command: "deadset-go", Languages: []string{"go"}},
	{Name: "deadset-ts", Command: "deadset-ts", Languages: []string{"ts"}},
}

// print-languages prints the plan analyze makes over the same command line:
// the languages contract/languages.json puts in scope with what put them
// there, the provider entries analyze then opens, in the provider list's
// order, never the in-process reader, and no language left out.
func TestPrintLanguagesNamesWhatAnalyzeRuns(t *testing.T) {
	t.Parallel()

	goEntry := printedAnalyzer{Name: "deadset-go", Languages: []string{"go"}}
	tsEntry := printedAnalyzer{Name: "deadset-ts", Languages: []string{"ts"}}
	for _, c := range []struct {
		name  string
		files []string
		extra []string
		want  printedCensus
	}{
		{name: "go-module", want: printedCensus{Languages: []printedLanguage{{"go", "detected"}}, Analyzers: []printedAnalyzer{goEntry}}},
		{
			name: "go-module-beside-javascript", files: []string{"web/app.mjs"},
			want: printedCensus{Languages: []printedLanguage{{"go", "detected"}, {"ts", "detected"}}, Analyzers: []printedAnalyzer{goEntry, tsEntry}},
		},
		{
			name: "languages-option", files: []string{"web/app.mjs"}, extra: []string{"--languages=ts"},
			want: printedCensus{Languages: []printedLanguage{{"ts", "flag: --languages"}}, Analyzers: []printedAnalyzer{tsEntry}},
		},
		{
			name: "schema-file-beside-the-module", files: []string{"schemas/m.proto"},
			want: printedCensus{Languages: []printedLanguage{{"go", "detected"}, {"proto", "detected"}}, Analyzers: []printedAnalyzer{goEntry}},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			target := goTarget(t, both, "")
			for _, file := range c.files {
				writeFile(t, filepath.Join(target, filepath.FromSlash(file)), []byte("x\n"))
			}
			extra := c.extra
			want := c.want
			printed := printLanguages(t, target, extra...)
			if printed.code != vocab.ExitClean || printed.stderr != "" {
				t.Fatalf("print-languages = %d, stderr %q, want %d and nothing on stderr", printed.code, printed.stderr, vocab.ExitClean)
			}
			got := decodedCensus(t, printed.stdout)
			if !censusEqual(got, want) || got.LeftOut == nil || len(got.LeftOut) != 0 {
				t.Errorf("print-languages = %+v, want %+v", got, want)
			}

			var planned, named []string
			analyzeWith(t, opened(&planned), target, extra...)
			for _, a := range got.Analyzers {
				named = append(named, a.Languages...)
			}
			if !slices.Equal(planned, named) {
				t.Errorf("analyze ran the front ends of %v, and print-languages named analyzers of %v", planned, named)
			}
		})
	}
}

// The reader reads the target's schema files alone, so a declared consumer
// holding only schema files is refused once, however many scope entries
// resolve to it.
func TestPrintLanguagesRefusesASchemaOnlyConsumer(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name     string
		declared func(consumer string) string
	}{
		{name: "declared-once", declared: func(consumer string) string { return fmt.Sprintf(`{"path": %q}`, consumer) }},
		{name: "declared-twice", declared: func(string) string { return `{"path": "schema"}, {"path": "./schema/"}` }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			target := goTarget(t, both, "")
			writeFile(t, filepath.Join(target, "schemas", "m.proto"), []byte("x\n"))
			consumer := filepath.Join(filepath.Dir(target), "schema")
			writeFile(t, filepath.Join(consumer, "m.proto"), []byte("syntax = \"proto3\";\n"))
			scopePath := filepath.Join(filepath.Dir(target), "scope.json")
			writeFile(t, scopePath, fmt.Appendf(nil, `{"target": {"path": %q}, "consumers": [%s]}`, target, c.declared(consumer)))

			printed := printLanguages(t, target, "--scope="+scopePath)
			refusal := "the consumer " + consumer + " holds proto, and no analyzer of the run claims a language of it"
			if printed.code != vocab.ExitUsage || strings.Count(printed.stderr, refusal) != 1 || printed.stdout != "" {
				t.Errorf("print-languages = %d, stdout %q, stderr %q; want %d and one refusal %q", printed.code, printed.stdout, printed.stderr, vocab.ExitUsage, refusal)
			}
		})
	}
}

func censusEqual(a, b printedCensus) bool {
	return slices.Equal(a.Languages, b.Languages) && slices.EqualFunc(a.Analyzers, b.Analyzers, analyzerEqual)
}

func analyzerEqual(a, b printedAnalyzer) bool {
	return a.Name == b.Name && slices.Equal(a.Languages, b.Languages)
}

// The repository configuration's analysis.languages replaces detection, and
// the census names it with the provenance print-config gives it.
func TestPrintLanguagesNamesTheSourceOfAConfiguredLanguage(t *testing.T) {
	t.Parallel()

	target := goTarget(t, both, `, "analysis": {"languages": ["ts"]}`)
	writeFile(t, filepath.Join(target, "a.mjs"), []byte("export const a = 1;\n"))
	printed := printLanguages(t, target)
	if printed.code != vocab.ExitClean {
		t.Fatalf("print-languages = %d, want %d\nstderr: %s", printed.code, vocab.ExitClean, printed.stderr)
	}
	want := []printedLanguage{{"ts", "repository: " + filepath.Join(target, "deadset.json")}}
	if got := decodedCensus(t, printed.stdout); !slices.Equal(got.Languages, want) {
		t.Errorf("print-languages languages = %+v, want %+v", got.Languages, want)
	}
}

// A go.mod whose require line the go command refuses still gives the census:
// the module's name is the Go analyzer's to read, and its defect is the
// analyzer's to report.
func TestPrintLanguagesNamesAModuleWhoseGoModTheGoCommandRefuses(t *testing.T) {
	t.Parallel()

	target := goTarget(t, both, "")
	writeFile(t, filepath.Join(target, "go.mod"), []byte("module example.com/app\n\ngo 1.27\n\nrequire example.com/x\n"))
	printed := printLanguages(t, target)
	if printed.code != vocab.ExitClean || printed.stderr != "" {
		t.Fatalf("print-languages = %d, stderr %q, want %d and nothing on stderr", printed.code, printed.stderr, vocab.ExitClean)
	}
	want := []printedLanguage{{"go", "detected"}}
	if got := decodedCensus(t, printed.stdout); !slices.Equal(got.Languages, want) {
		t.Errorf("print-languages languages = %+v, want %+v", got.Languages, want)
	}
}

// print-languages ends where analyze's plan ends the run, with the same exit
// code and refusal, and prints no census: a census is never empty.
func TestPrintLanguagesEndsAsTheRunEnds(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name      string
		providers []provider
		files     []string
		scope     string
		noModule  bool
		code      int
		names     []string
	}{
		{name: "no-language", noModule: true, files: []string{"node_modules/x/index.js"}, code: vocab.ExitFailure, names: []string{"setup failure: no-program: "}},
		{name: "language-no-entry-claims", providers: both[:1], files: []string{"a.mjs"}, code: vocab.ExitUsage, names: []string{`claiming "ts", in scope`, "usage: deadset print-languages"}},
		{name: "scope-absent", scope: "absent", code: vocab.ExitUsage, names: []string{"--scope", "no such file", "usage: deadset print-languages"}},
		{
			name: "consumer-no-analyzer-claims", providers: both[:1], scope: `{"target": {"path": "target"}, "consumers": [{"path": "ts-consumer"}]}`,
			code: vocab.ExitUsage, names: []string{"--scope", "ts-consumer holds ts", "no analyzer of the run claims"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			providers := c.providers
			if providers == nil {
				providers = both
			}
			target := goTarget(t, providers, "")
			if c.noModule {
				if err := os.Remove(filepath.Join(target, "go.mod")); err != nil {
					t.Fatalf("Setup: %v", err)
				}
			}
			for _, file := range c.files {
				writeFile(t, filepath.Join(target, filepath.FromSlash(file)), []byte("x\n"))
			}
			var extra []string
			if c.scope != "" {
				base := filepath.Dir(target)
				writeFile(t, filepath.Join(base, "ts-consumer", "tsconfig.json"), []byte("{}\n"))
				scopePath := filepath.Join(base, "scope.json")
				if c.scope != "absent" {
					writeFile(t, scopePath, []byte(c.scope))
				}
				extra = append(extra, "--scope="+scopePath)
			}
			got := printLanguages(t, target, extra...)
			if got.code != c.code || got.stdout != "" {
				t.Errorf("print-languages(%s) = %d, stdout %q, want %d and no census\nstderr: %s", c.name, got.code, got.stdout, c.code, got.stderr)
			}
			for _, named := range c.names {
				if !strings.Contains(got.stderr, named) {
					t.Errorf("print-languages(%s) stderr = %q, want it to name %s", c.name, got.stderr, named)
				}
			}
			if lines := classLines(got.stderr); c.code == vocab.ExitFailure && len(lines) != 1 {
				t.Errorf("print-languages(%s) stderr holds the class lines %q, want one", c.name, lines)
			}
		})
	}
}

// classLines is every line of stderr a group prefix of failure_classes opens,
// after any white space.
func classLines(stderr string) []string {
	var held []string
	for _, line := range strings.FieldsFunc(stderr, func(r rune) bool { return r == '\n' || r == '\r' }) {
		opened := strings.TrimLeftFunc(line, unicode.IsSpace)
		if strings.HasPrefix(opened, vocab.SetupFailurePrefix) || strings.HasPrefix(opened, vocab.RunFailurePrefix) {
			held = append(held, line)
		}
	}
	return held
}
