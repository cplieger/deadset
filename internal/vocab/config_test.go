package vocab_test

import (
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

func TestReadsRootReadsAStringWithNoOtherLanguagesPrefix(t *testing.T) {
	goOnly := []vocab.Language{vocab.Go}
	for _, tc := range []struct {
		root string
		want bool
	}{
		{"example.com/app#Main", true},
		{"go://example.com/app#Main", true},
		{"*://example.com/app#Main", true},
		{"g?://example.com/app#Main", true},
		{"ts://app/src/a.ts#main", false},
		{"js://app/src/a.js#main", false},
		{"other://x", false},
		{"://x", false},
	} {
		if got := vocab.ReadsRoot(goOnly, tc.root); got != tc.want {
			t.Errorf("ReadsRoot([go], %q) = %v, want %v", tc.root, got, tc.want)
		}
	}
	if !vocab.ReadsRoot([]vocab.Language{vocab.Go, vocab.TS}, "ts://app/src/a.ts#main") {
		t.Error("ReadsRoot([go ts], a ts:// string) = false, want true")
	}
}

func TestGeneratorRowsReturnsACopyOfEachRegistration(t *testing.T) {
	first := vocab.GeneratorRows()
	at := slices.IndexFunc(first, func(row vocab.GeneratorRow) bool { return len(row.Registration) > 0 })
	if at < 0 {
		t.Fatal("Setup: no generator row names a registration, so this test checks nothing")
	}
	want := first[at].Registration[0]
	first[at].Registration[0] = "Changed"
	if got := vocab.GeneratorRows()[at].Registration[0]; got != want {
		t.Errorf("GeneratorRows()[%d].Registration[0] = %q after a caller changed its copy, want %q", at, got, want)
	}
}

func TestInProcessIsTheInProcessRunner(t *testing.T) {
	for _, row := range vocab.LanguageRows() {
		if got, want := row.InProcess(), row.Language == vocab.Proto; got != want {
			t.Errorf("%s InProcess() = %t, want %t: proto alone is read in process", row.Language, got, want)
		}
	}
}
