package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A finding is about one part of one declaration: the declaration its symbol
// ref names, and the part its symbol kind and name name, since the parts of a
// declaration (a local, a store, a result) share its ref and differ in name
// and position. Two reports' findings are matched as the same claim only where
// the evidence settles it: a finding equal in every member, the same part
// reported at the same place, or the one finding of a part each side
// publishes. Anything else that could hide a raise or a publication is
// unresolved, and no ledger line clears it.
//
// A report lists only what it publishes and counts what its minimum withheld
// and its cap omitted (totals.withheld, totals.omitted). Each side's runs of
// one target at the three legs hold the same findings record for record, so
// what a side withheld at the defaults leg is what its possible run lists and
// the defaults run does not, and what its cap omitted at the cap1 leg is what
// its defaults run lists and the cap1 run does not: its inventory, each
// finding published, withheld or omitted.

// The legs whose runs are another leg's publication evidence.
const (
	legDefaults = "defaults"
	legPossible = "possible"
	legCap1     = "cap1"
)

// reportExits are the exits of a run that wrote its report: the contract's
// 0 and 1, and the dev set's pending 4.
var reportExits = []string{"0", "1", "4"}

// The states of a finding in a side's inventory at one leg.
const (
	statePublished = "published"
	stateWithheld  = "withheld"
	stateOmitted   = "omitted"
	// stateUnknown is a finding of the possible run of a side that wrote no
	// report at the compared leg: it may have published it there.
	stateUnknown = "unknown"
)

// codeDependency is the code of a finding about a dependency, which names the
// component of the code holding it and is no member of it.
const codeDependency = "DS1701"

// record is one finding of one run, read once.
type record struct {
	// f is the finding with its component's identifier, which each build
	// numbers its own way, written as the component's members.
	f map[string]any
	// raw is the finding without its component's identifier, as compact
	// JSON: the form that is equal across a side's runs at its three legs.
	raw string
	// part is the declaration and part the finding is about: language, ref,
	// symbol kind and name; for a finding with no ref, also its code and
	// position.
	part []any
	// anchor is the part, the code and the position; site is the language,
	// code and position; file is the language and path.
	anchor, site, file string
	// name is the finding in a row's subject, after "finding ".
	name       string
	projection string
	rank       int
	state      string
	index      int
}

// newRecords reads the findings of one report as records in state.
func newRecords(report map[string]any, state string) []*record {
	members := memberLists(report)
	list := objects(report["findings"])
	out := make([]*record, 0, len(list))
	for i, finding := range list {
		f := cloneObject(finding)
		comp := asObject(f["component"])
		id := ""
		if comp != nil {
			id = fmt.Sprint(comp["id"])
			delete(comp, "id")
		}
		r := &record{f: f, raw: canon(f), state: state, index: i}
		if comp != nil {
			comp["members"] = members[id]
		}
		sym, pos := asObject(f["symbol"]), asObject(f["position"])
		at := []any{f["code"], field(pos, "path"), field(pos, "line"), field(pos, "column")}
		r.part = []any{f["language"], field(sym, "ref"), field(sym, "kind"), field(sym, "name")}
		if ref, ok := field(sym, "ref").(string); !ok || ref == "" {
			r.part = append(r.part, at...)
		}
		r.anchor = canon(append(slices.Clone(r.part), at...))
		r.site = canon(append([]any{f["language"]}, at...))
		r.file = canon([]any{f["language"], field(pos, "path")})
		r.name = canon(append([]any{f["language"], field(sym, "ref"), field(sym, "kind"), field(sym, "name")}, at...))
		r.projection = projection(f)
		r.rank = rankOf(f)
		out = append(out, r)
	}
	return out
}

// memberLists is each component's members as [ref, name] pairs, sorted:
// those the report's component listing names where it lists components, and
// otherwise the subjects of the report's findings naming the component, a
// dependency finding left out, since it is no member of the component it
// names.
func memberLists(report map[string]any) map[string][]any {
	sets := map[string]map[string]bool{}
	add := func(id string, ref, name any) {
		if sets[id] == nil {
			sets[id] = map[string]bool{}
		}
		sets[id][canon([]any{ref, name})] = true
	}
	if has(report, "components") {
		for _, entry := range objects(report["components"]) {
			for _, m := range objects(entry["members"]) {
				add(fmt.Sprint(entry["id"]), m["ref"], m["name"])
			}
		}
	} else {
		for _, f := range objects(report["findings"]) {
			comp := asObject(f["component"])
			if comp == nil || f["code"] == codeDependency {
				continue
			}
			sym := asObject(f["symbol"])
			add(fmt.Sprint(comp["id"]), field(sym, "ref"), field(sym, "name"))
		}
	}
	out := make(map[string][]any, len(sets))
	for id, set := range sets {
		list := make([]any, 0, len(set))
		for _, key := range slices.Sorted(maps.Keys(set)) {
			v, _ := decodeValue([]byte(key))
			list = append(list, v)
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

// projection is what a reader of a finding compares first: its language,
// code, path, line, column, confidence, severity, fixability, and its
// component's root and size.
func projection(f map[string]any) string {
	pos, comp := asObject(f["position"]), asObject(f["component"])
	return canon([]any{
		f["language"], f["code"], field(pos, "path"), field(pos, "line"), field(pos, "column"), f["confidence"],
		f["severity"], f["fixability"], field(comp, "root"), field(comp, "symbol_count"),
	})
}

// rankOf is a finding's confidence rank, a value the contract does not name
// ranking above every other, so it can never pass as lowered.
func rankOf(f map[string]any) int {
	if r := confidenceRank(f["confidence"]); r > 0 {
		return r
	}
	return 4
}

// evidence is what one side's other runs of a target say about its run at
// leg: the reports of its possible run (floor) and, at the cap1 leg, of its
// defaults run (uncapped). refused is set where the side wrote no report at
// leg, and incomplete where its runs cannot tell what it withheld or omitted.
type evidence struct {
	leg             string
	floor, uncapped map[string]any
	refused         bool
	incomplete      string
}

// readEvidence reads the publication evidence of side name at leg for
// target, where s is that side's run at leg.
func readEvidence(out, leg, target, name string, s *side) (*evidence, error) {
	e := &evidence{leg: leg, refused: s.report == nil}
	if leg == legPossible {
		return e, nil
	}
	dir := filepath.Join(out, leg, filepath.FromSlash(target))
	floor, absent, why, err := readCompanion(out, legPossible, target, name, dir, true)
	if err != nil {
		return nil, err
	}
	if e.refused {
		// A side that answered no leg holds nothing: the head's findings are
		// new against it.
		if !absent {
			e.floor, e.incomplete = floor, why
		}
		return e, nil
	}
	e.floor, e.incomplete = floor, why
	if e.incomplete == "" && leg == legCap1 {
		e.uncapped, _, e.incomplete, err = readCompanion(out, legDefaults, target, name, dir, false)
	}
	return e, err
}

// readCompanion reads side name's run at leg as evidence for its run in dir:
// its report, normalized; absent where it wrote none; why where it cannot
// serve: it ended without its report's exit, was read from another build or
// target than the run it stands for, omitted findings, or, as the floor,
// withheld any.
func readCompanion(out, leg, target, name, dir string, floor bool) (report map[string]any, absent bool, why string, err error) {
	at := filepath.Join(out, leg, filepath.FromSlash(target))
	s, ok, err := readSide(at, name)
	switch {
	case err != nil:
		return nil, false, "", err
	case !ok:
		return nil, true, "no " + leg + " run of " + name, nil
	case s.reportErr != nil:
		return nil, false, "the " + leg + " run of " + name + " wrote a malformed report: " + s.reportErr.Error(), nil
	case s.report == nil:
		return nil, true, "the " + leg + " run of " + name + " wrote no report", nil
	case !slices.Contains(reportExits, s.exit):
		return nil, false, "the " + leg + " run of " + name + " exited " + s.exit, nil
	}
	if same, err := sameRun(filepath.Join(dir, name+".identity"), filepath.Join(at, name+".identity")); err != nil || !same {
		return nil, false, "the " + leg + " run of " + name + " records another build or target", err
	}
	report = normalizeReport(s.report)
	totals := asObject(report["totals"])
	if n := number(totals["omitted"]); n != "0" {
		return nil, false, "the " + leg + " run of " + name + " omitted " + n + " findings", nil
	}
	if floor {
		for _, level := range confidenceLevels {
			if n := number(field(asObject(totals["withheld"]), level)); n != "0" {
				return nil, false, "the " + leg + " run of " + name + " withheld " + n + " " + level + " findings", nil
			}
		}
	}
	return report, false, "", nil
}

// confidenceLevels are the confidences totals.withheld counts.
var confidenceLevels = []string{"certain", "probable", confidencePossible}

// sameRun is whether two identity records name the same build and target:
// equal but for the leg, the central file and the repository configuration
// the leg sets. Records that are both absent say nothing either way.
func sameRun(a, b string) (bool, error) {
	read := func(name string) ([]string, bool, error) {
		data, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		var lines []string
		for line := range strings.SplitSeq(string(data), "\n") {
			if !strings.HasPrefix(line, "leg ") && !strings.HasPrefix(line, "central ") && !strings.HasPrefix(line, "config ") {
				lines = append(lines, line)
			}
		}
		return lines, true, nil
	}
	la, hasA, err := read(a)
	if err != nil {
		return false, err
	}
	lb, hasB, err := read(b)
	if err != nil {
		return false, err
	}
	return hasA == hasB && slices.Equal(la, lb), nil
}

func number(v any) string { return fmt.Sprint(v) }

// inventory is one side's findings at one leg: those it published, in its
// report's order, and those it withheld or omitted; incomplete is why the
// latter cannot be told, empty where they can.
type inventory struct {
	published, hidden []*record
	incomplete        string
}

// inventoryOf is the inventory of report, nil where the side wrote none,
// read with its evidence.
func inventoryOf(report map[string]any, ev *evidence) *inventory {
	inv := &inventory{}
	if report != nil {
		inv.published = newRecords(report, statePublished)
	}
	switch {
	case ev == nil:
	case ev.incomplete != "":
		inv.incomplete = ev.incomplete
	case ev.refused:
		if ev.floor != nil {
			inv.hidden = newRecords(ev.floor, stateUnknown)
		}
	case ev.leg == legPossible:
		if unlisted(asObject(report["totals"])) {
			inv.incomplete = "the run withheld or omitted findings no run lists"
		}
	default:
		inv.hidden, inv.incomplete = hiddenOf(report, inv.published, ev)
	}
	return inv
}

// unlisted is whether totals count a finding withheld or omitted.
func unlisted(totals map[string]any) bool {
	if number(totals["omitted"]) != "0" {
		return true
	}
	for _, level := range confidenceLevels {
		if number(field(asObject(totals["withheld"]), level)) != "0" {
			return true
		}
	}
	return false
}

// hiddenOf is what the run of report withheld and omitted, read from its
// side's other runs and held to the run's own counts.
func hiddenOf(report map[string]any, published []*record, ev *evidence) ([]*record, string) {
	totals := asObject(report["totals"])
	if ev.leg != legCap1 {
		if n := number(totals["omitted"]); n != "0" {
			return nil, "the run omitted " + n + " findings no run lists"
		}
		withheld, ok := rest(newRecords(ev.floor, stateWithheld), published)
		if !ok {
			return nil, "the possible run does not hold every finding this run published"
		}
		return withheld, reconcileWithheld(withheld, totals, "this run")
	}
	uncapped := newRecords(ev.uncapped, stateOmitted)
	omitted, ok := rest(uncapped, published)
	switch {
	case !ok:
		return nil, "the defaults run does not hold every finding this run published"
	case number(totals["omitted"]) != strconv.Itoa(len(omitted)):
		return nil, fmt.Sprintf("this run counts %s omitted findings, and its defaults run holds %d more", number(totals["omitted"]), len(omitted))
	case canon(field(asObject(ev.uncapped["totals"]), "withheld")) != canon(totals["withheld"]):
		return nil, "this run and its defaults run count other withheld findings"
	}
	withheld, ok := rest(newRecords(ev.floor, stateWithheld), uncapped)
	if !ok {
		return nil, "the possible run does not hold every finding the defaults run published"
	}
	if why := reconcileWithheld(withheld, asObject(ev.uncapped["totals"]), "the defaults run"); why != "" {
		return nil, why
	}
	return append(omitted, withheld...), ""
}

// rest is the records of companion that published does not hold, record for
// record; ok is false where published holds a record companion lacks.
func rest(companion, published []*record) (out []*record, ok bool) {
	want := map[string]int{}
	for _, r := range published {
		want[r.raw]++
	}
	for _, r := range companion {
		if want[r.raw] > 0 {
			want[r.raw]--
			continue
		}
		out = append(out, r)
	}
	for _, n := range want {
		if n > 0 {
			return nil, false
		}
	}
	return out, true
}

// reconcileWithheld is why withheld is not what totals count at each
// confidence, empty where it is.
func reconcileWithheld(withheld []*record, totals map[string]any, run string) string {
	got := map[string]int{}
	for _, r := range withheld {
		got[fmt.Sprint(r.f["confidence"])]++
	}
	for _, level := range confidenceLevels {
		if n := number(field(asObject(totals["withheld"]), level)); n != strconv.Itoa(got[level]) {
			return fmt.Sprintf("%s counts %s withheld %s findings, and its possible run holds %d more", run, n, level, got[level])
		}
		delete(got, level)
	}
	if len(got) > 0 {
		return run + " withholds findings of a confidence the contract does not name"
	}
	return ""
}

// occurrences compares the findings of two inventories at one leg.
type occurrences struct {
	c             *collector
	prefix        string
	before, after *inventory
	pairs         [][2]*record
}

func (o *occurrences) subject(r *record) string { return o.prefix + "finding " + r.name }

// group names the findings of one part no pairing settles.
func (o *occurrences) group(r *record) string {
	if len(r.part) > 4 {
		return o.subject(r)
	}
	return o.prefix + "finding " + canon(append(slices.Clone(r.part), nil, nil, nil, nil))
}

// compareOccurrences rows every difference between the findings of two
// sides' inventories at one leg.
func compareOccurrences(c *collector, prefix string, before, after *inventory) {
	o := &occurrences{c: c, prefix: prefix, before: before, after: after}
	// Equal records are the same claim.
	pairs, ua, ub := match(after.published, before.published, rawOf, false)
	for _, p := range pairs {
		o.same(p[0], p[1])
	}
	pairs, ua, hb := match(ua, before.hidden, rawOf, false)
	for _, p := range pairs {
		o.published(p[0], p[1], false)
	}
	pairs, ub, ha := match(ub, after.hidden, rawOf, false)
	for _, p := range pairs {
		o.unpublished(p[0], p[1])
	}
	// The same part reported at the same place.
	pairs, ua, rest := match(ua, append(slices.Clone(ub), hb...), anchorOf, true)
	for _, p := range pairs {
		o.paired(p[0], p[1])
	}
	ub, hb = byState(rest)
	pairs, ub, _ = match(ub, ha, anchorOf, true)
	for _, p := range pairs {
		o.unpublished(p[0], p[1])
	}
	appear, lost := o.parts(ua, ub, hb)
	o.elsewhere(appear, lost)
	o.order()
}

func rawOf(r *record) string    { return r.raw }
func anchorOf(r *record) string { return r.anchor }
func siteOf(r *record) string   { return r.site }

// byState splits records into the published and the rest.
func byState(list []*record) (published, hidden []*record) {
	for _, r := range list {
		if r.state == statePublished {
			published = append(published, r)
		} else {
			hidden = append(hidden, r)
		}
	}
	return published, hidden
}

// match pairs each record of left with a record of right of the same key, in
// order; where unique is set, only a key exactly one record of each holds.
func match(left, right []*record, key func(*record) string, unique bool) (pairs [][2]*record, restLeft, restRight []*record) {
	byKey := map[string][]*record{}
	for _, r := range right {
		byKey[key(r)] = append(byKey[key(r)], r)
	}
	leftCount := map[string]int{}
	if unique {
		for _, l := range left {
			leftCount[key(l)]++
		}
	}
	used := map[*record]bool{}
	for _, l := range left {
		k := key(l)
		candidates := byKey[k]
		if len(candidates) == 0 || unique && (leftCount[k] != 1 || len(candidates) != 1) {
			restLeft = append(restLeft, l)
			continue
		}
		pairs = append(pairs, [2]*record{l, candidates[0]})
		used[candidates[0]] = true
		byKey[k] = candidates[1:]
	}
	for _, r := range right {
		if !used[r] {
			restRight = append(restRight, r)
		}
	}
	return pairs, restLeft, restRight
}

// same rows two equal findings whose components' members differ: the
// members are read from each report, which the findings leave out.
func (o *occurrences) same(a, b *record) {
	o.pairs = append(o.pairs, [2]*record{a, b})
	if canon(a.f["component"]) != canon(b.f["component"]) {
		diffValue(o.c, o.subject(a)+" component", classChanged, b.f["component"], a.f["component"], true, true)
	}
}

// paired rows a finding the head published against the reference's finding
// of the same identity: compared member by member where the reference
// published it too, and otherwise read as the publication it is.
func (o *occurrences) paired(a, b *record) {
	if b.state == statePublished {
		o.pairs = append(o.pairs, [2]*record{a, b})
		compareFinding(o.c, o.subject(a), b.f, a.f)
		return
	}
	o.published(a, b, true)
}

// published rows a finding the head published that the reference withheld,
// omitted, or may have published at a leg it wrote no report for; where the
// two differ, their members are compared as well, their components aside,
// which each leg's run counts its own way.
func (o *occurrences) published(a, b *record, differs bool) {
	subject := o.subject(a)
	switch b.state {
	case stateWithheld:
		o.c.add(subject+" promoted", classRaised, stateWithheld, a.projection)
	case stateOmitted:
		o.c.add(subject+" cap", classChanged, stateOmitted, a.projection)
	default:
		o.c.add(subject+" appeared", classUnresolved, "the reference wrote no report at this leg, and its possible run holds this finding", a.projection)
	}
	if differs {
		compareFinding(o.c, subject, withoutComponent(b.f), withoutComponent(a.f))
	}
}

// unpublished rows a finding the reference published that the head withheld
// or omitted.
func (o *occurrences) unpublished(b, a *record) {
	if a.state == stateOmitted {
		o.c.add(o.subject(b)+" cap", classChanged, b.projection, stateOmitted)
		return
	}
	o.c.add(o.subject(b)+" demoted", classLostTrue, b.projection, stateWithheld)
}

func withoutComponent(f map[string]any) map[string]any {
	out := maps.Clone(f)
	delete(out, "component")
	return out
}

// parts rows the findings left of each part both sides report: one finding
// of a part on each side, published or not, is that part; more, where some reading of them
// raises a confidence or publishes what the reference did not, are
// unresolved; otherwise they are paired as their places allow, and a finding
// the reference publishes more of is lost. It returns the findings of a part
// only the head reports, and the reference's findings of a part the head does
// not report.
func (o *occurrences) parts(ua, ub, hb []*record) (appear, lost []*record) {
	group := func(list []*record) map[string][]*record {
		out := map[string][]*record{}
		for _, r := range list {
			out[canon(r.part)] = append(out[canon(r.part)], r)
		}
		return out
	}
	ga, gb, gh := group(ua), group(ub), group(hb)
	keys := map[string]bool{}
	for _, g := range []map[string][]*record{ga, gb, gh} {
		for k := range g {
			keys[k] = true
		}
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		a, b, h := ga[k], gb[k], gh[k]
		switch {
		case len(a) == 0:
			lost = append(append(lost, b...), h...)
		case len(b) == 0 && len(h) == 0:
			appear = append(appear, a...)
		case len(a) == 1 && len(b)+len(h) == 1:
			o.paired(a[0], slices.Concat(b, h)[0])
		case o.before.incomplete != "" || len(h) > 0 || len(a) > len(b) || maxRank(a) > minRank(b):
			o.c.add(o.group(a[0])+" ambiguous", classUnresolved, projections(append(slices.Clone(b), h...)), projections(a))
		default:
			o.loose(a, b)
		}
	}
	return appear, lost
}

// loose pairs the findings of one part where no reading of them raises a
// confidence or publishes more: by path, then code, then position, then what
// a reader compares first. A remainder is one row, lost where some reading of
// it lowers a confidence or drops a finding, and a finding of the reference
// no head finding is left for is lost.
func (o *occurrences) loose(a, b []*record) {
	for _, key := range []func(*record) string{
		func(r *record) string { return canon(field(asObject(r.f["position"]), "path")) },
		func(r *record) string { return canon([]any{field(asObject(r.f["position"]), "path"), r.f["code"]}) },
		siteOf,
		func(r *record) string { return r.projection },
	} {
		var pairs [][2]*record
		pairs, a, b = match(a, b, key, true)
		for _, p := range pairs {
			compareFinding(o.c, o.subject(p[0]), p[1].f, p[0].f)
		}
	}
	switch {
	case len(a) == 1 && len(b) == 1:
		compareFinding(o.c, o.subject(a[0]), b[0].f, a[0].f)
	case len(a) > 0:
		class := classChanged
		if len(b) > len(a) || maxRank(b) > minRank(a) {
			class = classLostTrue
		}
		o.c.add(o.group(a[0])+" ambiguous", class, projections(b), projections(a))
	default:
		for _, r := range b {
			o.c.add(o.subject(r)+" vanished", classLostTrue, r.projection, absent)
		}
	}
}

// elsewhere rows the findings of a part only one side reports. One the head
// reports where the reference reported another part, at the same place, is
// that finding under another identity. Otherwise one the head reports is new,
// unless the reference's evidence cannot tell, or the reference reported a
// finding in the same file this one may be under another identity at a lower
// confidence, or withheld or omitted one there: then it is unresolved.
func (o *occurrences) elsewhere(appear, lost []*record) {
	pairs, appear, lost := match(appear, lost, siteOf, true)
	for _, p := range pairs {
		o.paired(p[0], p[1])
	}
	for _, a := range appear {
		subject := o.subject(a)
		at := slices.IndexFunc(lost, func(l *record) bool {
			return l.file == a.file && (l.state != statePublished || l.rank < a.rank)
		})
		switch {
		case o.before.incomplete != "":
			o.c.add(subject+" appeared", classUnresolved, "no publication evidence: "+o.before.incomplete, a.projection)
		case at >= 0:
			o.c.add(subject+" appeared", classUnresolved, "may be "+lost[at].state+" "+lost[at].name+" under another identity", a.projection)
		default:
			o.c.add(subject+" appeared", classNew, absent, a.projection)
		}
	}
	for _, r := range lost {
		if r.state == statePublished {
			o.c.add(o.subject(r)+" vanished", classLostTrue, r.projection, absent)
		}
	}
}

// order rows a change in the order of the findings both sides publish that
// identity pairs, whatever else changed beside them.
func (o *occurrences) order() {
	slices.SortFunc(o.pairs, func(x, y [2]*record) int { return x[0].index - y[0].index })
	for i := 1; i < len(o.pairs); i++ {
		if o.pairs[i][1].index < o.pairs[i-1][1].index {
			o.c.add(o.prefix+"findings order", classChanged, "", "the findings both sides publish in another order")
			return
		}
	}
}

// projections is records as their projections, sorted, a record the side did
// not publish marked with its state.
func projections(list []*record) string {
	out := make([]string, len(list))
	for i, r := range list {
		out[i] = r.projection
		if r.state != statePublished {
			out[i] = canon(r.state) + ":" + r.projection
		}
	}
	slices.Sort(out)
	return "[" + strings.Join(out, ",") + "]"
}

func maxRank(list []*record) int {
	m := 0
	for _, r := range list {
		m = max(m, r.rank)
	}
	return m
}

func minRank(list []*record) int {
	m := 0
	for i, r := range list {
		if i == 0 || r.rank < m {
			m = r.rank
		}
	}
	return m
}

// memberName writes a member name that holds a separator of a row's subject
// as a quoted string, so no member name reads as a path of two.
func memberName(k string) string {
	if strings.ContainsAny(k, ".[] #\"") {
		return strconv.Quote(k)
	}
	return k
}
