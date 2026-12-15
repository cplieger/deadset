package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
)

// confidenceGateRule is the confidence rules the switch to the one core is
// gated on: test-only use, possible-class members, the caps and the
// component cap.
var confidenceGateRule = regexp.MustCompile(`^confidence\.2[0-9]$`)

// TestTheConfidenceGateListsEveryConfidenceFixture holds
// gates/confidence.txt to the corpus: one sorted line per fixture whose
// rules name a confidence rule of the gate and that no expectation marks
// pending, since a pending fixture is skipped and so passes nothing, and no
// other.
func TestTheConfidenceGateListsEveryConfidenceFixture(t *testing.T) {
	data, err := os.ReadFile("gates/confidence.txt")
	if err != nil {
		t.Fatal(err)
	}
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: corpus.Load: %v", err)
	}
	var want []string
	for i := range fixtures {
		if fixtures[i].Expect.Pending == "" && slices.ContainsFunc(fixtures[i].Expect.Rules, confidenceGateRule.MatchString) {
			want = append(want, fixtures[i].Name)
		}
	}
	slices.Sort(want)
	got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if !slices.Equal(got, want) {
		t.Errorf("gates/confidence.txt lists %q, want the fixtures that are not pending and whose rules name confidence.20 to .29: %q", got, want)
	}
}
