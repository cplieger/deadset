package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// The classes a row takes. Every class but identical blocks
// unless an acceptance or an expectation names the row.
const (
	classNew      = "new"
	classRaised   = "raised"
	classLostTrue = "lost-true"
	classChanged  = "changed"
	classStale    = "stale"
	classNote     = "note"
	classMissing  = "missing"
	classCrash    = "crash"
	classHang     = "hang"
	classRefused  = "refused"
)

// absent is a row's before or after state where that side has no such value.
const absent = "<absent>"

// A hang is a run over three times the other side's wall time (and longer by
// more than the noise floor), or over 20 minutes where the other side finished
// within them: on a loaded host the reference run itself can pass 20 minutes.
const (
	hangSeconds  = 20 * 60
	hangFactor   = 3
	hangFloorSec = 10
)

// bothAnsweredAlike is the subject of a corpus fixture both sides answered
// with no report and the same exit and class.
const bothAnsweredAlike = "expect"

// row is one difference between two sides of one leg and target.
type row struct {
	Leg, Target, Subject, Class, Before, After, Rule, Status string
}

// side is what one side wrote for one leg and target.
type side struct {
	reportErr error
	sarifErr  error
	report    map[string]any
	sarif     any
	// analyzers are each analyzer's own report by its name, which a corpus
	// run keeps beside the published one.
	analyzers map[string]map[string]any
	exit      string
	stepExit  string
	class     string
	text      []byte
	seconds   float64
	hasText   bool
	hasTime   bool
}

// readSide reads the outputs side name wrote in dir; ok is false where the
// side left no exit record, so it did not run there at all.
func readSide(dir, name string) (*side, bool, error) {
	exit, err := os.ReadFile(filepath.Join(dir, name+".exit"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	s := &side{exit: strings.TrimSpace(string(exit))}
	if data, err := os.ReadFile(filepath.Join(dir, name+".json")); err == nil {
		s.report, s.reportErr = decodeObject(data)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	if data, err := os.ReadFile(filepath.Join(dir, name+".sarif")); err == nil {
		s.sarif, s.sarifErr = decodeValue(data)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	if data, err := os.ReadFile(filepath.Join(dir, name+".text")); err == nil {
		s.text, s.hasText = data, true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	if err := readExtras(s, dir, name); err != nil {
		return nil, false, err
	}
	if data, err := os.ReadFile(filepath.Join(dir, name+".time")); err == nil {
		s.seconds, err = strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
		if err != nil {
			return nil, false, fmt.Errorf("%s: %w", filepath.Join(dir, name+".time"), err)
		}
		s.hasTime = true
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, false, err
	}
	return s, true, nil
}

// readExtras reads the outputs only some runs write: each analyzer's own
// report, the diagnostic class and ci's step exit.
func readExtras(s *side, dir, name string) error {
	reports, err := filepath.Glob(filepath.Join(dir, name+".analyzer.*.json"))
	if err != nil {
		return err
	}
	for _, file := range reports {
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		doc, err := decodeObject(data)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if s.analyzers == nil {
			s.analyzers = map[string]map[string]any{}
		}
		s.analyzers[strings.TrimSuffix(strings.TrimPrefix(filepath.Base(file), name+".analyzer."), ".json")] = doc
	}
	for _, one := range []struct {
		to  *string
		ext string
	}{{&s.class, ".class"}, {&s.stepExit, ".step.exit"}} {
		data, err := os.ReadFile(filepath.Join(dir, name+one.ext))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		*one.to = strings.TrimSpace(string(data))
	}
	return nil
}

func decodeValue(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data after the document")
	}
	return v, nil
}

func decodeObject(data []byte) (map[string]any, error) {
	v, err := decodeValue(data)
	if err != nil {
		return nil, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not a JSON object")
	}
	return obj, nil
}

// canon is v as compact JSON with sorted keys and no HTML escaping, the form
// every comparison and every row's state uses.
func canon(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprintf("<unencodable: %v>", err)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// collector gathers every row of one target. A row equal to an earlier row of
// the target carries its occurrence number in its subject, so a ledger line
// accepts one occurrence only.
type collector struct {
	leg, target string
	rows        []row
	seen        map[string]int
}

func (c *collector) add(subject, class, before, after string) {
	r := row{Leg: c.leg, Target: c.target, Subject: subject, Class: class, Before: before, After: after}
	if c.seen == nil {
		c.seen = map[string]int{}
	}
	id := r.identity()
	c.seen[id]++
	if n := c.seen[id]; n > 1 {
		r.Subject = fmt.Sprintf("%s #%d", subject, n)
	}
	c.rows = append(c.rows, r)
}

// compareTarget is every row between the before and after sides of one leg
// and target; expect is what a corpus fixture declares a run answers ("report"
// or its setup failure class), empty for a repository target.
func compareTarget(leg, target, expect string, before, after *side) []row {
	c := &collector{leg: leg, target: target}
	compareOutcome(c, before, after)
	compareExpect(c, expect, before, after)
	switch {
	case before.report != nil && after.report != nil:
		compareReports(c, "", before.report, after.report)
	case after.report != nil:
		// The before side published no report, so every finding of the
		// after side is new, each a row of its own.
		report := normalizeReport(after.report)
		for _, section := range findingSections {
			list := objects(report[section])
			compareFindings(c, section, pairFindings(nil, list, canonFinding, pairOrder), nil, list)
		}
	}
	compareAnalyzers(c, before, after)
	compareSARIF(c, before, after)
	compareText(c, before, after)
	return c.rows
}

// knownExits are the exit records a run that finished writes: the contract's
// exit codes and ci's no-program outcome.
var knownExits = []string{"0", "1", "2", "3", "4", "no-program"}

// compareOutcome rows a hang, a crash, a refusal, a missing or malformed
// output and a changed exit.
func compareOutcome(c *collector, before, after *side) {
	if after.exit == "timeout" {
		c.add("exit", classHang, before.exit, after.exit)
		return
	}
	compareTime(c, before, after)
	compareExit(c, before.exit, after.exit)
	compareOutputs(c, before, after)
}

// compareTime rows a head run the hang rule names.
func compareTime(c *collector, before, after *side) {
	if !before.hasTime || !after.hasTime {
		return
	}
	if (after.seconds > hangSeconds && before.seconds <= hangSeconds) ||
		(after.seconds > hangFactor*before.seconds && after.seconds-before.seconds > hangFloorSec) {
		c.add("time", classHang, strconv.FormatFloat(before.seconds, 'f', 1, 64), strconv.FormatFloat(after.seconds, 'f', 1, 64))
	}
}

// compareExit rows an exit no finished run writes, and a changed exit.
func compareExit(c *collector, before, after string) {
	if !slices.Contains(knownExits, after) {
		c.add("exit", classCrash, before, after)
		return
	}
	if after == before {
		return
	}
	class := classChanged
	switch after {
	case "2":
		class = classRefused
	case "3":
		class = classCrash
	}
	c.add("exit", class, before, after)
}

// compareOutputs rows a missing or malformed report or SARIF document, a
// missing text rendering and a changed ci step exit.
func compareOutputs(c *collector, before, after *side) {
	for _, out := range []struct {
		badBefore, badAfter error
		name                string
		had, has            bool
	}{
		{before.reportErr, after.reportErr, "report", before.report != nil, after.report != nil},
		{before.sarifErr, after.sarifErr, "sarif", before.sarif != nil, after.sarif != nil},
	} {
		if out.badAfter != nil {
			c.add(out.name, classCrash, "", "malformed: "+out.badAfter.Error())
		}
		if out.badBefore != nil {
			c.add(out.name, classMissing, "malformed: "+out.badBefore.Error(), "")
		}
		if out.had && !out.has && out.badAfter == nil {
			c.add(out.name, classMissing, "present", absent)
		}
		if !out.had && out.has && out.badBefore == nil {
			c.add(out.name, classChanged, absent, "present")
		}
	}
	if before.hasText != after.hasText {
		c.add("text", classMissing, present(before.hasText), present(after.hasText))
	}
	if before.stepExit != after.stepExit {
		c.add("step exit", classChanged, before.stepExit, after.stepExit)
	}
}

// compareExpect rows a side that answered a fixture other than as the fixture
// declares, and a changed diagnostic class. A repository target declares a
// report, so sides that all refused it alike block until a ledger accepts it.
func compareExpect(c *collector, expect string, before, after *side) {
	switch expect {
	case "", expectReport:
		compareReportExpected(c, before, after)
	default:
		for _, one := range []struct {
			s           *side
			name, class string
		}{{before, "reference", classMissing}, {after, headSide, classCrash}} {
			if one.s.class != "setup failure: "+expect {
				c.add("expect "+one.name, one.class, "setup failure: "+expect, one.s.class)
			}
		}
	}
	if before.class != after.class {
		c.add("class", classChanged, before.class, after.class)
	}
}

// compareReportExpected rows a report-expected fixture a side answered with
// no report: a crash where only the head has none, a missing reference where
// only the reference has none, and one missing row where both refused alike,
// since then neither side answered anything to compare.
func compareReportExpected(c *collector, before, after *side) {
	noBefore := before.report == nil && len(before.analyzers) == 0
	noAfter := after.report == nil && len(after.analyzers) == 0
	switch {
	case noBefore && noAfter && before.exit == after.exit && before.class == after.class:
		c.add(bothAnsweredAlike, classMissing, expectReport, "no report on either side: exit "+after.exit+", "+after.class)
	case noAfter:
		c.add("expect head", classCrash, expectReport, "no report: "+after.class)
	case noBefore:
		c.add("expect reference", classMissing, expectReport, "no report: "+before.class)
	}
}

// compareAnalyzers compares each analyzer's own report the two sides kept.
func compareAnalyzers(c *collector, before, after *side) {
	names := map[string]bool{}
	for name := range before.analyzers {
		names[name] = true
	}
	for name := range after.analyzers {
		names[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		b, hasB := before.analyzers[name]
		a, hasA := after.analyzers[name]
		switch {
		case hasB && hasA:
			compareReports(c, "analyzer "+name+" ", withoutConformance(b), withoutConformance(a))
		case hasB:
			c.add("analyzer "+name, classMissing, "present", absent)
		default:
			c.add("analyzer "+name, classChanged, absent, "present")
		}
	}
}

// withoutConformance leaves out an analyzer report's conformance record, the
// build's identity: each analyzer records the corpus it was built against,
// which the published report does not carry.
func withoutConformance(doc map[string]any) map[string]any {
	out := cloneObject(doc)
	if analyzer, ok := out["analyzer"].(map[string]any); ok {
		delete(analyzer, "conformance")
	}
	return out
}

func present(ok bool) string {
	if ok {
		return "present"
	}
	return absent
}

// The members the identity allowance leaves out of a report's comparison:
// they name the build that ran, never what it found.
func normalizeReport(doc map[string]any) map[string]any {
	out := cloneObject(doc)
	delete(out, "generated_at")
	// The dev set and tags to v2.0.0-dev.63 write these versions; they read as the head's.
	if slices.Contains([]any{"9.0.0", "10.0.0"}, out["schema_version"]) {
		out["schema_version"] = vocab.SchemaVersion
	}
	if slices.Contains([]any{"8.0.0", "8.1.0"}, out["contract_version"]) {
		out["contract_version"] = vocab.ContractVersion
	}
	if analyzer, ok := out["analyzer"].(map[string]any); ok {
		delete(analyzer, "version")
		delete(analyzer, "schema_versions_accepted")
		delete(analyzer, "conformance")
	}
	// The members of a merge of analyzer reports, which one pass over one
	// graph has no use for; the findings, which carry their language, and the
	// totals are compared instead.
	for _, member := range []string{"merged_from", "edge_evaluations", "declared_gaps"} {
		delete(out, member)
	}
	if totals, ok := out["totals"].(map[string]any); ok {
		delete(totals, "pending")
	}
	for _, section := range []string{"findings", "stale_suppressions"} {
		for _, record := range objects(out[section]) {
			delete(record, "analyzer")
		}
	}
	return out
}

func cloneObject(doc map[string]any) map[string]any {
	v, _ := decodeValue([]byte(canon(doc)))
	out, _ := v.(map[string]any)
	return out
}

// The report members holding findings, each compared as a multiset.
var findingSections = []string{"findings", "withheld"}

// The class a difference in a report member takes.
func memberClass(member string) string {
	switch member {
	case "stale_suppressions":
		return classStale
	case "notes":
		return classNote
	}
	return classChanged
}

// compareReports rows every difference between two reports, each subject
// after prefix.
func compareReports(c *collector, prefix string, beforeDoc, afterDoc map[string]any) {
	before, after := normalizeReport(beforeDoc), normalizeReport(afterDoc)
	pairings := make([][]pairing, len(findingSections))
	for i, section := range findingSections {
		pairings[i] = pairFindings(objects(before[section]), objects(after[section]), canonFinding, pairOrder)
	}
	compareMoves(c, prefix, pairings[0], pairings[1])
	for i, section := range findingSections {
		compareFindings(c, prefix+section, pairings[i], objects(before[section]), objects(after[section]))
		delete(before, section)
		delete(after, section)
	}
	for _, member := range unionKeys(before, after) {
		diffValue(c, prefix+"report."+member, memberClass(member), before[member], after[member], has(before, member), has(after, member))
	}
}

func has(m map[string]any, key string) bool {
	_, ok := m[key]
	return ok
}

func objects(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, one := range list {
		if obj, ok := one.(map[string]any); ok {
			out = append(out, obj)
		}
	}
	return out
}

func unionKeys(a, b map[string]any) []string {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// confidenceProbable is the confidence G3 gives the exposed surface of a
// consumer that did not load.
const confidenceProbable = "probable"

// confidencePossible is the lowest confidence, the one a dropped module gives
// what it builds against.
const confidencePossible = "possible"

// confidenceRank is the contract's order of confidence; zero is a value the
// contract does not name.
func confidenceRank(v any) int {
	switch v {
	case confidencePossible:
		return 1
	case confidenceProbable:
		return 2
	case "certain":
		return 3
	}
	return 0
}

// findingKey is the identity a finding is matched by: code, symbol ref and
// name, path, line and column.
func findingKey(f map[string]any) string {
	sym, _ := f["symbol"].(map[string]any)
	pos, _ := f["position"].(map[string]any)
	return canon([]any{f["code"], field(sym, "ref"), field(sym, "name"), field(pos, "path"), field(pos, "line"), field(pos, "column")})
}

func field(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

// sharedAttrs are the per-finding fields report-diff.py also compares.
func sharedAttrs(f map[string]any) map[string]any {
	comp, _ := f["component"].(map[string]any)
	return map[string]any{
		"confidence":     f["confidence"],
		"root":           field(comp, "root"),
		"component_size": field(comp, "symbol_count"),
		"severity":       f["severity"],
	}
}

// pairOrder sorts one key's findings so both sides pair alike: by confidence,
// then by the shared fields, then by the whole finding.
func pairOrder(a, b map[string]any) int {
	if d := sharedOrder(a, b); d != 0 {
		return d
	}
	return strings.Compare(canon(a), canon(b))
}

func canonFinding(f map[string]any) string { return canon(f) }

// pairing is one key's findings on both sides: the pairs, then the findings
// only one side has.
type pairing struct {
	key                   string
	pairs                 [][2]map[string]any
	onlyBefore, onlyAfter []map[string]any
}

// pairFindings groups each side's findings by key and pairs each group: first
// every two findings same answers alike, then the rest in order by index.
func pairFindings(before, after []map[string]any, same func(map[string]any) string, order func(a, b map[string]any) int) []pairing {
	group := func(list []map[string]any) map[string][]map[string]any {
		out := map[string][]map[string]any{}
		for _, f := range list {
			out[findingKey(f)] = append(out[findingKey(f)], f)
		}
		return out
	}
	b, a := group(before), group(after)
	keys := unionKeys(toAny(b), toAny(a))
	out := make([]pairing, 0, len(keys))
	for _, k := range keys {
		p := pairing{key: k}
		left, right := slices.Clone(b[k]), slices.Clone(a[k])
		slices.SortFunc(left, order)
		slices.SortFunc(right, order)
		var restRight []map[string]any
		for _, f := range right {
			at := slices.IndexFunc(left, func(g map[string]any) bool { return same(g) == same(f) })
			if at < 0 {
				restRight = append(restRight, f)
				continue
			}
			p.pairs = append(p.pairs, [2]map[string]any{left[at], f})
			left = slices.Delete(left, at, at+1)
		}
		for i := range max(len(left), len(restRight)) {
			switch {
			case i >= len(left):
				p.onlyAfter = append(p.onlyAfter, restRight[i])
			case i >= len(restRight):
				p.onlyBefore = append(p.onlyBefore, left[i])
			default:
				p.pairs = append(p.pairs, [2]map[string]any{left[i], restRight[i]})
			}
		}
		out = append(out, p)
	}
	return out
}

// sharedOrder sorts one key's findings by confidence, then by the shared fields.
func sharedOrder(a, b map[string]any) int {
	if d := confidenceRank(a["confidence"]) - confidenceRank(b["confidence"]); d != 0 {
		return d
	}
	return strings.Compare(canon(sharedAttrs(a)), canon(sharedAttrs(b)))
}

func sharedCanon(f map[string]any) string { return canon(sharedAttrs(f)) }

// compareMoves rows each finding that moved between the published and the
// withheld section, matched by key, and takes it out of both sections' new and
// lost findings: one that became published is raised, so nothing clears it,
// and one that became withheld is a lost true finding.
func compareMoves(c *collector, prefix string, published, withheld []pairing) {
	held := make(map[string]*pairing, len(withheld))
	for i := range withheld {
		held[withheld[i].key] = &withheld[i]
	}
	for i := range published {
		p, w := &published[i], held[published[i].key]
		if w == nil {
			continue
		}
		subject := prefix + "findings " + p.key
		for ; len(p.onlyAfter) > 0 && len(w.onlyBefore) > 0; p.onlyAfter, w.onlyBefore = p.onlyAfter[1:], w.onlyBefore[1:] {
			c.add(subject+" section", classRaised, "withheld", "findings")
			compareFinding(c, subject, w.onlyBefore[0], p.onlyAfter[0])
		}
		for ; len(p.onlyBefore) > 0 && len(w.onlyAfter) > 0; p.onlyBefore, w.onlyAfter = p.onlyBefore[1:], w.onlyAfter[1:] {
			c.add(subject+" section", classLostTrue, "findings", "withheld")
			compareFinding(c, subject, p.onlyBefore[0], w.onlyAfter[0])
		}
	}
}

// compareFindings rows one section's pairings, then the section's order.
func compareFindings(c *collector, section string, pairings []pairing, before, after []map[string]any) {
	for _, p := range pairings {
		subject := section + " " + p.key
		for _, pair := range p.pairs {
			compareFinding(c, subject, pair[0], pair[1])
		}
		for _, f := range p.onlyAfter {
			c.add(subject, classNew, absent, canon(f["confidence"]))
		}
		for _, f := range p.onlyBefore {
			c.add(subject, classLostTrue, canon(f["confidence"]), absent)
		}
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
		c.add(section+" order", classChanged, "", "the same findings in another order")
	}
}

func compareFinding(c *collector, subject string, before, after map[string]any) {
	if br, ar := confidenceRank(before["confidence"]), confidenceRank(after["confidence"]); br != ar || canon(before["confidence"]) != canon(after["confidence"]) {
		class := classLostTrue
		if ar > br || ar == 0 {
			class = classRaised
		}
		c.add(subject+" confidence", class, canon(before["confidence"]), canon(after["confidence"]))
	}
	for _, member := range unionKeys(before, after) {
		if member == "confidence" {
			continue
		}
		diffValue(c, subject+" "+member, classChanged, before[member], after[member], has(before, member), has(after, member))
	}
}

// diffValue rows every leaf at which a and b differ below path, an object
// member by member and an array of equal length element by element.
func diffValue(c *collector, path, class string, a, b any, hasA, hasB bool) {
	if hasA != hasB {
		c.add(path, class, stateOf(a, hasA), stateOf(b, hasB))
		return
	}
	if canon(a) == canon(b) {
		return
	}
	switch av := a.(type) {
	case map[string]any:
		if bv, ok := b.(map[string]any); ok {
			for _, k := range unionKeys(av, bv) {
				diffValue(c, path+"."+k, class, av[k], bv[k], has(av, k), has(bv, k))
			}
			return
		}
	case []any:
		if bv, ok := b.([]any); ok && len(av) == len(bv) {
			for i := range av {
				diffValue(c, fmt.Sprintf("%s[%d]", path, i), class, av[i], bv[i], true, true)
			}
			return
		}
	}
	c.add(path, class, canon(a), canon(b))
}

func stateOf(v any, ok bool) string {
	if !ok {
		return absent
	}
	return canon(v)
}

// normalizeSARIF leaves out the driver's version and semantic version, the
// SARIF members of the identity allowance, and reads a merged log as one run.
func normalizeSARIF(doc any) any {
	v, _ := decodeValue([]byte(canon(doc)))
	root, _ := v.(map[string]any)
	if root == nil {
		return v
	}
	foldRuns(root)
	for _, run := range objects(field(root, "runs")) {
		if totals, ok := field(asObject(run["properties"]), "totals").(map[string]any); ok {
			delete(totals, "pending")
		}
		tool, _ := run["tool"].(map[string]any)
		if driver, ok := field(tool, "driver").(map[string]any); ok {
			delete(driver, "version")
			delete(driver, "semanticVersion")
		}
	}
	return v
}

// mergeRunID is the automation id the dev set and tags to v2.0.0-dev.63 give
// the merge's own run of a merged log.
const mergeRunID = "deadset/merge/"

// foldRuns rewrites a merged log, one run per analyzer under log-level
// totals, as the head's one run: the product's driver, the union of the
// analyzers' languages and rules, every result, and the log's totals and
// withheld line. A log of one run and no properties of its own is left as is.
func foldRuns(root map[string]any) {
	runs := objects(root["runs"])
	properties, merged := root["properties"].(map[string]any)
	if !merged || len(runs) == 0 {
		return
	}
	languages, rules, results := runContents(runs)
	// The head writes the results in report order, by position and then code.
	slices.SortStableFunc(results, func(a, b any) int { return compareResultPositions(asObject(a), asObject(b)) })
	one := runs[0]
	if driver, ok := field(asObject(one["tool"]), "driver").(map[string]any); ok {
		driver["name"] = "deadset"
		driver["rules"] = toAnyList(slices.Sorted(maps.Keys(rules)), rules)
	}
	one["automationDetails"] = map[string]any{"id": "deadset/" + strings.Join(languages, "+") + "/"}
	one["results"] = results
	if totals, ok := properties["totals"].(map[string]any); ok {
		delete(totals, "pending")
	}
	one["properties"] = properties
	root["runs"] = []any{one}
	delete(root, "properties")
}

// runContents is what the runs of a merged log hold together: the languages
// the analyzers' runs name, sorted, their rules by id, and every result.
func runContents(runs []map[string]any) (languages []string, rules map[string]any, results []any) {
	rules = map[string]any{}
	for _, run := range runs {
		id, _ := field(asObject(run["automationDetails"]), "id").(string)
		if id != mergeRunID || len(runs) == 1 {
			driver, _ := field(asObject(run["tool"]), "driver").(map[string]any)
			for _, rule := range objects(driver["rules"]) {
				rules[fmt.Sprint(rule["id"])] = rule
			}
			languages = appendRunLanguages(languages, id)
		}
		if list, ok := run["results"].([]any); ok {
			results = append(results, list...)
		}
	}
	slices.Sort(languages)
	return languages, rules, results
}

// appendRunLanguages adds to languages each language a run's automation id
// names that it does not hold yet.
func appendRunLanguages(languages []string, id string) []string {
	for language := range strings.SplitSeq(strings.TrimSuffix(strings.TrimPrefix(id, "deadset/"), "/"), "+") {
		if language != "" && language != "merge" && !slices.Contains(languages, language) {
			languages = append(languages, language)
		}
	}
	return languages
}

// compareResultPositions orders two results by their first location's
// artifact, line and column, then by rule.
func compareResultPositions(a, b map[string]any) int {
	position := func(r map[string]any) (string, float64, float64) {
		locations, _ := r["locations"].([]any)
		if len(locations) == 0 {
			return "", 0, 0
		}
		phys, _ := field(asObject(locations[0]), "physicalLocation").(map[string]any)
		uri, _ := field(asObject(phys["artifactLocation"]), "uri").(string)
		region := asObject(phys["region"])
		line, _ := strconv.ParseFloat(fmt.Sprint(region["startLine"]), 64)
		column, _ := strconv.ParseFloat(fmt.Sprint(region["startColumn"]), 64)
		return uri, line, column
	}
	au, al, ac := position(a)
	bu, bl, bc := position(b)
	return cmp.Or(strings.Compare(au, bu), cmp.Compare(al, bl), cmp.Compare(ac, bc), strings.Compare(fmt.Sprint(a["ruleId"]), fmt.Sprint(b["ruleId"])))
}

// toAnyList is the values of byKey in the order of keys.
func toAnyList(keys []string, byKey map[string]any) []any {
	out := make([]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, byKey[k])
	}
	return out
}

// sarifKey is the identity a SARIF result is matched by: its rule and its
// first location's artifact, line and column.
func sarifKey(r map[string]any) string {
	var uri, line, column any
	if locations, ok := r["locations"].([]any); ok && len(locations) > 0 {
		loc, _ := locations[0].(map[string]any)
		phys, _ := field(loc, "physicalLocation").(map[string]any)
		art, _ := field(phys, "artifactLocation").(map[string]any)
		region, _ := field(phys, "region").(map[string]any)
		uri, line, column = field(art, "uri"), field(region, "startLine"), field(region, "startColumn")
	}
	return canon([]any{r["ruleId"], uri, line, column})
}

func compareSARIF(c *collector, before, after *side) {
	if before.sarif == nil || after.sarif == nil {
		return
	}
	b, a := normalizeSARIF(before.sarif), normalizeSARIF(after.sarif)
	bRuns, aRuns := objects(field(asObject(b), "runs")), objects(field(asObject(a), "runs"))
	for i := range min(len(bRuns), len(aRuns)) {
		compareResults(c, fmt.Sprintf("sarif.runs[%d].results", i), objects(bRuns[i]["results"]), objects(aRuns[i]["results"]))
		delete(bRuns[i], "results")
		delete(aRuns[i], "results")
	}
	diffValue(c, "sarif", classChanged, b, a, true, true)
}

func asObject(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func compareResults(c *collector, path string, before, after []map[string]any) {
	group := func(list []map[string]any) map[string][]string {
		out := map[string][]string{}
		for _, r := range list {
			out[sarifKey(r)] = append(out[sarifKey(r)], canon(r))
		}
		for k := range out {
			slices.Sort(out[k])
		}
		return out
	}
	b, a := group(before), group(after)
	for _, k := range unionKeys(toAny(b), toAny(a)) {
		bl, al := b[k], a[k]
		for i := range max(len(bl), len(al)) {
			switch {
			case i >= len(bl):
				c.add(path+" "+k, classChanged, absent, al[i])
			case i >= len(al):
				c.add(path+" "+k, classChanged, bl[i], absent)
			case bl[i] != al[i]:
				bv, _ := decodeValue([]byte(bl[i]))
				av, _ := decodeValue([]byte(al[i]))
				diffValue(c, path+" "+k, classChanged, bv, av, true, true)
			}
		}
	}
	bo, ao := make([]string, len(before)), make([]string, len(after))
	for i, r := range before {
		bo[i] = canon(r)
	}
	for i, r := range after {
		ao[i] = canon(r)
	}
	if !slices.Equal(bo, ao) && slices.Equal(slices.Sorted(slices.Values(bo)), slices.Sorted(slices.Values(ao))) {
		c.add(path+" order", classChanged, "", "the same results in another order")
	}
}

func toAny[V any](m map[string]V) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// analyzerLine is the line a merged report's summary of the dev set and tags
// to v2.0.0-dev.63 wrote per analyzer, which the head's one product has no
// counterpart of; mergedSummary is that summary line's pending count and
// language tail, which a merged report held at 0 and the head drops.
// sarifLine and centralLine name files under the work directory, which the
// harness makes afresh for every run, as ci does for every job; only the
// file's name below it is compared.
var (
	analyzerLine  = regexp.MustCompile(`^analyzer \S+ \S+ sha256:[0-9a-f]{64}$`)
	mergedSummary = regexp.MustCompile(`^(summary: .*), 0 pending, (\d+ omitted)(, across .*)?$`)
	sarifLine     = regexp.MustCompile(`^sarif /.*/(report\.json\.sarif)$`)
	centralLine   = regexp.MustCompile(`^(target\.kind \S+) \(central: /.*/(central\.json)\)$`)
)

func normalizeText(text []byte) []string {
	in := strings.Split(string(text), "\n")
	lines := make([]string, 0, len(in))
	for _, line := range in {
		if analyzerLine.MatchString(line) {
			continue
		}
		line = mergedSummary.ReplaceAllString(line, "$1, $2")
		line = centralLine.ReplaceAllString(line, "$1 (central: <work-dir>/$2)")
		lines = append(lines, sarifLine.ReplaceAllString(line, "sarif <run-dir>/$1"))
	}
	return lines
}

func compareText(c *collector, before, after *side) {
	if !before.hasText || !after.hasText {
		return
	}
	b, a := normalizeText(before.text), normalizeText(after.text)
	for i := range max(len(b), len(a)) {
		bl, al := absent, absent
		if i < len(b) {
			bl = b[i]
		}
		if i < len(a) {
			al = a[i]
		}
		if bl != al {
			c.add(fmt.Sprintf("text line %d", i+1), classChanged, bl, al)
		}
	}
}
