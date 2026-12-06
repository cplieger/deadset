package protocorpus_test

import (
	"bytes"
	"os"
	"runtime"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontends/proto/protocorpus"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

const resultsPath = "../reader-results.json"

// TestConformanceCorpus answers every corpus fixture listing proto through
// the reader in this process, and holds the run to the committed results
// document. UPDATE_GOLDEN=1 writes the document instead.
func TestConformanceCorpus(t *testing.T) {
	results, err := corpus.Run(t.Context(), contract.Corpus(), corpus.Analyzer{Language: string(vocab.Proto), InProcess: protocorpus.Answer},
		corpus.Options{Jobs: runtime.GOMAXPROCS(0), Scratch: t.TempDir()})
	if err != nil {
		t.Fatalf("corpus.Run = %v", err)
	}
	got, err := corpus.Encode(results)
	if err != nil {
		t.Fatalf("corpus.Encode: %v", err)
	}
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(resultsPath, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range results.Fixtures {
		if row.Result == corpus.Fail {
			t.Errorf("%s: %s", row.Fixture, row.Message)
		}
		for _, held := range row.Expectations {
			if held.Result == corpus.Fail {
				t.Errorf("%s %s: %s", row.Fixture, held.Symbol, held.Message)
			}
		}
		for _, one := range row.Unexpected {
			t.Errorf("%s: %s at %s:%d, which no expectation names", row.Fixture, one.Report, one.File, one.Line)
		}
	}
	if results.Result != corpus.Pass {
		t.Errorf("the corpus result is %s, want pass", results.Result)
	}
	resultsDocument, err := os.ReadFile(resultsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, resultsDocument) {
		t.Errorf("%s differs from this run (regenerate with UPDATE_GOLDEN=1 go test ./internal/frontends/proto/protocorpus -run TestConformanceCorpus)", resultsPath)
	}
}
