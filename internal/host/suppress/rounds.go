package suppress

import (
	"cmp"
	"slices"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Rounds is a baseline write's private computation over the core: each
// round solves a copy of the unsolved core with the ignore records and the
// rows recorded so far, so the rows never depend on the report the run
// publishes, its cap included.
type Rounds struct {
	// Core is the unsolved core every fragment was folded into.
	Core *core.Core

	// Withhold is what the dials withhold of each finding, aligned with it.
	Withhold func(res *core.Result, found []core.Finding) []Withholding

	// Allows reports whether the configuration sets a code's severity to
	// allow.
	Allows func(code vocab.Code) bool

	// Rooted is the rooted gate as [Dials] reads it.
	Rooted func(code vocab.Code, bound string) bool

	// Ignore is the ignore file's records, read as on every run.
	Ignore []Record
}

// Rows is the rows the write records: [fixpoint] over the rounds.
func (rs *Rounds) Rows() ([]Recorded, error) { return fixpoint(rs.round) }

// round solves a copy of the core with the rows read so far. It records
// every finding the report would hold, whose subject a row can name, and
// reports its stale rows.
func (rs *Rounds) round(read []Recorded) (recorded, stale []Recorded, err error) {
	c := rs.Core.Clone()
	external := slices.Clone(rs.Ignore)
	for i, row := range read {
		external = append(external, Record{
			Code: row.Code, Symbol: row.Symbol, Path: row.Path, Reason: "recorded", Mechanism: Baseline,
			Site: Site{Path: BaselineFileName, Line: i + 1, Column: 1},
		})
	}
	Seed(c, external)
	res, err := c.Solve()
	if err != nil {
		return nil, nil, err
	}
	found := res.Findings()
	withheld, byRecord := rs.Withhold(res, found), ByRecords(found)
	for i := range found {
		if f := &found[i]; !byRecord(i) && !f.Folded && withheld[i] == "" && names(vocab.Code(f.Code).Subject(), Baseline) {
			recorded = append(recorded, Recorded{Code: vocab.Code(f.Code), Symbol: cmp.Or(res.PartRef(f.Candidate), f.Ref.Value), Path: f.Path})
		}
	}
	records, would := FromCore(res, found, withheld, external)
	ledger := Decide(records, would, &Dials{Allows: rs.Allows, Held: res.Held, Rooted: rs.Rooted, Unread: res.Unread})
	gone := StaleRecords(records, ledger)
	for i := range gone {
		if gone[i].Mechanism == Baseline {
			stale = append(stale, Recorded{Code: gone[i].Code, Symbol: gone[i].Symbol, Path: gone[i].Path})
		}
	}
	return recorded, stale, nil
}

// ByRecords is whether a record withholds each finding: the marked view
// withholds it, or a record withholds a root of its component that no other
// finding about that root stands for, which withholds what falls with it.
func ByRecords(found []core.Finding) func(i int) bool {
	standing := map[int]bool{}
	for i := range found {
		if f := &found[i]; f.Marked {
			standing[f.Node] = true
		}
	}
	held := map[int]bool{}
	for i := range found {
		if f := &found[i]; f.Published && f.Root && f.Component >= 0 && !f.Marked && !standing[f.Node] {
			held[f.Component] = true
		}
	}
	return func(i int) bool {
		f := &found[i]
		return !f.Marked || (f.Component >= 0 && held[f.Component])
	}
}

// OutOfScope is every row of a baseline the run does not read, a scheme no
// language in scope reads or a path outside its targets, in document order:
// a write keeps each member for member.
func OutOfScope(entries []Entry, inScope func(symbol, path string) bool) []Entry {
	var kept []Entry
	for i := range entries {
		if !inScope(entries[i].Symbol, value(entries[i].Path)) {
			kept = append(kept, entries[i])
		}
	}
	return kept
}
