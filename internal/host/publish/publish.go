// Package publish is the one publication stage of a run: which of the core's
// findings the dials withhold (the rooted gate, the severity dial and the
// minimum confidence, each withholding a root's whole component), how many
// the minimum withholds per language, which subjects fail the run, and the
// report cap. The core computed every confidence once; this stage reads it
// and never recomputes it.
package publish

import (
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Finding is one finding the core published in the unmarked view, as the
// dials read it.
type Finding struct {
	Code     vocab.Code
	Language vocab.Language
	Severity vocab.Severity

	// Confidence is the finding's own confidence after every cap; Shared is
	// the one the other members of its component read, which a test-only
	// possible does not lower (confidence.22).
	Confidence vocab.Class
	Shared     vocab.Class

	// Component is the finding's deletion component, -1 for none, and Root
	// reports a root member of it.
	Component int
	Root      bool

	// UnseenReader reports a write-only finding about a field a reader the
	// analysis does not see may read, which no dial publishes.
	UnseenReader bool
}

// Dials is what the configuration sets for publication.
type Dials struct {
	// Minimum is analysis.min_confidence.
	Minimum vocab.Class

	// Rooted is every language a roots.patterns entry reads: none of its
	// DS1501 or DS1502 findings is published.
	Rooted []vocab.Language
}

// Withhold is what keeps each finding out of the report, in finding order,
// empty where none does. An unseen reader comes first, then the rooted gate, the severity
// dial, then the minimum. A dial that withholds a root finding withholds
// every finding of its component, except that a root the minimum withholds
// only through its own test-only possible withholds itself alone.
func Withhold(fs []Finding, d *Dials) []suppress.Withholding {
	allowed, below := map[int]bool{}, map[int]bool{}
	for i := range fs {
		f := &fs[i]
		if !f.Root || f.Component < 0 || rooted(f, d) {
			continue
		}
		switch {
		case f.Severity == vocab.Allow:
			allowed[f.Component] = true
		case rank(f.Shared) < rank(d.Minimum):
			below[f.Component] = true
		}
	}
	out := make([]suppress.Withholding, len(fs))
	for i := range fs {
		f := &fs[i]
		inComponent := func(set map[int]bool) bool { return f.Component >= 0 && set[f.Component] }
		switch {
		case f.UnseenReader:
			out[i] = suppress.WithheldByUnseenReader
		case rooted(f, d):
			out[i] = suppress.WithheldByRoots
		case f.Severity == vocab.Allow || inComponent(allowed):
			out[i] = suppress.WithheldBySeverity
		case rank(f.Confidence) < rank(d.Minimum) || inComponent(below):
			out[i] = suppress.WithheldByMinConfidence
		}
	}
	return out
}

// RootedLanguages is every language of the run a roots.patterns entry reads,
// in the order given.
func RootedLanguages(languages []vocab.Language, patterns []string) []vocab.Language {
	var out []vocab.Language
	for _, l := range languages {
		if slices.ContainsFunc(patterns, func(p string) bool { return vocab.ReadsRoot([]vocab.Language{l}, p) }) {
			out = append(out, l)
		}
	}
	return out
}

// Gated reports whether the rooted gate withholds every finding of code
// about the declaration ref names, whatever the core decided of it.
func (d *Dials) Gated(code vocab.Code, ref string) bool {
	language, _, _ := strings.Cut(ref, "://")
	return rooted(&Finding{Code: code, Language: vocab.Language(language)}, d)
}

// rooted reports whether the rooted gate withholds f.
func rooted(f *Finding, d *Dials) bool {
	return (f.Code == vocab.UnnecessaryExport || f.Code == vocab.UnnecessaryExposure) && slices.Contains(d.Rooted, f.Language)
}

// rank is a class's place from the most certain, past the last for one the
// vocabulary does not name.
func rank(c vocab.Class) int {
	classes := vocab.Classes()
	if i := slices.Index(classes, c); i >= 0 {
		return len(classes) - i
	}
	return 0
}

// Withheld is, per language, the findings the minimum alone withholds by
// their confidence, a finding a record withholds left out: a run at the
// lowest minimum would report each of them.
func Withheld(fs []Finding, withheld []suppress.Withholding, byRecord func(i int) bool) map[vocab.Language]report.Withheld {
	out := map[vocab.Language]report.Withheld{}
	for i := range fs {
		if withheld[i] != suppress.WithheldByMinConfidence || byRecord(i) {
			continue
		}
		counts := out[fs[i].Language]
		switch fs[i].Confidence {
		case vocab.Certain:
			counts.Certain++
		case vocab.Probable:
			counts.Probable++
		case vocab.Possible:
			counts.Possible++
		}
		out[fs[i].Language] = counts
	}
	return out
}

// Total is the sum of the per-language counts the report's totals carry.
func Total(per map[vocab.Language]report.Withheld) report.Withheld {
	var total report.Withheld
	for _, counts := range per {
		total.Certain += counts.Certain
		total.Probable += counts.Probable
		total.Possible += counts.Possible
	}
	return total
}

// Finish reads the verdict of the report, then caps it: it returns the
// subject of every reported finding at or above failOn, in kinds.json's
// order (none for an empty failOn), since the verdict counts every finding,
// then keeps the first most findings, of the size order where bySize holds,
// and adds the rest to the omitted count ([report.Cap]); zero keeps every
// finding.
func Finish(r *report.Report, failOn vocab.Severity, most int, bySize bool) []vocab.Subject {
	var failing []vocab.Subject
	if at := slices.Index(vocab.Severities(), failOn); at >= 0 {
		order := vocab.Severities()[at:]
		held := map[vocab.Subject]bool{}
		for i := range r.Findings {
			if slices.Contains(order, r.Findings[i].Severity) {
				held[r.Findings[i].Code.Subject()] = true
			}
		}
		failing = slices.DeleteFunc(vocab.Subjects(), func(s vocab.Subject) bool { return !held[s] })
	}
	report.Cap(r, most, bySize)
	return failing
}
