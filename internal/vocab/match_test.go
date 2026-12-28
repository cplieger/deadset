package vocab

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
)

func TestMatchRefAcceptsTwoSpecialCharactersAndNothingElse(t *testing.T) {
	const ref = "go://example.com/app/inner#Catalog.Name"

	cases := map[string]struct {
		pattern string
		want    bool
	}{
		"the reference itself":                 {pattern: ref, want: true},
		"a reference that differs by one rune": {pattern: "go://example.com/app/inner#Catalog.name"},
		"a star for the whole reference":       {pattern: "*", want: true},
		"a star for one member":                {pattern: "go://example.com/app/inner#Catalog.*", want: true},
		"a star crossing the solidus":          {pattern: "go://example.com/*#Catalog.Name", want: true},
		"a star standing for nothing":          {pattern: "go://example.com/app/inner#Catalog.Name*", want: true},
		"two stars":                            {pattern: "go://*app*#*Name", want: true},
		"a question mark for one rune":         {pattern: "go://example.com/app/inner#Catalog.Nam?", want: true},
		"a question mark for the solidus":      {pattern: "go://example.com?app/inner#Catalog.Name", want: true},
		"a question mark for two runes":        {pattern: "go://example.com/app/inner#Catalog.Nam?e"},
		"a character class":                    {pattern: "go://example.com/app/inner#[CD]atalog.Name"},
		"a full stop":                          {pattern: "go://example.com/app/inner#Catalog.Nam."},
		"a regular expression":                 {pattern: "^go://.*Name$"},
		"an empty pattern":                     {pattern: ""},
		"a prefix of the reference":            {pattern: "go://example.com"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if got := MatchRef(test.pattern, ref); got != test.want {
				t.Errorf("MatchRef(%q, %q) = %t, want %t", test.pattern, ref, got, test.want)
			}
		})
	}
}

func TestMatchRefOnRunesRatherThanBytes(t *testing.T) {
	const ref = "go://example.com/app#Café"

	cases := map[string]struct {
		pattern string
		want    bool
	}{
		"one question mark for one multi-byte rune":  {pattern: "go://example.com/app#Caf?", want: true},
		"two question marks for one multi-byte rune": {pattern: "go://example.com/app#Caf??"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if got := MatchRef(test.pattern, ref); got != test.want {
				t.Errorf("MatchRef(%q, %q) = %t, want %t", test.pattern, ref, got, test.want)
			}
		})
	}
}

// patternCase is one case of the published root-pattern corpus: a configured
// pattern, a symbol reference, and whether the one matches the other.
type patternCase struct {
	Pattern   string `json:"pattern"`
	Reference string `json:"reference"`
	Reason    string `json:"reason"`
	Matches   bool   `json:"matches"`
}

func TestMatchRefAnswersEveryCaseOfThePublishedPatternCorpus(t *testing.T) {
	const path = "contract/grammar/pattern-corpus.json"
	body, err := contract.FS.ReadFile(path)
	if err != nil {
		t.Fatalf("Setup: read %s from the contract: %v", path, err)
	}
	var cases []patternCase
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cases); err != nil {
		t.Fatalf("Setup: decode %s: %v", path, err)
	}
	if len(cases) == 0 {
		t.Fatalf("Setup: %s holds no case", path)
	}

	for i, test := range cases {
		t.Run(fmt.Sprintf("case-%02d", i), func(t *testing.T) {
			if got := MatchRef(test.Pattern, test.Reference); got != test.Matches {
				t.Errorf("MatchRef(%q, %q) = %t, want %t: %s", test.Pattern, test.Reference, got, test.Matches, test.Reason)
			}
			if got := matchGlob([]rune(test.Pattern), []rune(test.Reference)); got != test.Matches {
				t.Errorf("matchGlob(%q, %q) = %t, want %t: %s", test.Pattern, test.Reference, got, test.Matches, test.Reason)
			}
		})
	}
}
