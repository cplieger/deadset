package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A finding is about its declaration, which its symbol ref names. Two
// reports' findings are matched by that identity, so a finding whose code,
// position or component changed is one finding that changed, never a lost
// finding beside a new one. A report lists only what it publishes: it counts
// what its minimum withheld and what its cap omitted (totals.withheld,
// totals.omitted), so what a side withheld or omitted at a leg is read from
// the same side's runs of the same target at the possible leg (the lowest
// minimum) and at the defaults leg (no cap): its publication evidence.

// The legs whose runs are another leg's publication evidence.
const (
	legDefaults = "defaults"
	legPossible = "possible"
	legCap1     = "cap1"
)

// reportExits are the exits of a run that wrote its report: the contract's
// 0 and 1, and the dev set's pending 4.
var reportExits = []string{"0", "1", "4"}

// inventory counts what one run of a side published, by identity; incomplete
// is why the run cannot stand for that side's findings at its leg, empty when
// it can.
type inventory struct {
	count      map[string]int
	incomplete string
}

func (v *inventory) has(id string) int {
	if v == nil {
		return 0
	}
	return v.count[id]
}

// evidence is one side's publication evidence at one leg: nil where the leg
// withholds and omits nothing the comparison can miss (the possible leg, or a
// side that published no report there, which published nothing at any leg).
type evidence struct {
	// floor is the side's possible run, which withholds nothing.
	floor *inventory
	// uncapped is the side's defaults run, for the cap1 leg.
	uncapped *inventory
	// published is what the compared run itself published, and used how many
	// of its withheld and omitted findings already explain a row.
	published, usedWithheld, usedOmitted map[string]int
}

// hidden is how many findings of id the side's run did not publish while its
// evidence runs did, and no row has taken yet: below the minimum (withheld)
// or past the cap (omitted). why is set where an evidence run cannot tell.
func (e *evidence) hidden(id string) (withheld, omitted int, why string) {
	if e == nil {
		return 0, 0, ""
	}
	if e.floor.incomplete != "" {
		return 0, 0, e.floor.incomplete
	}
	shown := e.published[id]
	if e.uncapped != nil {
		if e.uncapped.incomplete != "" {
			return 0, 0, e.uncapped.incomplete
		}
		withheld = e.floor.count[id] - e.uncapped.count[id]
		omitted = e.uncapped.count[id] - shown
	} else {
		withheld = e.floor.count[id] - shown
	}
	return max(0, withheld-e.usedWithheld[id]), max(0, omitted-e.usedOmitted[id]), ""
}

// readEvidence is the publication evidence of side name at leg for target:
// nil at the possible leg and for a side without a report there.
func readEvidence(out, leg, target, name string, s *side) (*evidence, error) {
	if leg == legPossible || s.report == nil {
		return nil, nil
	}
	published := counts(objects(normalizeReport(s.report)["findings"]))
	e := &evidence{published: published, usedWithheld: map[string]int{}, usedOmitted: map[string]int{}}
	var err error
	e.floor, err = readInventory(out, legPossible, target, name, true, published)
	if err != nil {
		return nil, err
	}
	if leg == legCap1 {
		e.uncapped, err = readInventory(out, legDefaults, target, name, false, published)
		if err != nil {
			return nil, err
		}
	}
	return e, nil
}

// readInventory reads one evidence run: it must have exited with its report,
// omitted nothing, at the floor withheld nothing, and hold every finding the
// compared run published.
func readInventory(out, leg, target, name string, floor bool, published map[string]int) (*inventory, error) {
	s, ok, err := readSide(filepath.Join(out, leg, filepath.FromSlash(target)), name)
	if err != nil {
		return nil, err
	}
	v := &inventory{}
	switch {
	case !ok:
		v.incomplete = "no " + leg + " run of " + name
	case s.report == nil:
		v.incomplete = "the " + leg + " run of " + name + " wrote no report"
	case !slices.Contains(reportExits, s.exit):
		v.incomplete = "the " + leg + " run of " + name + " exited " + s.exit
	}
	if v.incomplete != "" {
		return v, nil
	}
	report := normalizeReport(s.report)
	totals := asObject(report["totals"])
	if n := fmt.Sprint(totals["omitted"]); n != "0" {
		v.incomplete = "the " + leg + " run of " + name + " omitted " + n + " findings"
		return v, nil
	}
	if floor {
		for _, level := range []string{"certain", "probable", confidencePossible} {
			if n := fmt.Sprint(asObject(totals["withheld"])[level]); n != "0" {
				v.incomplete = "the " + leg + " run of " + name + " withheld " + n + " " + level + " findings"
				return v, nil
			}
		}
	}
	v.count = counts(objects(report["findings"]))
	for _, id := range sortedKeys(published) {
		if v.count[id] < published[id] {
			v.incomplete = "the " + leg + " run of " + name + " does not hold every finding of " + id + " this run published"
			return v, nil
		}
	}
	return v, nil
}

func counts(findings []map[string]any) map[string]int {
	out := map[string]int{}
	for _, f := range findings {
		out[occurrenceID(f)]++
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// occurrenceID is the declaration a finding is about: its symbol ref, or
// where it has no ref its code and position. A ref names its language.
func occurrenceID(f map[string]any) string {
	sym, _ := f["symbol"].(map[string]any)
	if ref, ok := field(sym, "ref").(string); ok && ref != "" {
		return ref
	}
	pos, _ := f["position"].(map[string]any)
	return canon([]any{nil, f["code"], field(pos, "path"), field(pos, "line"), field(pos, "column")})
}

// findingSubject names one finding in a row: its identity, code and path.
func findingSubject(prefix string, f map[string]any) string {
	return prefix + "finding " + canon([]any{occurrenceID(f), f["code"], field(asObject(f["position"]), "path")})
}

// groupSubject names the findings of one identity that no pairing settles.
func groupSubject(prefix, id string) string {
	return prefix + "finding " + canon([]any{id, nil, nil})
}

// compareOccurrences rows every difference between the findings two runs
// published at one leg, each identity on its own; before and after are each
// side's publication evidence.
func compareOccurrences(c *collector, prefix string, before, after []map[string]any, evBefore, evAfter *evidence) {
	group := func(list []map[string]any) map[string][]map[string]any {
		out := map[string][]map[string]any{}
		for _, f := range list {
			out[occurrenceID(f)] = append(out[occurrenceID(f)], f)
		}
		return out
	}
	b, a := group(before), group(after)
	for _, id := range unionKeys(toAny(b), toAny(a)) {
		compareIdentity(c, prefix, id, b[id], a[id], evBefore, evAfter)
	}
	order := func(list []map[string]any) []string {
		out := make([]string, len(list))
		for i, f := range list {
			out[i] = canon(f)
		}
		return out
	}
	bo, ao := order(before), order(after)
	if !slices.Equal(bo, ao) && slices.Equal(slices.Sorted(slices.Values(bo)), slices.Sorted(slices.Values(ao))) {
		c.add(prefix+"findings order", classChanged, "", "the same findings in another order")
	}
}

// compareIdentity rows the findings of one identity. Findings equal in every
// member leave the published output as it was, so they pair first; the rest
// pair where the source settles it (one finding per path, then per code, then
// per position, then per projection), a pair is compared member by member, a
// finding only one side published is read against the other side's evidence,
// and a remainder no pairing settles is one row, unresolved where some reading
// of it raises a confidence or publishes what the reference withheld.
func compareIdentity(c *collector, prefix, id string, before, after []map[string]any, evBefore, evAfter *evidence) {
	left, right := withoutEqual(before, after)
	var pairs [][2]map[string]any
	for _, key := range []func(map[string]any) string{byPath, byPathCode, byPosition, projection} {
		var found [][2]map[string]any
		found, left, right = pairUnique(left, right, key)
		pairs = append(pairs, found...)
	}
	if len(left) == 1 && len(right) == 1 {
		pairs = append(pairs, [2]map[string]any{left[0], right[0]})
		left, right = nil, nil
	}
	for _, p := range pairs {
		compareFinding(c, findingSubject(prefix, p[0]), p[0], p[1])
	}
	switch {
	case len(left) == 0:
		for _, f := range right {
			appeared(c, prefix, id, f, evBefore)
		}
	case len(right) == 0:
		for _, f := range left {
			vanished(c, prefix, id, f, evAfter)
		}
	default:
		ambiguous(c, prefix, id, left, right, evBefore)
	}
}

// appeared rows a finding the head published and the reference side did not:
// raised where the reference's possible run held it (a publication across the
// minimum), changed where only the cap kept it out of the reference's cap1
// run, unresolved where the reference's evidence cannot tell, and new
// otherwise.
func appeared(c *collector, prefix, id string, f map[string]any, ev *evidence) {
	subject := findingSubject(prefix, f)
	withheld, omitted, why := ev.hidden(id)
	switch {
	case why != "":
		c.add(subject+" appeared", classUnresolved, "no publication evidence: "+why, canon(f["confidence"]))
	case withheld > 0:
		ev.usedWithheld[id]++
		c.add(subject+" promoted", classRaised, "withheld", canon(f["confidence"]))
	case omitted > 0:
		ev.usedOmitted[id]++
		c.add(subject+" cap", classChanged, "omitted", canon(f["confidence"]))
	default:
		c.add(subject+" appeared", classNew, absent, canon(f["confidence"]))
	}
}

// vanished rows a finding the reference published and the head did not: lost
// whether the head withheld it or dropped it, and a change of which finding
// the cap kept where the head's defaults run published it.
func vanished(c *collector, prefix, id string, f map[string]any, ev *evidence) {
	subject := findingSubject(prefix, f)
	withheld, omitted, why := ev.hidden(id)
	switch {
	case why == "" && omitted > 0:
		ev.usedOmitted[id]++
		c.add(subject+" cap", classChanged, canon(f["confidence"]), "omitted")
	case why == "" && withheld > 0:
		ev.usedWithheld[id]++
		c.add(subject+" demoted", classLostTrue, canon(f["confidence"]), "withheld")
	default:
		c.add(subject+" vanished", classLostTrue, canon(f["confidence"]), absent)
	}
}

// ambiguous rows the findings of one identity both sides hold that no pairing
// settles. Where both sides publish the same projections, nothing a reader
// compares moved: the group is one changed row. Otherwise, where some
// correspondence of them raises a confidence, or a finding the reference
// withheld may be among the head's, the group is unresolved: no ledger line
// can clear it. Otherwise the group is one row, lost where some
// correspondence lowers a confidence, and each finding one side holds more is
// a row of its own.
func ambiguous(c *collector, prefix, id string, left, right []map[string]any, evBefore *evidence) {
	subject := groupSubject(prefix, id)
	b, a := projections(left), projections(right)
	if b == a {
		c.add(subject+" ambiguous", classChanged, b, a)
		return
	}
	withheld, _, why := evBefore.hidden(id)
	if maxRank(right) > minRank(left) || withheld > 0 || why != "" {
		c.add(subject+" ambiguous", classUnresolved, b, a)
		return
	}
	class := classChanged
	if maxRank(left) > minRank(right) {
		class = classLostTrue
	}
	c.add(subject+" ambiguous", class, b, a)
	for range len(right) - len(left) {
		c.add(subject+" appeared", classNew, absent, a)
	}
	for range len(left) - len(right) {
		c.add(subject+" vanished", classLostTrue, b, absent)
	}
}

// projection is what a reader of a finding compares first: its language,
// code, path, line, column, confidence, severity, fixability, and its
// component's root and size. report-diff.py --check counts the same.
func projection(f map[string]any) string {
	pos, comp := asObject(f["position"]), asObject(f["component"])
	return canon([]any{
		f["language"], f["code"], field(pos, "path"), field(pos, "line"), field(pos, "column"), f["confidence"],
		f["severity"], f["fixability"], field(comp, "root"), field(comp, "symbol_count"),
	})
}

// projections is a group's findings as their projections, sorted.
func projections(list []map[string]any) string {
	out := make([]string, len(list))
	for i, f := range list {
		out[i] = projection(f)
	}
	slices.Sort(out)
	return "[" + strings.Join(out, ",") + "]"
}

func maxRank(list []map[string]any) int {
	m := 0
	for _, f := range list {
		m = max(m, rankOf(f))
	}
	return m
}

func minRank(list []map[string]any) int {
	m := 0
	for i, f := range list {
		if r := rankOf(f); i == 0 || r < m {
			m = r
		}
	}
	return m
}

// rankOf is a finding's confidence rank, a value the contract does not name
// ranking above every other, so it can never pass as lowered.
func rankOf(f map[string]any) int {
	if r := confidenceRank(f["confidence"]); r > 0 {
		return r
	}
	return 4
}

// withoutEqual takes out every two findings equal in every member.
func withoutEqual(before, after []map[string]any) (left, right []map[string]any) {
	left = slices.Clone(before)
	for _, f := range after {
		at := slices.IndexFunc(left, func(g map[string]any) bool { return canon(g) == canon(f) })
		if at < 0 {
			right = append(right, f)
			continue
		}
		left = slices.Delete(left, at, at+1)
	}
	slices.SortFunc(left, func(x, y map[string]any) int { return strings.Compare(canon(x), canon(y)) })
	slices.SortFunc(right, func(x, y map[string]any) int { return strings.Compare(canon(x), canon(y)) })
	return left, right
}

// pairUnique pairs each finding whose key exactly one finding of each side
// holds.
func pairUnique(left, right []map[string]any, key func(map[string]any) string) (pairs [][2]map[string]any, restLeft, restRight []map[string]any) {
	countOf := func(list []map[string]any) map[string]int {
		out := map[string]int{}
		for _, f := range list {
			out[key(f)]++
		}
		return out
	}
	cl, cr := countOf(left), countOf(right)
	paired := map[string]map[string]any{}
	for _, f := range right {
		if k := key(f); cl[k] == 1 && cr[k] == 1 {
			paired[k] = f
		} else {
			restRight = append(restRight, f)
		}
	}
	for _, f := range left {
		if g, ok := paired[key(f)]; ok {
			pairs = append(pairs, [2]map[string]any{f, g})
		} else {
			restLeft = append(restLeft, f)
		}
	}
	return pairs, restLeft, restRight
}

func byPath(f map[string]any) string {
	return canon(field(asObject(f["position"]), "path"))
}

func byPathCode(f map[string]any) string {
	return canon([]any{field(asObject(f["position"]), "path"), f["code"]})
}

func byPosition(f map[string]any) string {
	pos := asObject(f["position"])
	return canon([]any{field(pos, "path"), f["code"], field(pos, "line"), field(pos, "column")})
}

// componentsAsMembers writes each finding's component as its members instead
// of its identifier, which each build numbers its own way: the refs the
// report's component listing names where both reports list components, and
// otherwise the refs of the findings of the report naming the same component.
// The listing itself is compared as its members, each component's sorted.
func componentsAsMembers(before, after map[string]any) {
	listed := has(before, "components") && has(after, "components")
	for _, report := range []map[string]any{before, after} {
		members := map[string][]string{}
		if listed {
			for _, entry := range objects(report["components"]) {
				id := fmt.Sprint(entry["id"])
				for _, m := range objects(entry["members"]) {
					members[id] = append(members[id], fmt.Sprint(m["ref"]))
				}
			}
		} else {
			for _, f := range objects(report["findings"]) {
				id := fmt.Sprint(field(asObject(f["component"]), "id"))
				members[id] = append(members[id], fmt.Sprint(field(asObject(f["symbol"]), "ref")))
			}
		}
		for _, f := range objects(report["findings"]) {
			comp := asObject(f["component"])
			if comp == nil {
				continue
			}
			list := slices.Clone(members[fmt.Sprint(comp["id"])])
			slices.Sort(list)
			comp["members"] = toStrings(list)
			delete(comp, "id")
		}
		if entries := objects(report["components"]); len(entries) > 0 {
			out := make([]string, len(entries))
			for i, entry := range entries {
				list := slices.Clone(members[fmt.Sprint(entry["id"])])
				slices.Sort(list)
				out[i] = canon(list)
			}
			slices.Sort(out)
			report["components"] = toStrings(out)
		}
	}
}

func toStrings(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

// memberName writes a member name that holds a separator of a row's subject
// as a quoted string, so no member name reads as a path of two.
func memberName(k string) string {
	if strings.ContainsAny(k, ".[] #\"") {
		return strconv.Quote(k)
	}
	return k
}
