package merge

import (
	"slices"
	"testing"

	"github.com/cplieger/deadset-spec/v8/vocab"
)

// A language is rooted where an entry of roots.patterns is one its analysis reads:
// its own scheme, no scheme, or a wildcard scheme; another language's entry roots
// nothing of it.
func TestRootedLanguagesReadsEachEntryAsRootMatchingDoes(t *testing.T) {
	t.Parallel()
	languages := []vocab.Language{vocab.TS, vocab.Go, vocab.Go}
	for _, tc := range []struct {
		patterns []string
		want     []string
	}{
		{patterns: nil, want: nil},
		{patterns: []string{"go://example.com/app#Open"}, want: []string{"go"}},
		{patterns: []string{"ts://src/a.ts#A"}, want: []string{"ts"}},
		{patterns: []string{"example.com/app#Open"}, want: []string{"go", "ts"}},
		{patterns: []string{"*://x#Y"}, want: []string{"go", "ts"}},
		{patterns: []string{"proto://a.proto#M"}, want: nil},
	} {
		if got := RootedLanguages(languages, tc.patterns); !slices.Equal(got, tc.want) {
			t.Errorf("RootedLanguages(%v) = %v, want %v", tc.patterns, got, tc.want)
		}
	}
}
