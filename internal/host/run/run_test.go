package run_test

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	"github.com/cplieger/deadset/v2/internal/host/run"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/scope"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

const program = `package main

func main() { used() }

func used() {}

func spare() {}
`

// target writes a Go program with one dead function, and files beside it.
func target(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/app\n\ngo 1.24\n"
	files["main.go"] = program
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	return dir
}

// analyze runs the host over dir with its deadset.json, the Go front end
// alone.
func analyze(t *testing.T, dir string, baselineWrite bool) *run.Result {
	t.Helper()
	label := filepath.Join(dir, "deadset.json")
	data, err := os.ReadFile(label)
	if err != nil {
		data = []byte(`{"target": {"kind": "application"}, "analysis": {"languages": ["go"]}}`)
	}
	resolved, err := config.Resolve(&config.Inputs{Repository: config.Document{Path: label, Data: data}})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	registry, err := frontend.NewRegistry(golang.New())
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	result, err := run.Analyze(t.Context(), &run.Request{
		Resolved: resolved, Scope: &scope.Document{Target: scope.Module{Path: dir}}, FrontEnds: registry,
		Root: dir, Version: "0.0.0-test", BaselineWrite: baselineWrite,
	})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	return result
}

// refs is each reported finding as code and ref.
func refs(r *report.Report) []string {
	var out []string
	for i := range r.Findings {
		out = append(out, string(r.Findings[i].Code)+" "+r.Findings[i].Symbol.Ref)
	}
	return out
}

func TestADeadFunctionIsReportedWithItsWordsAndComponent(t *testing.T) {
	r := analyze(t, target(t, map[string]string{}), false).Report
	if got, want := refs(r), []string{"DS1002 go://example.com/app#spare"}; !slices.Equal(got, want) {
		t.Fatalf("findings = %v, want %v", got, want)
	}
	f := &r.Findings[0]
	if f.Confidence != vocab.Certain || f.Position.Path != "main.go" || f.Position.Line != 7 || f.Symbol.Name != "spare" {
		t.Errorf("finding = %+v", f)
	}
	if f.LivenessRelation != report.RelationReferenceCounting || f.Message == "" || f.Kind != "unused-unexported" {
		t.Errorf("relation %q, message %q, kind %q", f.LivenessRelation, f.Message, f.Kind)
	}
	if !f.Component.Root || f.Component.SymbolCount != 1 || f.Component.DeletableLines != 1 || !strings.HasPrefix(f.Component.ID, run.Product+"/c-") {
		t.Errorf("component = %+v", f.Component)
	}
	if !slices.Equal(r.Analyzer.Languages, []vocab.Language{vocab.Go}) || r.Target.Identity != "example.com/app" || r.Target.Root != "." {
		t.Errorf("analyzer %+v, target %+v", r.Analyzer, r.Target)
	}
	if len(r.Configurations) == 0 || len(f.Configurations) == 0 {
		t.Errorf("configurations: report %v, finding %v", r.Configurations, f.Configurations)
	}
	if err := report.Encode(io.Discard, r); err != nil {
		t.Errorf("Encode refuses the report: %v", err)
	}
}

func TestAnIgnoreEntryWithholdsItsFindingAndAStaleOneIsReported(t *testing.T) {
	ignore := `{"description": "d", "ignore": [
  {"code": "DS1002", "symbol": "go://example.com/app#spare", "path": "main.go", "reason": "kept"},
  {"code": "DS1002", "symbol": "go://example.com/app#gone", "path": "main.go", "reason": "kept"}
]}`
	r := analyze(t, target(t, map[string]string{"deadset-ignore.json": ignore}), false).Report
	if got := refs(r); len(got) != 0 {
		t.Fatalf("findings = %v, want none", got)
	}
	if r.Totals.SuppressionsInEffect != 1 || len(r.StaleSuppressions) != 1 || r.StaleSuppressions[0].Symbol != "go://example.com/app#gone" {
		t.Errorf("in effect %d, stale %+v", r.Totals.SuppressionsInEffect, r.StaleSuppressions)
	}
}

func TestAnUnmatchedRootPatternIsReported(t *testing.T) {
	conf := `{"target": {"kind": "application"}, "analysis": {"languages": ["go"]}, "roots": {"patterns": ["go://example.com/app#nothing*"]}}`
	r := analyze(t, target(t, map[string]string{"deadset.json": conf}), false).Report
	// The report orders findings by path: deadset.json before main.go.
	if got, want := refs(r), []string{"DS9004 go://example.com/app#nothing*", "DS1002 go://example.com/app#spare"}; !slices.Equal(got, want) {
		t.Fatalf("findings = %v, want %v", got, want)
	}
	if f := &r.Findings[0]; f.Position.Path != "deadset.json" || f.Symbol.Kind != "root" || !strings.Contains(f.Message, "pattern") {
		t.Errorf("DS9004 = %+v", f)
	}
}

func TestARootPatternRootsWhatItMatches(t *testing.T) {
	conf := `{"target": {"kind": "application"}, "analysis": {"languages": ["go"]}, "roots": {"patterns": ["go://example.com/app#spa*"]}}`
	r := analyze(t, target(t, map[string]string{"deadset.json": conf}), false).Report
	if got := refs(r); len(got) != 0 {
		t.Fatalf("findings = %v, want none", got)
	}
}

func TestABaselineWriteRecordsTheFindingsAndAReadBackReportsNone(t *testing.T) {
	dir := target(t, map[string]string{})
	first := analyze(t, dir, true).Report
	if got := refs(first); len(got) != 1 {
		t.Fatalf("the writing run reports %v, want its one finding", got)
	}
	written, err := os.ReadFile(filepath.Join(dir, "deadset-baseline.json"))
	if err != nil || !strings.Contains(string(written), "go://example.com/app#spare") || !strings.Contains(string(written), "recorded by deadset 0.0.0-test") {
		t.Fatalf("baseline = %s, %v", written, err)
	}
	again := analyze(t, dir, false).Report
	if got := refs(again); len(got) != 0 || again.Totals.SuppressionsInEffect != 1 || len(again.StaleSuppressions) != 0 {
		t.Fatalf("read back: findings %v, in effect %d, stale %d", got, again.Totals.SuppressionsInEffect, len(again.StaleSuppressions))
	}
}

func TestASeverityOfAllowWithholdsTheFinding(t *testing.T) {
	conf := `{"target": {"kind": "application"}, "analysis": {"languages": ["go"]}, "severity": {"DS1002": "allow"}}`
	r := analyze(t, target(t, map[string]string{"deadset.json": conf}), false).Report
	if got := refs(r); len(got) != 0 {
		t.Fatalf("findings = %v, want none under allow", got)
	}
}
