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
// shared by the records of one component; listed is whether the run's
// listing names them.
type record struct {
	f       map[string]any
	unit    *unitList
	raw     string
	comp    string
	key     string
	state   string
	rank    int
	index   int
	unnamed bool
	listed  bool
}

// claim is the finding with its component's members, as canonical JSON.
func (r *record) claim() string {
	comp := asObject(r.f["component"])
	if comp == nil {
		return canon(r.f)
	}
	f, withMembers := maps.Clone(r.f), maps.Clone(comp)
	withMembers["members"] = r.unit.members
	f["component"] = withMembers
	return canon(f)
}

// unitList is one member list, canonical, shared by every record whose
// component names those members in any report of one comparison.
type unitList struct {
	text    string
	members []any
	names   map[string]bool
}

// unitLists interns the member lists of one comparison by their text.
type unitLists map[string]*unitList

// of is the unit of members, made once per distinct list.
func (u unitLists) of(members []any) *unitList {
	text := canon(members)
	if known := u[text]; known != nil {
		return known
	}
	made := &unitList{text: text, members: members, names: make(map[string]bool, len(members))}
	for _, m := range members {
		made.names[canon(m)] = true
	}
	u[text] = made
	return made
}

// unitText is a record's unit as a row writes it.
func (r *record) unitText() string {
	if r.unit == nil {
		return absent
	}
	return r.unit.text
}

// newRecords reads the findings of one report as records in state.
func newRecords(report map[string]any, state string, u unitLists) []*record {
	members := memberLists(report)
	byID := make(map[string]*unitList, len(members))
	for id, list := range members {
		byID[id] = u.of(list)
	}
	list, listed := objects(report["findings"]), has(report, "components")
	out := make([]*record, 0, len(list))
	for i, finding := range list {
		r := &record{f: maps.Clone(finding), state: state, index: i, rank: confidenceRank(finding["confidence"]), listed: listed}
		if comp := asObject(finding["component"]); comp != nil {
			r.comp = fmt.Sprint(comp["id"])
			short := maps.Clone(comp)
			delete(short, "id")
			r.f["component"] = short
			r.unit = byID[r.comp]
			if r.unit == nil {
				r.unit = u.of([]any{})
			}
			n, _ := strconv.Atoi(number(comp["symbol_count"]))
			r.unnamed = n > len(r.unit.members)
		}
		r.raw = canon(r.f)
		sym, pos := asObject(r.f["symbol"]), asObject(r.f["position"])
		r.key = canon([]any{r.f["language"], field(sym, "ref"), field(sym, "kind"), field(sym, "name"), r.f["code"], field(pos, "path"), field(pos, "line"), field(pos, "column")})
		out = append(out, r)
	}
	return out
}

// memberLists is each component's members as positioned symbols (ref, name,
// position): those the report's listing names, in its order, where it lists
// components, else the subjects of its findings naming the component,
// sorted, a dependency finding left out, since it is no member of what it
// names.
func memberLists(report map[string]any) map[string][]any {
	if has(report, "components") {
		out := map[string][]any{}
		for _, entry := range objects(report["components"]) {
			members, _ := entry["members"].([]any)
			out[fmt.Sprint(entry["id"])] = members
		}
		return out
	}
	sets := map[string]map[string]any{}
	for _, f := range objects(report["findings"]) {
		comp := asObject(f["component"])
		if comp == nil || f["code"] == codeDependency {
			continue
		}
		id, sym := fmt.Sprint(comp["id"]), asObject(f["symbol"])
		if sets[id] == nil {
			sets[id] = map[string]any{}
		}
		member := map[string]any{"ref": field(sym, "ref"), "name": field(sym, "name"), "position": f["position"]}
		sets[id][canon(member)] = member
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
var confidenceLevels = []string{confidenceCertain, confidenceProbable, confidencePossible}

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
	units                  unitLists
}

func (inv *inventory) complete() bool { return inv.missing == "" && inv.contradiction == "" }

// inventoryOf is the inventory of report, read with its evidence, its units
// interned in u.
func inventoryOf(report map[string]any, ev *evidence, u unitLists) *inventory {
	if ev.noReport {
		return &inventory{missing: noReportHere, noReport: true, none: ev.none, units: u}
	}
	inv := &inventory{published: newRecords(report, statePublished, u), units: u}
	totals := asObject(report["totals"])
	if inv.contradiction = listsAlike(report, ev); inv.contradiction != "" {
		return inv
	}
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

// listsAlike is why a companion run of report lists components where report
// does not, or the reverse: the runs of a side differ only in the leg's
// setting, so where one lists its units and another not, they disagree on
// what a finding advertises.
func listsAlike(report map[string]any, ev *evidence) string {
	for _, c := range []struct {
		report map[string]any
		leg    string
	}{{ev.floor, legPossible}, {ev.uncapped, legDefaults}} {
		switch {
		case c.report == nil || has(c.report, "components") == has(report, "components"):
		case has(report, "components"):
			return "the " + c.leg + " run lists no components, and this run lists them"
		default:
			return "the " + c.leg + " run lists components, and this run lists none"
		}
	}
	return ""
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
			twins, rest, why := split(newRecords(ev.floor, stateWithheld, inv.units), inv.published, "this run")
			if why == "" {
				why = coverCounts(rest, totals)
			}
			if why != "" {
				inv.contradiction = "the possible run " + why
				return
			}
			inv.published = twins
		}
		return
	}
	uncapped := newRecords(ev.uncapped, stateOmitted, inv.units)
	twins, omitted, why := split(uncapped, inv.published, "this run")
	switch {
	case why != "":
		inv.contradiction = "the defaults run " + why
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
	twins, withheld, why := split(newRecords(floor, stateWithheld, inv.units), shown, run)
	switch {
	case why != "":
		inv.contradiction = "the possible run " + why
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

// byUnit is each finding's units among records, in the order they come, and
// each unit's records of it.
func byUnit(records []*record) (units map[string][]*unitList, queues map[string]map[*unitList][]*record) {
	units = map[string][]*unitList{}
	queues = map[string]map[*unitList][]*record{}
	for _, c := range records {
		q := queues[c.raw]
		if q == nil {
			q = map[*unitList][]*record{}
			queues[c.raw] = q
		}
		if _, seen := q[c.unit]; !seen {
			units[c.raw] = append(units[c.raw], c.unit)
		}
		q[c.unit] = append(q[c.unit], c)
	}
	return units, queues
}

// split is the twin in companion of each record of list, in list's state and
// place: the next unused record of the same finding in the one unit among
// companion's records of that finding that fits it (see fits), whatever the
// order of either list. rest is companion's records left over; why names the
// finding no twin stands for and how the runs disagree on it.
func split(companion, list []*record, run string) (twins, rest []*record, why string) {
	units, queues := byUnit(companion)
	taken := map[*record]bool{}
	held := map[[2]*unitList]bool{}
	for _, r := range list {
		var fit []*unitList
		for _, u := range units[r.raw] {
			if fits(held, u, r) {
				fit = append(fit, u)
			}
		}
		if len(fit) > 1 {
			return nil, nil, "holds the finding " + r.key + " in two units that could each be the one " + run + " publishes"
		}
		if len(fit) == 0 || len(queues[r.raw][fit[0]]) == 0 {
			return nil, nil, "does not hold the finding " + r.key + " " + run + " publishes with the members it names"
		}
		q := queues[r.raw]
		twin := q[fit[0]][0]
		q[fit[0]] = q[fit[0]][1:]
		taken[twin] = true
		copied := *twin
		copied.state, copied.index = r.state, r.index
		twins = append(twins, &copied)
	}
	for _, r := range companion {
		if !taken[r] {
			rest = append(rest, r)
		}
	}
	return twins, rest, ""
}

// fits is whether unit u can be record r's: the unit itself where r's run
// lists its members, since the listing is the deletion r advertises, and a
// unit naming every member r's findings name where it lists none.
func fits(held map[[2]*unitList]bool, u *unitList, r *record) bool {
	if r.listed {
		return u == r.unit
	}
	return holds(held, u, r.unit)
}

// holds is whether unit a names every member of unit b, memoized in held.
func holds(held map[[2]*unitList]bool, a, b *unitList) bool {
	if a == b || b == nil {
		return a == b
	}
	if a == nil {
		return false
	}
	pair := [2]*unitList{a, b}
	if v, ok := held[pair]; ok {
		return v
	}
	v := true
	for name := range b.names {
		if !a.names[name] {
			v = false
			break
		}
	}
	held[pair] = v
	return v
}

// coverCounts is why a floor run's records beside the one a cap1 run
// publishes are not the findings it omits and withholds: as many in all, and
// at each confidence at least as many as it withholds.
func coverCounts(rest []*record, totals map[string]any) string {
	got, want := map[string]int{}, 0
	for _, r := range rest {
		got[fmt.Sprint(r.f["confidence"])]++
	}
	n, _ := strconv.Atoi(number(totals["omitted"]))
	want += n
	for _, level := range confidenceLevels {
		w, _ := strconv.Atoi(number(asObject(totals["withheld"])[level]))
		if got[level] < w {
			return fmt.Sprintf("holds %d %s findings, and this run withholds %d", got[level], level, w)
		}
		want += w
	}
	if len(rest) != want {
		return fmt.Sprintf("holds %d findings beside the one this run publishes, and this run omits and withholds %d", len(rest), want)
	}
	return ""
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

// stated is a record's state and claim, as buckets compare them.
type stated struct {
	state, raw string
	unit       *unitList
}

func (r *record) stated() stated { return stated{r.state, r.raw, r.unit} }

// sameBucket is whether two buckets hold the same records in the same
// states, copy for copy.
func sameBucket(a, b []*record) bool {
	count := map[stated]int{}
	for _, r := range a {
		count[r.stated()]++
	}
	for _, r := range b {
		count[r.stated()]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

// pairBucket keeps the published records of two equal buckets for the order
// check, each paired with a copy of its own claim, in their reports' order.
func (o *occurrences) pairBucket(b, a []*record) {
	published := func(list []*record) []*record {
		out := slices.DeleteFunc(slices.Clone(list), func(r *record) bool { return r.state != statePublished })
		slices.SortFunc(out, func(x, y *record) int { return x.index - y.index })
		return out
	}
	copies := map[stated][]*record{}
	for _, r := range published(b) {
		copies[r.stated()] = append(copies[r.stated()], r)
	}
	for _, r := range published(a) {
		k := r.stated()
		o.pairs = append(o.pairs, [2]*record{r, copies[k][0]})
		copies[k] = copies[k][1:]
	}
}

// transition rows the one record of a key on each side by their states.
// Records both sides hide raise no row: neither publishes them.
func (o *occurrences) transition(key string, b, a *record) {
	both := o.before.complete() && o.after.complete()
	switch {
	case b.state == statePublished && a.state == statePublished:
		o.pairs = append(o.pairs, [2]*record{a, b})
		o.compareClaims(key, b, a, false)
	case a.state == statePublished && b.state == stateWithheld:
		o.c.add(o.subject(key, "promoted"), classRaised, stateWithheld, a.claim())
		o.compareClaims(key, b, a, false)
	case a.state == statePublished && both:
		o.c.add(o.subject(key, "cap"), classChanged, stateOmitted, a.claim())
		o.compareClaims(key, b, a, true)
	case a.state == statePublished:
		o.c.add(o.subject(key, eventEvidence), classUnresolved, b.state, a.claim())
	case b.state != statePublished:
	case a.state == stateWithheld:
		o.c.add(o.subject(key, "demoted"), classLostTrue, b.claim(), stateWithheld)
	case both:
		o.c.add(o.subject(key, "cap"), classChanged, b.claim(), stateOmitted)
		o.unitRow(key, b, a, true)
	default:
		o.c.add(o.subject(key, eventEvidence), classUnresolved, b.claim(), a.state)
	}
}

// compareClaims rows each difference between two records of one key: their
// findings member by member, their units' members, and a unit whose members
// no report names in full where it changed or where moved says the row's
// deletion rests on it.
func (o *occurrences) compareClaims(key string, b, a *record, moved bool) {
	subject := o.prefix + "finding " + key
	compareFinding(o.c, subject, b.f, a.f)
	if b.unit != a.unit {
		o.c.add(subject+" component.members", classChanged, b.unitText(), a.unitText())
	}
	o.unitRow(key, b, a, moved || b.unit != a.unit || canon(b.f["component"]) != canon(a.f["component"]))
}

// unitRow rows, where it applies, a unit of either record whose members no
// report names in full.
func (o *occurrences) unitRow(key string, b, a *record, applies bool) {
	if applies && (a.unnamed || b.unnamed) {
		o.c.add(o.prefix+"finding "+key+" component unit", classUnresolved, "", unnamedUnit)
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
