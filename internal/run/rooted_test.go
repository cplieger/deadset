package run_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	spec "github.com/cplieger/deadset-spec/v8"
	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/run"
	"github.com/cplieger/deadset/v2/internal/scope"
)

// rootedReport is a Go report holding a narrowing finding under code, a
// DS1002 control, and the DS9004 of an unmatched exact root.
func rootedReport(t *testing.T, code, kind string) []byte {
	t.Helper()

	var document map[string]any
	read := func(name string) map[string]any {
		body, err := spec.Vectors.ReadFile(name)
		if err != nil {
			t.Fatalf("Setup: read %s: %v", name, err)
		}
		var d map[string]any
		if err := json.Unmarshal(body, &d); err != nil {
			t.Fatalf("Setup: decode %s: %v", name, err)
		}
		return d
	}
	document = read("vectors/merge/rooted-narrowing-platform-alternative/inputs/00-go.json")
	findings := document["findings"].([]any)
	narrowing := findings[0].(map[string]any)
	narrowing["code"], narrowing["kind"] = code, kind
	unmatched := read("vectors/merge/unmatched-root-another-analyzer-matched/inputs/00-go.json")["findings"].([]any)[0].(map[string]any)
	unmatched["component"].(map[string]any)["id"] = "deadset-go/c-9"
	document["findings"] = append(findings, unmatched)
	body, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("Setup: encode the report: %v", err)
	}
	return body
}

const goAlone = `{"name": "deadset-go", "command": "deadset-go", "languages": ["go"]}`

// A run withholds the narrowing findings of every language its effective
// roots.patterns roots, read from the configuration it also hands each
// analyzer: a go:// root withholds DS1501 and DS1502, a scheme-less or
// wildcard root roots every language, a ts:// root changes nothing for Go, a
// root the central configuration names is read, and one the repository clears
// is not. The DS1002 control and the DS9004 the analyzer reported stay.
func TestAnalyzeWithholdsTheNarrowingOfARootedLanguage(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name       string
		repository string
		central    string
		code, kind string
		withheld   bool
	}{
		{name: "go-ds1501", repository: `"roots": {"patterns": ["go://example.com/app/internal/wire#absent*"]},`, code: "DS1501", kind: "unnecessary-export", withheld: true},
		{name: "go-ds1502", repository: `"roots": {"patterns": ["go://example.com/app/internal/wire#absent*"]},`, code: "DS1502", kind: "unnecessary-exposure", withheld: true},
		{name: "scheme-less", repository: `"roots": {"patterns": ["example.com/app#Open"]},`, code: "DS1501", kind: "unnecessary-export", withheld: true},
		{name: "wildcard-scheme", repository: `"roots": {"patterns": ["*://example.com/app#Open"]},`, code: "DS1501", kind: "unnecessary-export", withheld: true},
		{name: "exact-zero-match", repository: `"roots": {"patterns": ["go://example.com/app/internal/wire#Absent"]},`, code: "DS1501", kind: "unnecessary-export", withheld: true},
		{name: "foreign-scheme", repository: `"roots": {"patterns": ["ts://src/a.ts#A"]},`, code: "DS1501", kind: "unnecessary-export"},
		{name: "none", code: "DS1501", kind: "unnecessary-export"},
		{name: "central", central: `{"roots": {"patterns": ["go://example.com/app#Open"]}}`, code: "DS1501", kind: "unnecessary-export", withheld: true},
		{name: "repository-clears-central", repository: `"roots": {"patterns": []},`, central: `{"roots": {"patterns": ["go://example.com/app#Open"]}}`, code: "DS1501", kind: "unnecessary-export"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			target := t.TempDir()
			writeFile(t, filepath.Join(target, "go.mod"), "module example.com/app\n")
			recorders := map[string]*recorder{"deadset-go": {name: "deadset-go", body: rootedReport(t, c.code, c.kind)}}
			in := &config.Inputs{Repository: config.Document{
				Path: filepath.Join(target, config.RepositoryFile),
				Data: []byte(`{` + c.repository + `"target": {"kind": "application"}, "providers": {"analyzers": [` + goAlone + `]}}`),
			}}
			if c.central != "" {
				in.Central = config.Document{Path: filepath.Join(t.TempDir(), "central.json"), Data: []byte(c.central)}
			}
			req := requestFrom(t, target, in, &scope.Document{Target: scope.Module{Path: target}}, recorders)
			result, err := run.Analyze(t.Context(), req)
			if err != nil {
				t.Fatalf("Analyze() = %v", err)
			}
			var codes []string
			for i := range result.Merged.Findings {
				codes = append(codes, string(result.Merged.Findings[i].Code))
			}
			want := []string{"DS1002", c.code, "DS9004"}
			if c.withheld {
				want = []string{"DS1002", "DS9004"}
			}
			if slices.Sort(codes); !slices.Equal(codes, want) {
				t.Errorf("Analyze(%s) published %q, want %q", c.name, codes, want)
			}
			var handed struct {
				Roots struct{ Patterns []string } `json:"roots"`
			}
			body, err := os.ReadFile(recorders["deadset-go"].files.Config)
			if err != nil || json.Unmarshal(body, &handed) != nil {
				t.Fatalf("read the handed configuration: %v", err)
			}
			if !slices.Equal(handed.Roots.Patterns, req.Resolved.Config.RootsPatterns) {
				t.Errorf("the analyzer was handed roots.patterns %q, and the merge read %q, want one snapshot", handed.Roots.Patterns, req.Resolved.Config.RootsPatterns)
			}
		})
	}
}
