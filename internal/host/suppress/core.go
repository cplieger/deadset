package suppress

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// External is the records the ignore file's entries or the baseline's rows
// are, before the core resolves them, and the refusals among them, as
// [Binder.Bind] refuses. An entry the run does not read, a scheme no language
// in scope reads or a path outside its targets, is left out ([OutOfScope]), and one whose reference takes no form
// [ValidReference] admits is a [*MalformedError].
func External(entries []Entry, mechanism Mechanism, inScope func(symbol, path string) bool) ([]Record, []Refusal, error) {
	var records []Record
	var refusals []Refusal
	for i := range entries {
		entry := &entries[i]
		if !inScope(entry.Symbol, value(entry.Path)) {
			continue
		}
		if !ValidReference(entry.Symbol) {
			return nil, nil, &MalformedError{Text: strconv.Quote(entry.Symbol), Want: "a stable symbol reference", Site: entry.Site, Mechanism: mechanism}
		}
		if refused := refusalsOf(entry, mechanism); refused != nil {
			refusals = append(refusals, refused...)
			continue
		}
		records = append(records, Record{Code: entry.Code, Symbol: entry.Symbol, Path: value(entry.Path), Reason: value(entry.Reason), Site: entry.Site, Mechanism: mechanism})
	}
	return records, refusals, nil
}

// Seed hands the core every external record before it is solved, each by
// its place in records, which [FromCore] reads back.
func Seed(c *core.Core, records []Record) {
	for i := range records {
		r := &records[i]
		c.Record(string(r.Code), r.Symbol, r.Path, r.Reason, string(r.Mechanism), i)
	}
}

// FromCore is the ledger's input over a solved core: every record in
// reading order, one per declaration it bound (the front ends' directives,
// then the external records [Seed] gave, which external holds), and would,
// every finding the unmarked view publishes with what withholds it, in
// candidate order. withheld is aligned with found.
func FromCore(res *core.Result, found []core.Finding, withheld []Withholding, external []Record) (records []Record, would []Finding) {
	seen := map[string]int{}
	marks := res.Marks()
	for i := range marks {
		if !reasonless(&marks[i]) {
			records = boundRecords(records, &marks[i], external, seen)
		}
	}
	for i := range found {
		if found[i].Published && !found[i].Folded {
			would = append(would, wouldOf(res, &found[i], withheld[i]))
		}
	}
	return records, would
}

// boundRecords appends to records one record per declaration mark m bound,
// each record m stands for; one seen already, a directive another
// configuration's mark also wrote, takes this mark's claims.
func boundRecords(records []Record, m *core.Mark, external []Record, seen map[string]int) []Record {
	each := marked(m, external)
	claims := make([]string, len(m.Withholds))
	for i, k := range m.Withholds {
		claims[i] = strconv.Itoa(k)
	}
	for j := range each {
		for _, bound := range boundOrNone(m.Bound) {
			r := each[j]
			r.Bound = bound
			if m.Record < 0 {
				r.Claims = claims
			}
			key := r.suppression() + "\x00" + r.Bound
			if at, ok := seen[key]; ok {
				records[at].Claims = mergeClaims(records[at].Claims, r.Claims)
				continue
			}
			seen[key] = len(records)
			records = append(records, r)
		}
	}
	return records
}

// mergeClaims is held with every claim of added it does not hold yet, in
// order.
func mergeClaims(held, added []string) []string {
	for _, id := range added {
		if !slices.Contains(held, id) {
			held = append(held, id)
		}
	}
	return held
}

// reasonless reports a front end's directive that lacks its reason: the
// grammar refuses it, so it binds nothing and is no record.
func reasonless(m *core.Mark) bool { return m.Record < 0 && m.Reason == "" }

// ReasonlessDirectives is one refusal per code and site of each front end's
// directive that lacks its reason, in mark order.
func ReasonlessDirectives(res *core.Result) []Refusal {
	var out []Refusal
	seen := map[string]bool{}
	marks := res.Marks()
	for i := range marks {
		m := &marks[i]
		if !reasonless(m) {
			continue
		}
		for _, code := range m.Codes {
			key := fmt.Sprint(code, m.Path, m.Line, m.Column, m.Written)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Refusal{
				Reported: vocab.SuppressionWithoutReason, Code: vocab.Code(code), Path: m.Path, Mechanism: Mechanism(m.Mechanism),
				Site: Site{Path: m.Path, Written: m.Written, File: m.Path, Line: int(m.Line), Column: int(m.Column)},
			})
		}
	}
	return out
}

// marked is the records one mark stands for: the external record it was
// seeded from, or one per code of a front end's directive.
func marked(m *core.Mark, external []Record) []Record {
	if m.Record >= 0 {
		return []Record{external[m.Record]}
	}
	each := make([]Record, 0, len(m.Codes))
	for _, code := range m.Codes {
		each = append(each, Record{
			Code: vocab.Code(code), Symbol: m.Text, Path: m.Path, Reason: m.Reason, Mechanism: Mechanism(m.Mechanism),
			Site: Site{Path: m.Path, Written: m.Written, File: m.Path, Line: int(m.Line), Column: int(m.Column)},
		})
	}
	return each
}

// boundOrNone is the refs a mark bound, or one empty ref for a mark that
// bound nothing.
func boundOrNone(bound []string) []string {
	if len(bound) == 0 {
		return []string{""}
	}
	return bound
}

// wouldOf is one published finding as the ledger reads it.
func wouldOf(res *core.Result, f *core.Finding, withheld Withholding) Finding {
	one := Finding{
		Code: vocab.Code(f.Code), Ref: f.Ref.Value, Path: f.Path, File: f.Path, Decl: f.Ref.Value,
		ID: strconv.Itoa(f.Candidate), Confidence: f.Confidence, Withheld: withheld,
	}
	// A declaration a function body makes is about its enclosing declaration
	// as a part is, and has no ref of its own; a satisfaction assertion is
	// reported under its interface and still names its own node.
	switch named := res.PartRef(f.Candidate); {
	case named == "":
	case f.Part != nil:
		one.Ref, one.Holder = named, f.Ref.Value
	default:
		one.Ref, one.Decl, one.Named = named, named, []string{f.Ref.Value}
	}
	return one
}

// StaleSuppressions is one stale suppression per site whose every record the
// ledger found stale, in reading order, naming every stale code of the site
// and the reference it names, then [Beside] over would.
func StaleSuppressions(records []Record, ledger *Ledger, would []Finding, fileRef func(path string) string) []report.StaleSuppression {
	sites := StaleSites(StaleRecords(records, ledger))
	out := make([]report.StaleSuppression, 0, len(sites))
	for _, site := range sites {
		first := &site[0]
		ref := cmp.Or(first.Symbol, fileRef(first.Path), first.Path)
		out = append(out, report.StaleSuppression{
			Code:      vocab.StaleSuppression,
			Mechanism: string(first.Mechanism),
			Entry:     report.SuppressionEntry{Code: first.Code, Symbol: first.Symbol, Path: first.Path, Reason: first.Reason},
			Position:  report.SuppressionPosition{Path: first.Site.Path, Line: first.Site.Line, Column: first.Site.Column},
			Symbol:    ref,
			Message:   first.Mechanism.Written() + " for " + spellCodes(namedAt(site)) + " on " + ref + " matches no current finding" + Beside(site, would, ledger),
		})
	}
	return out
}
