package report

import (
	"bytes"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// A report's deletable lines are the sum over the distinct root components its
// findings name, each counted once by its own declared count: a component two
// root findings name counts once, and a component no root finding names counts
// not at all.
func TestBuildCountsEachRootComponentOnce(t *testing.T) {
	t.Parallel()

	finding := func(line int, id string, root bool, lines int) Finding {
		return Finding{
			Code:      vocab.UnusedExported,
			Position:  Position{Path: "a.go", Line: line, Column: 1, EndLine: line},
			Symbol:    Symbol{Ref: "go://example.com/a#F" + id},
			Severity:  vocab.Deny,
			Component: Component{ID: id, Root: root, SymbolCount: 1, DeletableLines: lines},
		}
	}
	built, err := Build(&Input{Findings: []Finding{
		finding(1, "c-1", true, 10),
		finding(5, "c-1", true, 10),
		finding(9, "c-2", true, 4),
		finding(12, "c-3", false, 100),
	}})
	if err != nil {
		t.Fatalf("Build() = %v, want a report", err)
	}
	if got, want := built.Totals.DeletableLines, 14; got != want {
		t.Errorf("Build().Totals.DeletableLines = %d, want %d", got, want)
	}
}

// A built report names no stop as the report schema states it: an empty
// checker_failures, never null, and a total of 0, which Decode reads back.
func TestBuildWritesAnEmptyCheckerFailures(t *testing.T) {
	t.Parallel()

	built, err := Build(&Input{
		Analyzer:       Analyzer{Name: "deadset-go", Version: "1.0.0", Languages: []vocab.Language{vocab.Go}},
		Target:         Target{Kind: TargetKindApplication, Root: ".", Identity: "example.com/app"},
		Configurations: []Configuration{{ID: "linux-amd64", Platform: &Platform{OS: "linux", Arch: "amd64", Tags: []string{}}}},
	})
	if err != nil {
		t.Fatalf("Build() = %v, want a report", err)
	}
	var written bytes.Buffer
	if err := Encode(&written, built); err != nil {
		t.Fatalf("Encode(Build()) = %v, want a document the report schema admits", err)
	}
	read, err := Decode(written.Bytes())
	if err != nil || !bytes.Contains(written.Bytes(), []byte(`"checker_failures": [],`)) || read.CheckerFailures == nil || read.Totals.CheckerFailures != 0 {
		t.Errorf("Build() wrote\n%s\nDecode = %v; want checker_failures [] and its total 0", written.Bytes(), err)
	}
}
