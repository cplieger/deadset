package corpus

import (
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
)

// corpusFixtures is every fixture of the corpus this repository holds.
func corpusFixtures(t *testing.T) []Fixture {
	t.Helper()
	fixtures, err := Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: Load: %v", err)
	}
	return fixtures
}
