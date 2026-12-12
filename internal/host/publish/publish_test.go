package publish_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/host/publish"
	"github.com/cplieger/deadset/v2/internal/host/render"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// vector is the report a ported publication vector holds.
func vector(t *testing.T, name string) *report.Report {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name, "report.json"))
	if err != nil {
		t.Fatalf("Setup: read %s: %v", name, err)
	}
	r, err := report.Decode(body)
	if err != nil {
		t.Fatalf("Setup: Decode(%s) = %v", name, err)
	}
	return r
}

func codes(r *report.Report) []string {
	held := make([]string, len(r.Findings))
	for i := range r.Findings {
		held[i] = string(r.Findings[i].Code)
	}
	return held
}

// Vector fail-on-warn: a warn finding fails a run whose fail_on is warn, and
// not one under the default deny.
func TestVector_failOnWarn(t *testing.T) {
	t.Parallel()
	if got := publish.Finish(vector(t, "fail-on-warn"), vocab.Warn, 0, false); len(got) == 0 {
		t.Errorf("Finish(fail on warn) = %v, want the warn finding's subject", got)
	}
	if got := publish.Finish(vector(t, "fail-on-warn"), vocab.Deny, 0, false); len(got) != 0 {
		t.Errorf("Finish(fail on deny) = %v, want none", got)
	}
}

// Vector two-reports-no-edges, capped: the cap keeps the first findings of
// the order, adds the rest to omitted and keeps every other count; the
// findings stay in canonical order under either sort.
func TestVector_twoReportsNoEdgesCapped(t *testing.T) {
	t.Parallel()
	r := vector(t, "two-reports-no-edges")
	want := r.Totals
	want.Omitted = 2
	publish.Finish(r, "", 2, true)
	if got := codes(r); !slices.Equal(got, []string{"DS1001", "DS1002"}) {
		t.Errorf("Finish(max 2 by size) findings = %q, want the two largest", got)
	}
	if r.Totals != want {
		t.Errorf("Finish(max 2 by size) totals = %+v, want %+v", r.Totals, want)
	}
	for _, bySize := range []bool{true, false} {
		r := vector(t, "two-reports-no-edges")
		before := codes(r)
		publish.Finish(r, "", 0, bySize)
		if got := codes(r); !slices.Equal(got, before) {
			t.Errorf("Finish(by size %t) = %q, want the canonical order %q", bySize, got, before)
		}
	}
}

// Vector withheld-counts-summed: the report's withheld totals are the sum of
// each language's counts.
func TestVector_withheldCountsSummed(t *testing.T) {
	t.Parallel()
	r := vector(t, "withheld-counts-summed")
	per := map[vocab.Language]report.Withheld{vocab.Go: {Probable: 1, Possible: 2}, vocab.TS: {Probable: 2, Possible: 3}}
	if got := publish.Total(per); got != r.Totals.Withheld {
		t.Errorf("Total(go, ts) = %+v, want %+v", got, r.Totals.Withheld)
	}
}

// The verdict reads every finding before the cap drops any, and the subjects
// come in kinds.json's order.
func TestFinish_readsTheVerdictBeforeTheCap(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		failOn vocab.Severity
		want   []vocab.Subject
	}{
		{failOn: vocab.Deny, want: []vocab.Subject{vocab.SubjectFile}},
		{failOn: vocab.Warn, want: []vocab.Subject{vocab.SubjectDeclaration, vocab.SubjectFile}},
		{failOn: ""},
	} {
		r := &report.Report{Findings: []report.Finding{{Code: "DS1602", Severity: vocab.Deny}, {Code: "DS1003", Severity: vocab.Warn}}}
		if got := publish.Finish(r, c.failOn, 1, false); !slices.Equal(got, c.want) || len(r.Findings) != 1 {
			t.Errorf("Finish(fail on %q, max 1) = %v and %d kept, want %v and 1", c.failOn, got, len(r.Findings), c.want)
		}
	}
}

// The cap adds to omitted rather than setting it, and the summary line
// renders the sum.
func TestFinish_capAddsToOmitted(t *testing.T) {
	t.Parallel()
	r := vector(t, "two-reports-no-edges")
	r.Totals.Omitted = 3
	publish.Finish(r, "", 1, false)
	if r.Totals.Omitted != 6 {
		t.Fatalf("Finish(max 1 over 4 with 3 omitted) omitted = %d, want 6", r.Totals.Omitted)
	}
	var text bytes.Buffer
	if err := render.Summary(&text, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text.String(), "6 omitted") {
		t.Errorf("Summary = %q, want it to name 6 omitted", text.String())
	}
}

// A dial that withholds a root withholds its whole component: the severity
// dial first, then the minimum, and the rooted gate before both.
func TestWithhold(t *testing.T) {
	t.Parallel()
	d := &publish.Dials{Minimum: vocab.Probable, Rooted: []vocab.Language{vocab.Go}}
	fs := []publish.Finding{
		{Code: "DS1001", Language: vocab.Go, Severity: vocab.Deny, Confidence: vocab.Possible, Shared: vocab.Possible, Component: 0, Root: true},
		{Code: "DS1001", Language: vocab.Go, Severity: vocab.Deny, Confidence: vocab.Certain, Shared: vocab.Certain, Component: 0},
		{Code: "DS1001", Language: vocab.Go, Severity: vocab.Allow, Confidence: vocab.Certain, Shared: vocab.Certain, Component: 1, Root: true},
		{Code: "DS1001", Language: vocab.Go, Severity: vocab.Deny, Confidence: vocab.Certain, Shared: vocab.Certain, Component: 1},
		{Code: "DS1501", Language: vocab.Go, Severity: vocab.Deny, Confidence: vocab.Certain, Shared: vocab.Certain, Component: -1},
		{Code: "DS1501", Language: vocab.TS, Severity: vocab.Deny, Confidence: vocab.Certain, Shared: vocab.Certain, Component: -1},
		{Code: "DS1502", Language: vocab.Go, Severity: vocab.Deny, Confidence: vocab.Certain, Shared: vocab.Certain, Component: -1},
		// A root lowered only by its own test-only possible withholds itself alone.
		{Code: "DS1001", Language: vocab.TS, Severity: vocab.Deny, Confidence: vocab.Possible, Shared: vocab.Certain, Component: 2, Root: true},
		{Code: "DS1001", Language: vocab.TS, Severity: vocab.Deny, Confidence: vocab.Certain, Shared: vocab.Certain, Component: 2},
	}
	want := []suppress.Withholding{
		suppress.WithheldByMinConfidence, suppress.WithheldByMinConfidence,
		suppress.WithheldBySeverity, suppress.WithheldBySeverity,
		suppress.WithheldByRoots, "", suppress.WithheldByRoots,
		suppress.WithheldByMinConfidence, "",
	}
	if got := publish.Withhold(fs, d); !slices.Equal(got, want) {
		t.Errorf("Withhold = %q, want %q", got, want)
	}
}

// The withheld count is the minimum's alone, per language, by confidence,
// leaving out what a record withholds.
func TestWithheld(t *testing.T) {
	t.Parallel()
	fs := []publish.Finding{
		{Language: vocab.Go, Confidence: vocab.Possible},
		{Language: vocab.Go, Confidence: vocab.Probable},
		{Language: vocab.TS, Confidence: vocab.Possible},
		{Language: vocab.TS, Confidence: vocab.Possible},
		{Language: vocab.Go, Confidence: vocab.Possible},
	}
	held := []suppress.Withholding{
		suppress.WithheldByMinConfidence, suppress.WithheldByMinConfidence, suppress.WithheldByMinConfidence,
		suppress.WithheldBySeverity, suppress.WithheldByMinConfidence,
	}
	got := publish.Withheld(fs, held, func(i int) bool { return i == 4 })
	want := map[vocab.Language]report.Withheld{vocab.Go: {Probable: 1, Possible: 1}, vocab.TS: {Possible: 1}}
	if len(got) != len(want) || got[vocab.Go] != want[vocab.Go] || got[vocab.TS] != want[vocab.TS] {
		t.Errorf("Withheld = %+v, want %+v", got, want)
	}
}

// A pattern reads its own scheme's language; one with no scheme, or a
// wildcard in it, reads every language.
func TestRootedLanguages(t *testing.T) {
	t.Parallel()
	all := []vocab.Language{vocab.Go, vocab.TS, vocab.Proto}
	for _, c := range []struct {
		patterns []string
		want     []vocab.Language
	}{
		{patterns: []string{"go://example.com/m/internal/wirespec#*"}, want: []vocab.Language{vocab.Go}},
		{patterns: []string{"ts://web#main", "proto://a.b.C"}, want: []vocab.Language{vocab.TS, vocab.Proto}},
		{patterns: []string{"*://x#y"}, want: all},
		{patterns: nil},
	} {
		if got := publish.RootedLanguages(all, c.patterns); !slices.Equal(got, c.want) {
			t.Errorf("RootedLanguages(%q) = %v, want %v", c.patterns, got, c.want)
		}
	}
}
