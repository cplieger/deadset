package shadow

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Declaration is how today's sweep holds one declaration, as the front end
// writes it beside its graph transfer: the tier the mode reaches it at and
// the tier counting test references does (empty where nothing does), for
// TypeScript the used and passed levels, and its component's root refs.
type Declaration struct {
	Ref       string   `json:"ref"`
	Tier      string   `json:"tier"`
	Counting  string   `json:"counting"`
	Component []string `json:"component"`
	Used      bool     `json:"used"`
	Passed    bool     `json:"passed"`
}

// Declarations reads the declarations the front end wrote beside a
// transfer file.
func Declarations(transfer string) ([]Declaration, error) {
	data, err := os.ReadFile(transfer + ".decl")
	if err != nil {
		return nil, err
	}
	var out []Declaration
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("read %s.decl: %w", transfer, err)
	}
	return out, nil
}

// The fields a declaration row names.
const (
	fieldTier      = "tier"
	fieldCounting  = "counting-tier"
	fieldUsed      = "used"
	fieldPassed    = "passed"
	fieldComponent = "component"
	fieldNode      = "node"
)

// held is one ref's state on either side: its strongest production tier,
// its strongest tier counting test facts, and the used and passed facts.
type held struct {
	tier, counting, test  string
	used, passed, exposed bool
}

// tierRank orders tiers strongest first, the empty tier (nothing holds it)
// last.
func tierRank(t string) int {
	if t == "" {
		return 3
	}
	return slices.Index(graph.Tiers(), graph.Tier(t))
}

// stronger is the stronger of two tiers.
func stronger(a, b string) string {
	if tierRank(b) < tierRank(a) {
		return b
	}
	return a
}

// oldHeld folds the declarations of one ref: one ref, one fate.
func oldHeld(decls []Declaration) (out map[string]*held, comps map[string][]string) {
	out, comps = map[string]*held{}, map[string][]string{}
	for i := range decls {
		d := &decls[i]
		h := out[d.Ref]
		if h == nil {
			h = &held{tier: d.Tier, counting: d.Counting}
			out[d.Ref] = h
		}
		h.tier, h.counting = stronger(h.tier, d.Tier), stronger(h.counting, d.Counting)
		h.used, h.passed = h.used || d.Used, h.passed || d.Passed
		if d.Component != nil && comps[d.Ref] == nil {
			comps[d.Ref] = d.Component
		}
	}
	return out, comps
}

// coreHeld is how the core holds every node carrying ref, or nil where no
// node does.
func coreHeld(r *core.Result, ref string) *held {
	nodes := r.Nodes(graph.Text(ref))
	if len(nodes) == 0 {
		return nil
	}
	h := &held{exposed: r.Exposed(graph.Text(ref))}
	for _, n := range nodes {
		for _, x := range r.Holds(n) {
			h.counting = stronger(h.counting, string(x.Tier))
			if x.Fact == graph.FactTest {
				h.test = stronger(h.test, string(x.Tier))
			}
			if x.Fact != graph.FactTest && x.Fact != graph.FactWhole {
				h.tier = stronger(h.tier, string(x.Tier))
			}
			h.used = h.used || x.Fact == graph.FactUsed
			h.passed = h.passed || x.Fact == graph.FactPassed
		}
	}
	return h
}

// compareDeclarations is a row per declaration the two sides hold
// differently: its tier, its tier counting test facts, for TypeScript its
// used and passed levels, and, for one both sides report in a component,
// the component's root refs.
func compareDeclarations(target, language string, decls []Declaration, r *core.Result, coreComps map[string][]string, reported map[string]int) []Row {
	old, oldComps := oldHeld(decls)
	rows := make([]Row, 0, len(old))
	for _, ref := range slices.Sorted(maps.Keys(old)) {
		row := Row{Target: target, Language: language, Ref: ref}
		rows = append(rows, compareOne(&row, old[ref], coreHeld(r, ref), oldComps[ref], coreComps[ref], reported[ref])...)
	}
	return rows
}

// compareOne is the rows of one ref the two sides hold differently.
func compareOne(row *Row, o, g *held, oc, gc []string, reported int) []Row {
	if g == nil {
		return []Row{declRow(row, fieldNode, "yes", "no", o, &held{}, reported)}
	}
	var rows []Row
	add := func(field, old, got string) {
		if old != got {
			rows = append(rows, declRow(row, field, old, got, o, g, reported))
		}
	}
	add(fieldTier, o.tier, g.tier)
	add(fieldCounting, o.counting, g.counting)
	if row.Language == string(vocab.TS) {
		add(fieldUsed, strconv.FormatBool(o.used), strconv.FormatBool(g.used))
		add(fieldPassed, strconv.FormatBool(o.passed), strconv.FormatBool(g.passed))
	}
	if oc != nil && gc != nil {
		add(fieldComponent, strings.Join(oc, " "), strings.Join(gc, " "))
	}
	return rows
}

// declRow is a declaration row, classed by declClass.
func declRow(at *Row, field, old, got string, o, g *held, reported int) Row {
	row := *at
	row.Field, row.Old, row.Core = field, old, got
	row.Class, row.Reason = declClass(field, old, got, o, g, reported)
	return row
}

// declClass classes a declaration row. The core holding a declaration at a
// stronger tier, or with a fact today's sweep does not give it, keeps more
// live: fail closed. Two rules hold differently by design: G3 holds the
// published API by its class, not a fact (confidence.2), and a test root
// holds test where today's mode pass labels it caller because it runs. A
// declaration the core holds weaker, about which it reports nothing, adds
// no finding; the switch's report differential compares what it publishes.
// Every other difference is unclassified.
func declClass(field, old, got string, o, g *held, reported int) (class, reason string) {
	if field == fieldComponent {
		return listed, "the component this declaration falls in has other roots; no finding is added and no confidence rises"
	}
	if keepsMore(field, old, got) {
		return superset, "the core holds the declaration at a stronger tier or with a fact today's sweep does not give"
	}
	if why := byDesign(field, got, o, g); why != "" {
		return duplicate, why
	}
	switch {
	case reported == byCore|byOld:
		return duplicate, "both sides report the declaration: today's labelling holds it at a tier its findings pass does not count, and the finding rows compare the two answers"
	case field == fieldTier && got == string(graph.TierMark) && reported == 0:
		return listed, "only a mark holds it in the core, so its record holds something back where today's sweep calls the record stale; the switch's report differential compares the stale records"
	case reported&byCore == 0:
		return listed, "the core holds the declaration weaker than today's sweep and reports no finding about it; the switch's report differential compares what it publishes"
	}
	return Unclassified, ""
}

// keepsMore reports whether the core's side holds the declaration more
// strongly: a stronger tier, or a fact today's sweep does not give.
func keepsMore(field, old, got string) bool {
	switch field {
	case fieldTier, fieldCounting:
		return tierRank(got) < tierRank(old)
	case fieldUsed, fieldPassed:
		return got == "true"
	}
	return false
}

// holdsAsStrongly reports whether the core holds a declaration at least as
// strongly as today's sweep, in production (a test root by its test fact)
// and counting test facts.
func holdsAsStrongly(o, g *held) bool {
	production := tierRank(g.tier) <= tierRank(o.tier) || (g.test != "" && tierRank(g.test) <= tierRank(o.tier))
	return production && tierRank(g.counting) <= tierRank(o.counting)
}

// byDesign names the rule by which the two sides hold a declaration
// differently on purpose, or is empty.
func byDesign(field, got string, o, g *held) string {
	switch {
	case (field == fieldUsed || field == fieldPassed) && holdsAsStrongly(o, g):
		return "the core holds it at least as strongly; the level only decides how a re-export passes on what the declaration names, which the emitter writes as the facts its edges give"
	case field == fieldTier && got == "" && g.test != "" && tierRank(g.test) <= tierRank(o.tier):
		return "a test root: today's mode pass labels it caller because it runs, the core gives it test at that tier"
	case g.exposed && (got == "" || got == "false"):
		return "published API: the core holds it by G3's class through a hypothetical root, not by a fact (confidence.2)"
	case field == fieldCounting && o.tier == "" && g.tier == "":
		return "both sides hold it dead in production; what tests reach decides only the test-used class, which the finding's confidence row compares"
	}
	return ""
}
