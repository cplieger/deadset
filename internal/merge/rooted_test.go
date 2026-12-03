package merge

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset-spec/v8/report"
	"github.com/cplieger/deadset-spec/v8/vocab"
)

// A language is rooted where an entry of roots.patterns is one its analysis reads:
// its own scheme, no scheme, or a wildcard scheme; another language's entry roots
// nothing of it. The set is the vocabulary's, whatever languages a report claims.
func TestRootedLanguagesReadsEachEntryAsRootMatchingDoes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		patterns []string
		want     []string
	}{
		{patterns: nil, want: nil},
		{patterns: []string{"go://example.com/app#Open"}, want: []string{"go"}},
		{patterns: []string{"ts://src/a.ts#A"}, want: []string{"ts"}},
		{patterns: []string{"ts://src/a.ts#A", "go://example.com/app#Open", "ts://src/b.ts#B"}, want: []string{"go", "ts"}},
		{patterns: []string{"example.com/app#Open"}, want: []string{"go", "proto", "ts"}},
		{patterns: []string{"*://x#Y"}, want: []string{"go", "proto", "ts"}},
		{patterns: []string{"proto://a.proto#M"}, want: []string{"proto"}},
		{patterns: []string{"js://a.js#M"}, want: nil},
	} {
		if got := RootedLanguages(tc.patterns); !slices.Equal(got, tc.want) {
			t.Errorf("RootedLanguages(%v) = %v, want %v", tc.patterns, got, tc.want)
		}
	}
	if got := vocab.Languages(); !slices.Equal(got, []vocab.Language{vocab.Go, vocab.TS, vocab.Proto}) {
		t.Fatalf("Setup: vocab.Languages() = %v, want the three this test names", got)
	}
}

// TestARootedMergeIsTheUnrootedMergeLessNarrowing merges every published case
// that produces a report under each singleton rooted language and under go and
// ts together, from the same admitted inputs: the merged report is the
// unrooted one with every narrowing finding of a rooted language removed, every
// stale record of either narrowing code a rooted language owns removed, the
// listing naming only components a remaining finding names, the totals
// recounted, and the withheld counts less the rooted narrowing findings a
// lower minimum shows. So a root changes only what is published.
func TestARootedMergeIsTheUnrootedMergeLessNarrowing(t *testing.T) {
	t.Parallel()

	sets := [][]string{{"go"}, {"ts"}, {"proto"}, {"go", "ts"}}
	for _, name := range caseNames(t) {
		c := readCase(t, name)
		if c.expected == nil {
			continue
		}
		for _, rooted := range sets {
			t.Run(name+"_"+strings.Join(rooted, "_"), func(t *testing.T) {
				t.Parallel()

				unrooted := c.caller
				unrooted.RootedLanguages = nil
				withRoot := c.caller
				withRoot.RootedLanguages = rooted
				reversed := slices.Clone(c.inputs)
				slices.Reverse(reversed)
				for _, in := range [][]Input{c.inputs, reversed} {
					want := lessNarrowing(t, in, c.accepted, &unrooted, rooted)
					got, err := Merge(in, c.accepted, &withRoot)
					if err != nil {
						t.Fatalf("Merge(%s, rooted %v) = %v, want a report", name, rooted, err)
					}
					if g, w := encode(t, got), encode(t, want); !bytes.Equal(g, w) {
						t.Errorf("Merge(%s, rooted %v) =\n%s\nwant the unrooted merge less its narrowing\n%s", name, rooted, g, w)
					}
				}
			})
		}
	}
}

// lessNarrowing is the unrooted merge of in under caller with the publication
// of rooted removed, as merge.md's rooted languages paragraph states.
func lessNarrowing(t *testing.T, in []Input, accepted []string, caller *Caller, rooted []string) *report.Report {
	t.Helper()

	merged, err := Merge(in, accepted, caller)
	if err != nil {
		t.Fatalf("Merge(unrooted) = %v, want a report", err)
	}
	removed := func(f *report.Finding) bool {
		return narrowing(f.Code) && slices.Contains(rooted, string(f.Language))
	}
	merged.Findings = slices.DeleteFunc(merged.Findings, func(f report.Finding) bool { return removed(&f) })
	merged.StaleSuppressions = slices.DeleteFunc(merged.StaleSuppressions, func(s report.StaleSuppression) bool {
		scheme, _, _ := strings.Cut(s.Symbol, "://")
		codes := siteCodes(s.Message)
		return slices.Contains(rooted, scheme) && slices.Contains(codes, s.Entry.Code) && !slices.ContainsFunc(codes, func(c vocab.Code) bool { return !narrowing(c) })
	})
	if merged.Components != nil {
		members := map[string][]report.Positioned{}
		for _, l := range merged.Components {
			members[l.ID] = l.Members
		}
		listed := []report.ComponentListing{}
		for i := range merged.Findings {
			id := merged.Findings[i].Component.ID
			if held, ok := members[id]; ok && !slices.ContainsFunc(listed, func(l report.ComponentListing) bool { return l.ID == id }) {
				listed = append(listed, report.ComponentListing{ID: id, Members: held})
			}
		}
		merged.Components = listed
	}
	inEffect, reasons, withheld := merged.Totals.SuppressionsInEffect, merged.Totals.ReasonsRecorded, merged.Totals.Withheld
	report.Recount(merged)
	merged.Totals.SuppressionsInEffect, merged.Totals.ReasonsRecorded = inEffect, reasons
	merged.Totals.Withheld = withheld
	if caller.MinConfidence == "" {
		return merged
	}
	shown := map[findingKey]bool{}
	higher := *caller
	for _, level := range vocab.Classes()[slices.Index(vocab.Classes(), caller.MinConfidence):] {
		higher.MinConfidence = level
		at, err := Merge(in, accepted, &higher)
		if err != nil {
			t.Fatalf("Merge(unrooted at %s) = %v, want a report", level, err)
		}
		for i := range at.Findings {
			f := &at.Findings[i]
			key := keyOf(f)
			if shown[key] {
				continue
			}
			shown[key] = true
			if level == caller.MinConfidence || !removed(f) {
				continue
			}
			if level == vocab.Probable {
				merged.Totals.Withheld.Probable--
			} else {
				merged.Totals.Withheld.Possible--
			}
		}
	}
	return merged
}
