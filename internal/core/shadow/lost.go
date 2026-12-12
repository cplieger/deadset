package shadow

import (
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// shapes is, per language, each ledger row that owes a candidate for a
// declaration shape its front end's graph sends none for, and the test that
// tells the shape from the finding's ref, site and the name the report
// spells it by.
var shapes = map[string]map[string]func(ref, site, name string) bool{
	string(vocab.Go): {
		"p4-go-local-declarations": local,
	},
	string(vocab.TS): {
		"p4-ts-ambient-candidates": ambient,
	},
}

// local reports a declaration inside a function body, which the report
// names by its enclosing declaration's ref at its own position.
func local(ref, _, name string) bool {
	return name != "" && lastName(name) != lastName(nameOf(ref))
}

// ambient reports a declaration of a declaration file, of a module
// declaration or of a global augmentation.
func ambient(ref, site, _ string) bool {
	name := nameOf(ref)
	return strings.HasSuffix(site, ".d.ts") || strings.HasSuffix(site, ".d.mts") || strings.HasSuffix(site, ".d.cts") ||
		strings.HasPrefix(name, "global.") || strings.HasPrefix(name, "'")
}

// nameOf is the part of a ref after its number sign.
func nameOf(ref string) string {
	_, name, _ := strings.Cut(ref, "#")
	return name
}

// lastName is the last dotted segment of a name.
func lastName(name string) string {
	return name[strings.LastIndex(name, ".")+1:]
}

// liveRules is the core rule that decides each code whose subject a
// finding holds live, where the core reports fewer.
var liveRules = map[string]string{
	"DS1501": "the core counts a reference from another package as an outside use whether its source is live or dead",
	"DS1503": "the core counts a reference from another package as an outside use whether its source is live or dead",
	"DS1301": "the core counts every use but a write as a read",
}

// lost classes a finding only the report holds. A code the front end's
// graph does not emit yet is an emitter gap by its ledger row, and a code
// whose subject the finding holds live is a superset by the rule deciding
// it. A dead-declaration finding is a superset only where a check over how
// the core holds the nodes at its site names the rule, and an emitter gap
// where the graph sends no candidate there in a shape a ledger row owes.
// Anything else is unclassified.
func lost(at *Row, r *core.Result, candidates []core.Finding, o *finding) Row {
	row := classed(at, fieldReported, "yes", "no", false)
	if ledger := gapOf(row.Language, row.Code); ledger != "" {
		row.Class, row.Reason = gap, "the front end's graph does not emit "+row.Code+" yet ("+ledger+", owned by "+owners[ledger]+")"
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
		for ledger, is := range shapes[row.Language] {
			if is(row.Ref, row.Site, o.name) {
				row.Class, row.Reason = gap, "the front end's graph sends no candidate at the finding's site, a shape it does not emit yet ("+ledger+", owned by "+owners[ledger]+")"
			}
		}
		return row
	}
	if why := heldBy(r, site, r.Nodes(graph.Text(row.Ref))); why != "" {
		row.Class, row.Reason = superset, why
	}
	return row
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
