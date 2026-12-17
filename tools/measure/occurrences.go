package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A finding is the claim its full key names: language, symbol ref, kind and
// name, code, path, line and column. Two sides' records are one claim only
// under one key, so a changed key departs and arrives and never pairs. What
// a side withheld or omitted at a leg is what its possible and defaults runs
// of the target publish and that run does not; an arrival is new only where
// no reference record could be the same subject unpublished or lower.

// The legs whose runs are another leg's publication evidence.
const (
	legDefaults = "defaults"
	legPossible = "possible"
	legCap1     = "cap1"
)

// reportExits are the exits of a run that wrote its report: the contract's
// 0 and 1, and the dev set's pending 4. noReportExits are those of a run that
// answered without one: a refusal, a setup failure, no program to run.
var (
	reportExits   = []string{"0", "1", "4"}
	noReportExits = []string{"2", "3", "no-program"}
)

// The states of a finding in a side's inventory at one leg.
const (
	statePublished = "published"
	stateWithheld  = "withheld"
	stateOmitted   = "omitted"
)

// codeDependency is the code of a finding about a dependency, which names the
// component of the code holding it and is no member of it.
const codeDependency = "DS1701"

// The before states of an appearance no evidence can tell from a raise or a
// publication, and the subjects of a target's evidence rows.
const (
	noReportHere     = "no report at this leg"
	noEvidence       = "no publication evidence"
	mayBePredecessor = "may be a lower or unpublished reference record"
	unnamedUnit      = "the unit has members no report names"
	eventEvidence    = "publication evidence"
	rowContradiction = "findings " + eventEvidence
	rowHeadEvidence  = "findings head evidence"
)

// record is one finding of one run. f is the finding without its
// component's identifier; unit is the component's members as canonical JSON,
// shared by the records of one component.
type record struct {
	f       map[string]any
	members []any
	raw     string
	unit    string
	comp    string
	key     string
	state   string
	rank    int
	index   int
	unnamed bool
}

// claim is the finding with its component's members, as canonical JSON.
func (r *record) claim() string {
	comp := asObject(r.f["component"])
	if comp == nil {
		return canon(r.f)
	}
	f, withMembers := maps.Clone(r.f), maps.Clone(comp)
	withMembers["members"] = r.members
	f["component"] = withMembers
	return canon(f)
}

// newRecords reads the findings of one report as records in state.
func newRecords(report map[string]any, state string) []*record {
	members := memberLists(report)
	units := make(map[string]string, len(members))
	for id, list := range members {
		units[id] = canon(list)
	}
	list := objects(report["findings"])
	out := make([]*record, 0, len(list))
	for i, finding := range list {
		r := &record{f: maps.Clone(finding), unit: absent, state: state, index: i, rank: confidenceRank(finding["confidence"])}
		if comp := asObject(finding["component"]); comp != nil {
			r.comp = fmt.Sprint(comp["id"])
			short := maps.Clone(comp)
			delete(short, "id")
			r.f["component"] = short
			r.members, r.unit = members[r.comp], units[r.comp]
			if r.members == nil {
				r.members, r.unit = []any{}, "[]"
			}
			n, _ := strconv.Atoi(number(comp["symbol_count"]))
			r.unnamed = n > len(r.members)
		}
		r.raw = canon(r.f)
		sym, pos := asObject(r.f["symbol"]), asObject(r.f["position"])
		r.key = canon([]any{r.f["language"], field(sym, "ref"), field(sym, "kind"), field(sym, "name"), r.f["code"], field(pos, "path"), field(pos, "line"), field(pos, "column")})
		out = append(out, r)
	}
	return out
}

// memberLists is each component's members as positioned symbols (ref, name,
// position), sorted: those the report's listing names where it lists
// components, else the subjects of its findings naming the component, a
// dependency finding left out, since it is no member of what it names.
func memberLists(report map[string]any) map[string][]any {
	sets := map[string]map[string]any{}
	add := func(id string, member any) {
		if sets[id] == nil {
			sets[id] = map[string]any{}
		}
		sets[id][canon(member)] = member
	}
	if has(report, "components") {
		for _, entry := range objects(report["components"]) {
			sets[fmt.Sprint(entry["id"])] = map[string]any{}
			for _, m := range objects(entry["members"]) {
				add(fmt.Sprint(entry["id"]), m)
			}
		}
	} else {
		for _, f := range objects(report["findings"]) {
			comp := asObject(f["component"])
			if comp == nil || f["code"] == codeDependency {
				continue
			}
			sym := asObject(f["symbol"])
			add(fmt.Sprint(comp["id"]), map[string]any{"ref": field(sym, "ref"), "name": field(sym, "name"), "position": f["position"]})
		}
	}
	out := make(map[string][]any, len(sets))
	for id, set := range sets {
		list := make([]any, 0, len(set))
		for _, k := range slices.Sorted(maps.Keys(set)) {
			list = append(list, set[k])
		}
		out[id] = list
	}
	return out
}

// listingMembers is a component listing as its entries' members, in the
// listing's order, each entry's identifier left out.
func listingMembers(v any) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	out := make([]any, len(list))
	for i, entry := range list {
		if e, ok := entry.(map[string]any); ok {
			out[i] = e["members"]
		} else {
			out[i] = entry
		}
	}
	return out
}

// evidence is what one side's runs of a target say about its run at leg: the
// reports of its possible run (floor) and, at the cap1 leg, of its defaults
// run (uncapped), each with why it cannot serve where it cannot. noReport is
// set where the run at leg wrote no report, and none where no run of the
// side at any leg wrote one, each answering without.
type evidence struct {
	floor, uncapped          map[string]any
	leg, floorWhy, cappedWhy string
	noReport, none           bool
}

// readEvidence reads the publication evidence of side name at leg for
// target, where s is that side's run at leg.
func readEvidence(out, leg, target, name string, s *side) (*evidence, error) {
	e := &evidence{leg: leg}
	if s.report == nil {
		none, err := answeredNowhere(out, target, name)
		e.noReport, e.none = true, none
		return e, err
	}
	if leg == legPossible {
		return e, nil
	}
	dir := filepath.Join(out, leg, filepath.FromSlash(target))
	var err error
	if e.floor, e.floorWhy, err = readCompanion(out, legPossible, target, name, dir); err != nil {
		return nil, err
	}
	if leg == legCap1 {
		e.uncapped, e.cappedWhy, err = readCompanion(out, legDefaults, target, name, dir)
	}
	return e, err
}

// answeredNowhere is whether side name ran target at every leg and each run
// answered without a report.
func answeredNowhere(out, target, name string) (bool, error) {
	for _, leg := range legs {
		s, ok, err := readSide(filepath.Join(out, leg, filepath.FromSlash(target)), name)
		if err != nil || !ok || s.report != nil || s.reportErr != nil || len(s.analyzers) > 0 || !slices.Contains(noReportExits, s.exit) {
			return false, err
		}
	}
	return true, nil
}

// readCompanion reads side name's run at leg as evidence for its run in dir:
// its report, normalized; or why it cannot serve: no run or no valid report,
// an exit no report run ends with, an identity record missing or naming
// another build or target, or findings it withheld or omitted itself.
func readCompanion(out, leg, target, name, dir string) (report map[string]any, why string, err error) {
	at := filepath.Join(out, leg, filepath.FromSlash(target))
	s, ok, err := readSide(at, name)
	if err == nil && ok {
		err = validated(s)
	}
	switch {
	case err != nil:
		return nil, "", err
	case !ok:
		return nil, "no " + leg + " run", nil
	case s.reportErr != nil:
		return nil, "the " + leg + " run wrote a malformed report: " + s.reportErr.Error(), nil
	case s.report == nil:
		return nil, "the " + leg + " run wrote no report", nil
	case !slices.Contains(reportExits, s.exit):
		return nil, "the " + leg + " run exited " + s.exit, nil
	}
	if same, err := sameRun(filepath.Join(dir, name+".identity"), filepath.Join(at, name+".identity")); err != nil || !same {
		return nil, "the " + leg + " run records no identity or another build or target", err
	}
	report = normalizeReport(s.report)
	if n := number(asObject(report["totals"])["omitted"]); n != "0" {
		return nil, "the " + leg + " run omitted " + n + " findings", nil
	}
	if leg == legPossible && unlisted(asObject(report["totals"])) {
		return nil, "the " + leg + " run withheld findings", nil
	}
	return report, "", nil
}

// confidenceLevels are the confidences totals.withheld counts.
var confidenceLevels = []string{"certain", confidenceProbable, confidencePossible}

// sameRun is whether two identity records name the same build and target:
// both present and equal but for the leg, the central file and the
// repository configuration the leg sets.
func sameRun(a, b string) (bool, error) {
	var lines [2][]string
	for i, name := range []string{a, b} {
		data, err := os.ReadFile(name)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			if !strings.HasPrefix(line, "leg ") && !strings.HasPrefix(line, "central ") && !strings.HasPrefix(line, "config ") {
				lines[i] = append(lines[i], line)
			}
		}
	}
	return slices.Equal(lines[0], lines[1]), nil
}

func number(v any) string { return fmt.Sprint(v) }

// inventory is one side's findings at one leg: those it published, in its
// report's order, and those it withheld or omitted, each as its possible run
// shows it where that run serves. missing is why the hidden ones cannot be
// told, and contradiction why the side's own runs disagree on them.
type inventory struct {
	published, hidden      []*record
	missing, contradiction string
	noReport, none         bool
}

func (inv *inventory) complete() bool { return inv.missing == "" && inv.contradiction == "" }

// inventoryOf is the inventory of report, read with its evidence.
func inventoryOf(report map[string]any, ev *evidence) *inventory {
	if ev.noReport {
		return &inventory{missing: noReportHere, noReport: true, none: ev.none}
	}
	inv := &inventory{published: newRecords(report, statePublished)}
	totals := asObject(report["totals"])
	switch {
	case ev.leg == legPossible:
		if unlisted(totals) {
			inv.missing = "the run withheld or omitted findings no run lists"
		}
	case ev.leg == legCap1:
		inv.capped(ev, totals)
	case number(totals["omitted"]) != "0":
		inv.missing = "the run omitted " + number(totals["omitted"]) + " findings no run lists"
	case ev.floor == nil:
		inv.missing = ev.floorWhy
	default:
		inv.fromFloor(ev.floor, inv.published, totals, "this run")
	}
	return inv
}

// capped reads the inventory of a cap1 run: it publishes one finding where
// it has any, and omits the rest, which its defaults run publishes. Each
// companion that serves is held to the run on its own.
func (inv *inventory) capped(ev *evidence, totals map[string]any) {
	eligible, _ := strconv.Atoi(number(totals["findings"]))
	if len(inv.published) != min(1, eligible) {
		inv.contradiction = fmt.Sprintf("this run publishes %d of %d findings under a cap of one", len(inv.published), eligible)
		return
	}
	if ev.uncapped == nil {
		inv.missing = ev.cappedWhy
		if ev.floor != nil {
			if twins, _, ok := split(newRecords(ev.floor, stateWithheld), inv.published); ok {
				inv.published = twins
			} else {
				inv.contradiction = "the possible run does not hold every finding this run publishes"
			}
		}
		return
	}
	uncapped := newRecords(ev.uncapped, stateOmitted)
	twins, omitted, ok := split(uncapped, inv.published)
	switch {
	case !ok:
		inv.contradiction = "the defaults run does not hold every finding this run publishes"
	case len(inv.published) != min(1, len(uncapped)):
		inv.contradiction = fmt.Sprintf("this run publishes %d findings, and its defaults run publishes %d", len(inv.published), len(uncapped))
	case number(totals["omitted"]) != strconv.Itoa(len(omitted)):
		inv.contradiction = fmt.Sprintf("this run counts %s omitted findings, and its defaults run holds %d more", number(totals["omitted"]), len(omitted))
	case canon(asObject(ev.uncapped["totals"])["withheld"]) != canon(totals["withheld"]):
		inv.contradiction = "this run and its defaults run count other withheld findings"
	case ev.floor == nil:
		inv.missing = ev.floorWhy
	default:
		inv.fromFloor(ev.floor, append(twins, omitted...), asObject(ev.uncapped["totals"]), "the defaults run")
	}
}

// fromFloor holds the records shown to the floor run's report: each must be
// one of its records, and the rest of its records are withheld and match the
// withheld counts of totals. The inventory then holds the floor's records,
// each shown one in its state and place.
func (inv *inventory) fromFloor(floor map[string]any, shown []*record, totals map[string]any, run string) {
	twins, withheld, ok := split(newRecords(floor, stateWithheld), shown)
	switch {
	case !ok:
		inv.contradiction = "the possible run does not hold every finding " + run + " publishes"
	case !samePartition(shown, twins):
		inv.contradiction = "the possible run groups the findings " + run + " publishes into other components"
	default:
		inv.contradiction = reconcileWithheld(withheld, totals, run)
	}
	if inv.contradiction != "" {
		return
	}
	inv.published, inv.hidden = nil, withheld
	for _, r := range twins {
		if r.state == statePublished {
			inv.published = append(inv.published, r)
		} else {
			inv.hidden = append(inv.hidden, r)
		}
	}
}

// split is the twin in companion of each record of list, taken record for
// record by equal finding, in list's state and place, and the records of
// companion left over; ok is false where list holds a record companion lacks.
func split(companion, list []*record) (twins, rest []*record, ok bool) {
	free := map[string][]*record{}
	for _, r := range companion {
		free[r.raw] = append(free[r.raw], r)
	}
	for _, r := range list {
		queue := free[r.raw]
		if len(queue) == 0 {
			return nil, nil, false
		}
		twin := *queue[0]
		twin.state, twin.index = r.state, r.index
		twins = append(twins, &twin)
		free[r.raw] = queue[1:]
	}
	for _, r := range companion {
		if queue := free[r.raw]; len(queue) > 0 && queue[0] == r {
			rest = append(rest, r)
			free[r.raw] = queue[1:]
		}
	}
	return twins, rest, true
}

// samePartition is whether two runs' records, twin for twin, fall into
// components alike: two records share a component in one run exactly where
// they share one in the other.
func samePartition(a, b []*record) bool {
	ab, ba := map[string]string{}, map[string]string{}
	for i := range a {
		x, y := a[i].comp, b[i].comp
		if x == "" || y == "" {
			if x != y {
				return false
			}
			continue
		}
		if v, ok := ab[x]; ok && v != y {
			return false
		}
		if v, ok := ba[y]; ok && v != x {
			return false
		}
		ab[x], ba[y] = y, x
	}
	return true
}

// unlisted is whether totals count a finding withheld or omitted.
func unlisted(totals map[string]any) bool {
	if number(totals["omitted"]) != "0" {
		return true
	}
	for _, level := range confidenceLevels {
		if number(asObject(totals["withheld"])[level]) != "0" {
			return true
		}
	}
	return false
}

// reconcileWithheld is why withheld is not what totals count at each
// confidence, empty where it is.
func reconcileWithheld(withheld []*record, totals map[string]any, run string) string {
	got := map[string]int{}
	for _, r := range withheld {
		got[fmt.Sprint(r.f["confidence"])]++
	}
	for _, level := range confidenceLevels {
		if n := number(asObject(totals["withheld"])[level]); n != strconv.Itoa(got[level]) {
			return fmt.Sprintf("%s counts %s withheld %s findings, and its possible run holds %d", run, n, level, got[level])
		}
	}
	return ""
}

// occurrences compares the findings of two inventories at one leg. lowest is
// the lowest rank the reference publishes, and hides whether it withholds or
// omits anything, both read before any pairing.
type occurrences struct {
	c             *collector
	before, after *inventory
	prefix        string
	pairs         [][2]*record
	lowest        int
	hides         bool
}

func (o *occurrences) subject(key, event string) string {
	return o.prefix + "finding " + key + " " + event
}

// compareOccurrences rows every difference between the findings of two
// sides' inventories at one leg, key by key.
func compareOccurrences(c *collector, prefix string, before, after *inventory) {
	o := &occurrences{c: c, prefix: prefix, before: before, after: after, lowest: len(confidenceLevels) + 1, hides: len(before.hidden) > 0}
	if after.contradiction != "" {
		c.add(prefix+rowContradiction, classUnresolved, "", "the head's own runs disagree: "+after.contradiction)
	}
	for _, r := range before.published {
		o.lowest = min(o.lowest, r.rank)
	}
	gb, ga := byKey(before), byKey(after)
	keys := slices.Collect(maps.Keys(gb))
	for k := range ga {
		if _, ok := gb[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		rb, ra := gb[k], ga[k]
		switch {
		case sameBucket(rb, ra):
			o.pairBucket(rb, ra)
		case len(rb) > 1 || len(ra) > 1:
			c.add(o.subject(k, "ambiguous"), classUnresolved, statedClaims(rb), statedClaims(ra))
		case len(rb) == 1 && len(ra) == 1:
			o.transition(k, rb[0], ra[0])
		case len(rb) == 1:
			if rb[0].state == statePublished {
				c.add(o.subject(k, "vanished"), classLostTrue, rb[0].claim(), absent)
			}
		case ra[0].state == statePublished:
			o.addition(k, ra[0])
		}
	}
	o.order()
}

func byKey(inv *inventory) map[string][]*record {
	out := map[string][]*record{}
	for _, r := range slices.Concat(inv.published, inv.hidden) {
		out[r.key] = append(out[r.key], r)
	}
	return out
}

// sameBucket is whether two buckets hold the same records in the same
// states, copy for copy.
func sameBucket(a, b []*record) bool {
	count := map[string]int{}
	for _, r := range a {
		count[r.state+"\x00"+r.raw+"\x00"+r.unit]++
	}
	for _, r := range b {
		count[r.state+"\x00"+r.raw+"\x00"+r.unit]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

// pairBucket keeps the published records of two equal buckets, paired in
// their reports' order, for the order check.
func (o *occurrences) pairBucket(b, a []*record) {
	published := func(list []*record) []*record {
		out := slices.DeleteFunc(slices.Clone(list), func(r *record) bool { return r.state != statePublished })
		slices.SortFunc(out, func(x, y *record) int { return x.index - y.index })
		return out
	}
	pb, pa := published(b), published(a)
	for i := range pa {
		o.pairs = append(o.pairs, [2]*record{pa[i], pb[i]})
	}
}

// transition rows the one record of a key on each side by their states.
// Records both sides hide raise no row: neither publishes them.
func (o *occurrences) transition(key string, b, a *record) {
	both := o.before.complete() && o.after.complete()
	switch {
	case b.state == statePublished && a.state == statePublished:
		o.pairs = append(o.pairs, [2]*record{a, b})
		o.compareClaims(key, b, a)
	case a.state == statePublished && b.state == stateWithheld:
		o.c.add(o.subject(key, "promoted"), classRaised, stateWithheld, a.claim())
		o.compareClaims(key, b, a)
	case a.state == statePublished && both && !a.unnamed && !b.unnamed:
		o.c.add(o.subject(key, "cap"), classChanged, stateOmitted, a.claim())
		o.compareClaims(key, b, a)
	case a.state == statePublished:
		o.c.add(o.subject(key, eventEvidence), classUnresolved, b.state, a.claim())
	case b.state != statePublished:
	case a.state == stateWithheld:
		o.c.add(o.subject(key, "demoted"), classLostTrue, b.claim(), stateWithheld)
	case both:
		o.c.add(o.subject(key, "cap"), classChanged, b.claim(), stateOmitted)
	default:
		o.c.add(o.subject(key, eventEvidence), classUnresolved, b.claim(), a.state)
	}
}

// compareClaims rows each difference between two records of one key: their
// findings member by member, their units' members, and a changed unit whose
// members no report names in full.
func (o *occurrences) compareClaims(key string, b, a *record) {
	subject := o.prefix + "finding " + key
	compareFinding(o.c, subject, b.f, a.f)
	if b.unit != a.unit {
		o.c.add(subject+" component.members", classChanged, b.unit, a.unit)
	}
	if (b.unit != a.unit || canon(b.f["component"]) != canon(a.f["component"])) && (a.unnamed || b.unnamed) {
		o.c.add(subject+" component unit", classUnresolved, "", unnamedUnit)
	}
}

// addition rows a finding the head publishes under a key the reference
// holds no record of: new only where the reference answered no leg with a
// report, or its evidence is complete and none of its records is hidden or
// ranked below this one, and where every member of its unit is named.
func (o *occurrences) addition(key string, a *record) {
	b, why := o.before, absent
	switch {
	case b.none:
	case b.noReport:
		why = noReportHere
	case !b.complete():
		why = noEvidence
	case o.hides || o.lowest < a.rank:
		why = mayBePredecessor
	}
	if why == absent && a.unnamed {
		why = unnamedUnit
	}
	if why == absent {
		o.c.add(o.subject(key, "appeared"), classNew, absent, a.claim())
		return
	}
	o.c.add(o.subject(key, "appeared"), classUnresolved, why, a.claim())
}

// order rows a change in the order of the findings both sides publish under
// one key, whatever else changed beside them.
func (o *occurrences) order() {
	slices.SortFunc(o.pairs, func(x, y [2]*record) int { return x[0].index - y[0].index })
	for i := 1; i < len(o.pairs); i++ {
		if o.pairs[i][1].index < o.pairs[i-1][1].index {
			o.c.add(o.prefix+"findings order", classChanged, "", "the findings both sides publish in another order")
			return
		}
	}
}

// statedClaims is records as [state, claim] pairs, sorted.
func statedClaims(list []*record) string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = "[" + canon(r.state) + "," + r.claim() + "]"
	}
	slices.Sort(out)
	return "[" + strings.Join(out, ",") + "]"
}

// memberName writes a member name that holds a separator of a row's subject
// as a quoted string, so no member name reads as a path of two.
func memberName(k string) string {
	if strings.ContainsAny(k, ".[] #\"") {
		return strconv.Quote(k)
	}
	return k
}
