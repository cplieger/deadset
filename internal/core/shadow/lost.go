package shadow

import (
	"slices"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// liveRules is the core rule that decides each code whose subject a
// finding holds live, where the core reports fewer.
var liveRules = map[string]string{
	"DS1501": "the core counts a reference from another package as an outside use whether its source is live or dead",
	"DS1503": "the core counts a reference from another package as an outside use whether its source is live or dead",
	"DS1301": "the core counts every use but a write as a read",
}

// lost classes a finding only the report holds. A code whose subject the
// finding holds live is a superset by the rule deciding it, and a part of
// test code by the rule withholding it. A dead-declaration finding is a
// superset only where a check over how the core holds the nodes at its site
// names the rule. Anything else is unclassified.
func lost(at *Row, r *core.Result, candidates, all []core.Finding, o *finding) Row {
	row := classed(at, fieldReported, "yes", "no", false)
	if why := testPart(r, all, o, row.Code); why != "" {
		row.Class, row.Reason = superset, why
		return row
	}
	if !falls(row.Code) {
		if why := liveRules[row.Code]; why != "" {
			row.Class, row.Reason = superset, why
		}
		return row
	}
	site := atSite(candidates, o)
	if len(site) == 0 {
		return row
	}
	if why := heldBy(r, site, r.Nodes(graph.Text(row.Ref))); why != "" {
		row.Class, row.Reason = superset, why
	}
	return row
}

// testPart names the core rule that withholds a part finding of test code
// on the finding's lines: its declaration holds no fact, or is a published
// test of dead code. It is empty where neither holds.
func testPart(r *core.Result, all []core.Finding, o *finding, code string) string {
	for i := range all {
		c := &all[i]
		if c.Code != code || c.Part == nil || !o.lines[int(c.Line)] || !r.Test(c.Node) {
			continue
		}
		if len(r.Holds(c.Node)) == 0 {
			return "the core reports no part of test code no test reaches"
		}
		for j := range all {
			if all[j].Code == string(vocab.TestOfDeadCode) && all[j].Node == c.Node && all[j].Published {
				return "the core's test of dead code stands for the parts of the test"
			}
		}
	}
	return ""
}

// atSite is each node of the core's candidates about a ref that has one on
// a line the report's finding sits on.
func atSite(candidates []core.Finding, o *finding) []int {
	var nodes []int
	for i := range candidates {
		if c := &candidates[i]; o.lines[int(c.Line)] && !slices.Contains(nodes, c.Node) {
			nodes = append(nodes, c.Node)
		}
	}
	return nodes
}

// heldBy names how the core holds a dead-declaration finding's subject so
// that it reports none: a node at the site holds a production fact, a test
// declaration there holds test, a mark holds it in the marked view, or
// another node carrying the shared ref holds a production fact. It is empty
// where none does.
func heldBy(r *core.Result, site, all []int) string {
	for _, n := range site {
		if h, ok := strongest(r, n, production); ok && h.Tier != graph.TierMark {
			return "the core holds the subject live: " + string(h.Fact) + " at " + string(h.Tier)
		}
	}
	for _, n := range site {
		if h, ok := strongest(r, n, test); ok && r.Test(n) && h.Tier != graph.TierMark {
			return "the core holds the test declaration live through the tests that reach it: test at " + string(h.Tier)
		}
	}
	for _, n := range site {
		if h, ok := strongest(r, n, production); ok {
			return "a mark holds the subject in the core's marked view: " + string(h.Fact) + " at " + string(h.Tier)
		}
	}
	for _, n := range all {
		if h, ok := strongest(r, n, production); ok && !slices.Contains(site, n) && h.Tier != graph.TierMark {
			return "a shared public ref: another occurrence holds " + string(h.Fact) + " at " + string(h.Tier)
		}
	}
	return ""
}

// production and test select the facts that hold a declaration in
// production and in test code.
func production(f graph.Fact) bool { return f != graph.FactTest && f != graph.FactWhole }
func test(f graph.Fact) bool       { return f == graph.FactTest }

// strongest is the fact of those which selects that node n holds at the
// strongest tier.
func strongest(r *core.Result, n int, which func(graph.Fact) bool) (core.Holding, bool) {
	var best core.Holding
	found := false
	for _, h := range r.Holds(n) {
		if which(h.Fact) && (!found || tierRank(string(h.Tier)) < tierRank(string(best.Tier))) {
			best, found = h, true
		}
	}
	return best, found
}
