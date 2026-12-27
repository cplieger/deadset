package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// identify writes each side's identity record in every target directory
// under out, one build per side, as run.sh does.
func identify(t *testing.T, out string) {
	t.Helper()
	err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		name := filepath.Base(p)
		if err != nil || d.IsDir() || !strings.HasSuffix(name, ".exit") || strings.HasSuffix(name, ".step.exit") {
			return err
		}
		s := strings.TrimSuffix(name, ".exit")
		write(t, filepath.Join(filepath.Dir(p), s+".identity"), "candidate c\ntarget t\ncentral c0\nconfig none\nleg x\nsha256 deadset "+s+"\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// keyed is the subject of a row about finding f: its full key, then event.
func keyed(f map[string]any, event string) string {
	sym, pos := obj(f, "symbol"), obj(f, "position")
	return "finding " + canon([]any{f["language"], sym["ref"], sym["kind"], sym["name"], f["code"], pos["path"], pos["line"], pos["column"]}) + " " + event
}

func exact(rows []row, leg, subject, class string) bool {
	return slices.ContainsFunc(rows, func(r row) bool { return r.Leg == leg && r.Subject == subject && r.Class == class })
}

// placed is the seeded finding as the given name at line, spanning three
// lines, at confidence.
func placed(d map[string]any, name string, line int, confidence string) map[string]any {
	f := cloneObject(finding(d))
	obj(f, "symbol")["name"] = name
	obj(f, "position")["line"], obj(f, "position")["end_line"] = line, line+2
	f["confidence"] = confidence
	return f
}

func refAt(f map[string]any, ref string) map[string]any {
	obj(f, "symbol")["ref"] = ref
	return f
}

// both applies edit to the trio's and the head's report in dir.
func both(t *testing.T, dir string, edit func(d map[string]any)) {
	t.Helper()
	for _, s := range []string{"trio", "head"} {
		editJSON(t, filepath.Join(dir, s+".json"), edit)
	}
}

// refuse turns side's run in dir into a refusal that wrote no report.
func refuse(t *testing.T, dir, side, exit string) {
	t.Helper()
	write(t, filepath.Join(dir, side+".exit"), exit+"\n")
	for _, ext := range []string{"json", "sarif"} {
		if err := os.Remove(filepath.Join(dir, side+"."+ext)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// A finding reported at another place is another claim: the part that
// moved departs and arrives, and its higher confidence is unresolved, since
// the trio published the part lower.
func TestAPartAtAnotherPlaceDepartsAndArrives(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	var was, is map[string]any
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { was = placed(d, "a", 16, "probable"); publish(d, was) })
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) { is = placed(d, "a", 40, "certain"); publish(d, is) })
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legPossible, keyed(was, "vanished"), classLostTrue) || !exact(rows, legPossible, keyed(is, "appeared"), classUnresolved) {
		t.Fatalf("rows %v, want the part vanished and its arrival unresolved", rows)
	}
}

// A rekey at one place pairs nothing: the old key departs, and the new one
// is unresolved beside the trio's lower record.
func TestARekeyAtOnePlaceIsADepartureAndAnUnresolvedArrival(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	var was, is map[string]any
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) {
		was = cloneObject(finding(d))
		was["confidence"] = "probable"
		publish(d, was)
	})
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) { is = refAt(cloneObject(finding(d)), otherRef); publish(d, is) })
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legPossible, keyed(was, "vanished"), classLostTrue) || !exact(rows, legPossible, keyed(is, "appeared"), classUnresolved) {
		t.Fatalf("rows %v, want a departure and an unresolved arrival", rows)
	}
}

// capSides seeds both sides with the seeded finding and other at the
// possible and defaults legs and returns the leg directories.
func capSides(t *testing.T) (string, map[string]string) {
	t.Helper()
	out, dirs := seedLegs(t, legDefaults, legPossible, legCap1)
	for _, leg := range []string{legDefaults, legPossible, legCap1} {
		both(t, dirs[leg], func(d map[string]any) { publish(d, finding(d), refAt(placed(d, "other", 30, "certain"), otherRef)) })
	}
	return out, dirs
}

// keep makes a report a cap1 run's: it publishes only the findings at the
// given indexes and omits the rest.
func keep(indexes ...int) func(d map[string]any) {
	return func(d map[string]any) {
		all := d["findings"].([]any)
		var kept []map[string]any
		for _, i := range indexes {
			kept = append(kept, all[i].(map[string]any))
		}
		publish(d, kept...)
		obj(d, "totals")["findings"] = len(all)
		obj(d, "totals")["omitted"] = len(all) - len(kept)
	}
}

// A head whose own runs disagree is a hard row: a cap1 run that publishes a
// finding its defaults run lacks, one that ignores the cap, and one that
// publishes none of three eligible findings while its other legs refused.
func TestAHeadWhoseRunsDisagreeIsUnresolved(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(t *testing.T, dirs map[string]string)
	}{
		{"a finding its defaults run lacks", func(t *testing.T, dirs map[string]string) {
			editJSON(t, filepath.Join(dirs[legCap1], "head.json"), func(d map[string]any) {
				publish(d, refAt(placed(d, "third", 50, "certain"), "ts://@example/target/main.ts#third"))
				obj(d, "totals")["findings"], obj(d, "totals")["omitted"] = 2, 1
			})
		}},
		{"a cap overrun", func(t *testing.T, dirs map[string]string) {}},
		{"none of three eligible", func(t *testing.T, dirs map[string]string) {
			editJSON(t, filepath.Join(dirs[legCap1], "head.json"), func(d map[string]any) {
				publish(d)
				obj(d, "totals")["findings"], obj(d, "totals")["omitted"] = 3, 3
			})
			refuse(t, dirs[legDefaults], "head", "2")
			refuse(t, dirs[legPossible], "head", "2")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := capSides(t)
			editJSON(t, filepath.Join(dirs[legCap1], "trio.json"), keep(0))
			if tc.name != "a cap overrun" {
				editJSON(t, filepath.Join(dirs[legCap1], "head.json"), keep(0))
			}
			tc.edit(t, dirs)
			identify(t, out)
			rows := diffRows(t, out, nil)
			if !exact(rows, legCap1, "findings publication evidence", classUnresolved) {
				t.Fatalf("rows %v, want the head's runs named as disagreeing at cap1", rows)
			}
		})
	}
}

// A trio that refused the possible leg and reported at defaults cannot tell
// a new finding from one it withheld there.
func TestAnArrivalBesideARefusedPossibleRunIsUnresolved(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	var added map[string]any
	for _, leg := range []string{legDefaults, legPossible} {
		editJSON(t, filepath.Join(dirs[leg], "head.json"), func(d map[string]any) {
			added = refAt(placed(d, "other", 30, "certain"), otherRef)
			publish(d, finding(d), added)
		})
	}
	refuse(t, dirs[legPossible], "trio", "2")
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !slices.ContainsFunc(rows, func(r row) bool {
		return r.Leg == legDefaults && r.Subject == keyed(added, "appeared") && r.Class == classUnresolved && r.Before == "no publication evidence"
	}) || !slices.ContainsFunc(rows, func(r row) bool {
		return r.Leg == legPossible && r.Subject == keyed(added, "appeared") && r.Class == classUnresolved && r.Before == noReportHere
	}) {
		t.Fatalf("rows %v, want the arrival unresolved at defaults for want of evidence and at possible for want of a report", rows)
	}
}

// A report that is not one valid document is a crash, and none of its
// findings is read: data after it, totals that do not add up, and a
// findings member named twice, which a decoder would read as the last one.
func TestAnInvalidReportIsACrashAndNoFinding(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(text string) string
	}{
		{"data after the document", func(text string) string { return text + "]" }},
		{"totals that do not add up", func(text string) string {
			return strings.Replace(text, `"findings":1,`, `"findings":5,`, 1)
		}},
		{"findings named twice", func(text string) string {
			return strings.Replace(text, `{`, `{"findings":[],`, 1)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legDefaults, legPossible)
			name := filepath.Join(dirs[legDefaults], "head.json")
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			text := canon(func() any { v, _ := decodeObject(data); return v }())
			if edited := tc.edit(text); edited != text {
				write(t, name, edited)
			} else {
				t.Fatal("the edit changed nothing")
			}
			identify(t, out)
			rows := diffRows(t, out, nil)
			if !exact(rows, legDefaults, "report", classCrash) || slices.ContainsFunc(rows, func(r row) bool { return r.Leg == legDefaults && strings.HasPrefix(r.Subject, "finding") }) {
				t.Fatalf("rows %v, want a report crash and no finding row", rows)
			}
		})
	}
}

// The cross-check derives every finding row's endpoints and number: a row
// whose after state, number or component members the comparison got wrong,
// or left out, is a problem.
func TestTheCrossCheckHoldsEachRowToItsEndpoints(t *testing.T) {
	member := func(d map[string]any) {
		o := refAt(placed(d, "other", 30, "certain"), otherRef)
		obj(finding(d), "component")["symbol_count"], obj(o, "component")["symbol_count"] = 2, 2
		publish(d, finding(d), o)
	}
	for _, tc := range []struct {
		name       string
		seed       func(t *testing.T, dir string)
		tamper     func(rows []row) []row
		kind, part string
	}{
		{"an after state", func(t *testing.T, dir string) {
			editJSON(t, filepath.Join(dir, "head.json"), func(d map[string]any) { publish(d) })
		}, func(rows []row) []row {
			for i := range rows {
				if strings.HasSuffix(rows[i].Subject, " vanished") {
					rows[i].After = "withheld"
				}
			}
			return rows
		}, "a row this check does not derive", " vanished"},
		{"a number", func(t *testing.T, dir string) {
			editJSON(t, filepath.Join(dir, "head.json"), func(d map[string]any) { publish(d) })
		}, func(rows []row) []row {
			for i := range rows {
				if strings.HasSuffix(rows[i].Subject, " vanished") {
					rows[i].N = 2
				}
			}
			return rows
		}, "a row this check does not derive", " vanished"},
		{"a co-member's end line", func(t *testing.T, dir string) {
			both(t, dir, member)
			editJSON(t, filepath.Join(dir, "head.json"), func(d map[string]any) { obj(d, "findings", 1, "position")["end_line"] = 40 })
		}, func(rows []row) []row {
			return slices.DeleteFunc(rows, func(r row) bool { return strings.HasSuffix(r.Subject, " component.members") })
		}, "no row", " component.members"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legPossible)
			tc.seed(t, dirs[legPossible])
			identify(t, out)
			rows := diffRows(t, out, nil)
			if got := crossCheck(t, out, rows); !agrees(got) {
				t.Fatalf("report-diff.py --check disagrees with the rows:\n%s", got)
			}
			if got := crossCheck(t, out, tc.tamper(slices.Clone(rows))); !names(got, tc.kind, tc.part) {
				t.Fatalf("report-diff.py --check:\n%s\nwant %q about a%s row", got, tc.kind, tc.part)
			}
		})
	}
}

// A record the trio still publishes beside a head arrival may be the
// arrival's predecessor: a higher arrival is unresolved, whatever its
// language, and only an arrival no trio record ranks below or hides is new.
func TestAnArrivalBesideALowerTrioRecordIsUnresolved(t *testing.T) {
	for _, tc := range []struct {
		name     string
		trio     string
		language string
		class    string
	}{
		{"a retained lower record", "probable", "ts", classUnresolved},
		{"another language", "probable", "go", classUnresolved},
		{"no lower record", "certain", "ts", classNew},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legPossible)
			editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { finding(d)["confidence"] = tc.trio })
			var added map[string]any
			editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
				finding(d)["confidence"] = tc.trio
				added = refAt(placed(d, "other", 30, "certain"), otherRef)
				added["language"] = tc.language
				publish(d, finding(d), added)
			})
			identify(t, out)
			rows := diffRows(t, out, nil)
			if !exact(rows, legPossible, keyed(added, "appeared"), tc.class) {
				t.Fatalf("rows %v, want the arrival %s", rows, tc.class)
			}
		})
	}
}

// Records under one full key are compared as a bucket: equal buckets give
// no row, and a changed bucket with more than one record on a side is one
// ambiguous row, whatever pairing would read as a raise or a copy.
func TestRecordsUnderOneKeyAreComparedAsABucket(t *testing.T) {
	copyOf := func(d map[string]any, confidence, message string) map[string]any {
		f := cloneObject(finding(d))
		f["confidence"], f["message"] = confidence, message
		return f
	}
	for _, tc := range []struct {
		name       string
		trio, head func(d map[string]any)
		ambiguous  bool
	}{
		{
			"a rank swap", func(d map[string]any) { publish(d, copyOf(d, "probable", "one"), copyOf(d, "certain", "two")) },
			func(d map[string]any) { publish(d, copyOf(d, "certain", "one"), copyOf(d, "probable", "two")) }, true,
		},
		{
			"a retained copy", func(d map[string]any) { publish(d, copyOf(d, "probable", "one")) },
			func(d map[string]any) { publish(d, copyOf(d, "probable", "one"), copyOf(d, "certain", "two")) }, true,
		},
		{
			"two exact copies", func(d map[string]any) { publish(d, copyOf(d, "certain", "one"), copyOf(d, "certain", "one")) },
			func(d map[string]any) { publish(d, copyOf(d, "certain", "one"), copyOf(d, "certain", "one")) }, false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legPossible)
			editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), tc.trio)
			editJSON(t, filepath.Join(dirs[legPossible], "head.json"), tc.head)
			identify(t, out)
			rows := diffRows(t, out, nil)
			findings := slices.DeleteFunc(slices.Clone(rows), func(r row) bool { return !strings.HasPrefix(r.Subject, "finding") })
			subject := "finding " + canon([]any{"ts", seededRef, "method", "LambdaProcessor.spare", "DS1003", "main.ts", 16, 3}) + " ambiguous"
			if tc.ambiguous && (len(findings) != 1 || !exact(rows, legPossible, subject, classUnresolved)) || !tc.ambiguous && len(findings) != 0 {
				t.Fatalf("finding rows %v, want ambiguous %v", findings, tc.ambiguous)
			}
			// The ambiguous row carries both original buckets: each endpoint
			// holds its side's records, each in its state, confidence and
			// message.
			for _, r := range findings {
				for _, end := range []struct {
					text string
					file string
				}{{r.Before, "trio.json"}, {r.After, "head.json"}} {
					var want []string
					editJSON(t, filepath.Join(dirs[legPossible], end.file), func(d map[string]any) {
						for _, f := range d["findings"].([]any) {
							want = append(want, fmt.Sprint(statePublished, f.(map[string]any)["confidence"], f.(map[string]any)["message"]))
						}
					})
					if got := bucketRecords(t, end.text); !slices.Equal(got, sorted(want)) {
						t.Errorf("an endpoint holds %q, want %q", got, sorted(want))
					}
				}
			}
		})
	}
}

// bucketRecords is each record of an ambiguous row's endpoint as its state,
// confidence and message, sorted.
func bucketRecords(t *testing.T, text string) []string {
	t.Helper()
	var bucket [][2]any
	if err := json.Unmarshal([]byte(text), &bucket); err != nil {
		t.Fatalf("an endpoint %s: %v", text, err)
	}
	var out []string
	for _, r := range bucket {
		f, _ := r[1].(map[string]any)
		out = append(out, fmt.Sprint(r[0], f["confidence"], f["message"]))
	}
	return sorted(out)
}

func sorted(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return out
}

// A cap1 run's chain is read with its defaults run's members: equal sides
// give no finding row. A head possible run that splits the chain into two
// components disagrees with its defaults run.
func TestACap1ChainIsReadWithItsFullMembers(t *testing.T) {
	chain := func(d map[string]any) {
		o := refAt(placed(d, "other", 30, "certain"), otherRef)
		obj(finding(d), "component")["symbol_count"], obj(o, "component")["symbol_count"] = 2, 2
		publish(d, finding(d), o)
	}
	out, dirs := seedLegs(t, legDefaults, legPossible, legCap1)
	for _, leg := range []string{legDefaults, legPossible, legCap1} {
		both(t, dirs[leg], chain)
	}
	both(t, dirs[legCap1], keep(0))
	identify(t, out)
	if rows := diffRows(t, out, nil); slices.ContainsFunc(rows, func(r row) bool { return strings.HasPrefix(r.Subject, "finding") }) {
		t.Fatalf("rows %v, want no finding row for equal chains", rows)
	}
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) { obj(d, "findings", 1, "component")["id"] = "deadset-ts/c-0002" })
	if rows := diffRows(t, out, nil); !exact(rows, legDefaults, "findings publication evidence", classUnresolved) || !exact(rows, legCap1, "findings publication evidence", classUnresolved) {
		t.Fatalf("rows %v, want the split chain named at defaults and at cap1", rows)
	}
}

// An arrival whose unit has members no report names is unresolved: no
// differential can verify what deleting it deletes.
func TestAnArrivalWithAnUnnamedMemberIsUnresolved(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { publish(d) })
	var added map[string]any
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		added = finding(d)
		obj(added, "component")["symbol_count"] = 3
	})
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legPossible, keyed(added, "appeared"), classUnresolved) {
		t.Fatalf("rows %v, want the arrival unresolved", rows)
	}
}

// A new row needs an acceptance, an independent judgment, against either
// side: no expectation stands for one, and the trio's rows take none.
func TestANewRowNeedsAnAcceptance(t *testing.T) {
	r := row{Leg: legPossible, Target: "own/t", Subject: "finding k appeared", N: 1, Class: classNew, Before: absent, After: "{}"}
	changed := row{Leg: legPossible, Target: "own/t", Subject: "s", N: 1, Class: classChanged, Before: "a", After: "b"}
	expected := map[string]string{r.identity(): "the build step expects it", changed.identity(): "expected"}
	for _, against := range []string{prevSide, trioSide} {
		rows := []row{r, changed}
		reconcile(rows, against, nil, expected)
		if want := map[string]string{prevSide: statusExpected, trioSide: statusBlocking}[against]; rows[0].Status != statusBlocking || rows[1].Status != want {
			t.Errorf("against %s: statuses %s %s, want blocking %s", against, rows[0].Status, rows[1].Status, want)
		}
	}
}

// inputLine is what the head in dir analyzed, as its identity names it.
func inputLine(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "head.identity"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "leg ") {
			break
		}
		if !strings.HasPrefix(line, "candidate ") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "; ")
}

// statusWith is the status of the first row of class after reconciling
// rows against the trio with an accepted.tsv holding that row's identity,
// rule and input.
func statusWith(t *testing.T, rows []row, class, input string) string {
	t.Helper()
	i := slices.IndexFunc(rows, func(r row) bool { return r.Class == class })
	if i < 0 {
		t.Fatalf("rows %v, want a %s row", rows, class)
	}
	name := filepath.Join(t.TempDir(), "accepted.tsv")
	write(t, name, "leg\ttarget\tsubject\tn\tclass\tbefore\tafter\trule\tinput\tpr\n"+rows[i].identity()+"\tjudged\t"+input+"\t#1\n")
	l, _, err := readLedgers(name, "")
	if err != nil {
		t.Fatal(err)
	}
	held := slices.Clone(rows)
	reconcile(held, trioSide, l.accepted, l.expected)
	return held[i].Status
}

// An acceptance holds for the input it was judged on: the same row on
// another central file or configuration is judged again.
func TestAnAcceptanceHoldsForItsInputOnly(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { publish(d) })
	identify(t, out)
	rows := diffRows(t, out, nil)
	input := inputLine(t, dirs[legPossible])
	for _, other := range []string{strings.Replace(input, "central c0", "central c1", 1), strings.Replace(input, "config none", "config c2", 1)} {
		if got := statusWith(t, rows, classNew, other); got != statusBlocking {
			t.Errorf("acceptance on %q: status %s, want blocking", other, got)
		}
	}
	if got := statusWith(t, rows, classNew, input); got != statusAccepted {
		t.Errorf("acceptance on the input: status %s, want accepted", got)
	}
}

// A head whose possible run refused leaves its defaults run's withheld
// findings untold: one missing row names it, the verdict fails on it by
// name, and it blocks until an acceptance on the same input names it too.
func TestMissingHeadEvidenceIsARowThatBlocks(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	refuse(t, dirs[legPossible], "head", "3")
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !blockingRow(rows, classMissing, "findings head evidence") {
		t.Fatalf("rows %v, want the head evidence row blocking", rows)
	}
	f, err := os.Create(filepath.Join(out, "trio.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeTSV(f, rows); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	problems, _, err := checkTSV(out, trioSide, &ledgers{}, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(problems, func(p string) bool {
		return strings.HasPrefix(p, "trio: blocking row ") && strings.Contains(p, "findings head evidence")
	}) {
		t.Errorf("verdict problems %q, want the head evidence row named", problems)
	}
	var evidence []row
	for _, r := range rows {
		if r.Subject == "findings head evidence" {
			evidence = append(evidence, r)
		}
	}
	input := inputLine(t, dirs[legDefaults])
	if got := statusWith(t, evidence, classMissing, strings.Replace(input, "target t", "target u", 1)); got != statusBlocking {
		t.Errorf("acceptance on another input: status %s, want blocking", got)
	}
	if got := statusWith(t, evidence, classMissing, input); got != statusAccepted {
		t.Errorf("acceptance on the input: status %s, want accepted", got)
	}
}

// The cross-check writes a name as Go's encoder does: a backspace and a form
// feed as \b and \f, a line and a paragraph separator as \u escapes, and <,
// > and & as they are.
func TestTheCrossCheckWritesANameAsGoDoes(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	both(t, dirs[legPossible], func(d map[string]any) { publish(d, placed(d, "a\b\f\u2028\u2029<>&\u00e9", 16, "probable")) })
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) { finding(d)["severity"] = "error" })
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !slices.ContainsFunc(rows, func(r row) bool { return strings.Contains(r.Subject, `"a\b\f\u2028\u2029<>&`+"\u00e9\"") }) {
		t.Fatalf("rows %v, want a row on the name as Go writes it", rows)
	}
	if got := crossCheck(t, out, rows); !agrees(got) {
		t.Fatalf("report-diff.py --check:\n%s", got)
	}
}

// ledgerHeader is accepted.tsv's header line.
const ledgerHeader = "leg\ttarget\tsubject\tn\tclass\tbefore\tafter\trule\tinput\tpr\n"

// names is whether the cross-check's output names a problem of kind about a
// row whose subject holds fragment.
func names(output, kind, fragment string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		cols := strings.SplitN(line, "\t", 4)
		if len(cols) == 4 && cols[2] == kind && strings.Contains(cols[3], fragment) {
			return true
		}
	}
	return false
}

// A run whose listing names a member its possible run places elsewhere
// disagrees with it: the possible run's record would stand for another
// deletion.
func TestAListedMemberThePossibleRunPlacesElsewhereIsAContradiction(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	both(t, dirs[legDefaults], listing("helper.ts"))
	both(t, dirs[legPossible], listing("helper.ts"))
	editJSON(t, filepath.Join(dirs[legDefaults], "head.json"), listing("helper_grown.ts"))
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legDefaults, rowContradiction, classUnresolved) {
		t.Fatalf("rows %v, want the head's runs named as disagreeing at defaults", rows)
	}
	if got := crossCheck(t, out, rows); !agrees(got) {
		t.Fatalf("report-diff.py --check:\n%s", got)
	}
}

// A published record two possible-run records of other units could each
// stand for has no twin: the runs do not say which deletion it advertises.
func TestARecordTwoUnitsCouldHoldIsAContradiction(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	var confidence any
	both(t, dirs[legPossible], func(d map[string]any) {
		a := finding(d)
		confidence = a["confidence"]
		obj(a, "component")["symbol_count"] = 2
		twin := cloneObject(a)
		obj(twin, "component")["id"] = "deadset-ts/c-0002"
		member := refAt(placed(d, "other", 30, fmt.Sprint(confidence)), otherRef)
		obj(member, "component")["id"], obj(member, "component")["symbol_count"] = "deadset-ts/c-0002", 2
		publish(d, a, twin, member)
	})
	both(t, dirs[legDefaults], func(d map[string]any) {
		obj(finding(d), "component")["symbol_count"] = 2
		obj(d, "totals", "withheld")[fmt.Sprint(confidence)] = 2
	})
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legDefaults, rowContradiction, classUnresolved) {
		t.Fatalf("rows %v, want the head's runs named as disagreeing at defaults", rows)
	}
	if got := crossCheck(t, out, rows); !agrees(got) {
		t.Fatalf("report-diff.py --check:\n%s", got)
	}
}

// A report whose finding lacks its component is malformed, at its own leg
// and as another leg's evidence.
func TestAFindingWithoutItsComponentIsAMalformedReport(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) { delete(finding(d), "component") })
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legPossible, "report", classCrash) || !exact(rows, legDefaults, rowHeadEvidence, classMissing) {
		t.Fatalf("rows %v, want a crash at possible and the defaults run's evidence missing", rows)
	}
	if got := crossCheck(t, out, rows); !agrees(got) {
		t.Fatalf("report-diff.py --check:\n%s", got)
	}
}

// A ledger line must give its rule: one with an empty or blank rule is
// refused, so it clears no row, and a line with a rule clears a new row
// against prev.
func TestALedgerLineWithoutARuleIsRefused(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { publish(d) })
	identify(t, out)
	rows := diffRows(t, out, nil)
	i := slices.IndexFunc(rows, func(r row) bool { return r.Class == classNew })
	if i < 0 {
		t.Fatalf("rows %v, want a new row", rows)
	}
	input := inputLine(t, dirs[legPossible])
	for _, rule := range []string{"", " "} {
		name := filepath.Join(t.TempDir(), "accepted.tsv")
		write(t, name, ledgerHeader+rows[i].identity()+"\t"+rule+"\t"+input+"\t#1\n")
		if _, err := listed(name, true); err == nil {
			t.Errorf("a rule %q: the ledger was read", rule)
		}
	}
	name := filepath.Join(t.TempDir(), "accepted.tsv")
	write(t, name, ledgerHeader+rows[i].identity()+"\tjudged\t"+input+"\t#1\n")
	accepted, err := listed(name, true)
	if err != nil {
		t.Fatal(err)
	}
	held := slices.Clone(rows)
	reconcile(held, prevSide, accepted, nil)
	if held[i].Status != statusAccepted {
		t.Errorf("the new row against prev with a rule: status %s, want accepted", held[i].Status)
	}
}

// The head evidence row takes only an acceptance on its input, against
// either side: an expectation against prev never clears it.
func TestMissingHeadEvidenceClearsOnlyByItsAcceptance(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	refuse(t, dirs[legPossible], "head", "3")
	identify(t, out)
	rows := slices.DeleteFunc(diffRows(t, out, nil), func(r row) bool { return r.Subject != rowHeadEvidence })
	if len(rows) != 1 {
		t.Fatalf("rows %v, want one head evidence row", rows)
	}
	input := inputLine(t, dirs[legDefaults])
	prev := func(acceptOn string, expect bool) string {
		dir := t.TempDir()
		accepted, expected := filepath.Join(dir, "accepted.tsv"), ""
		lines := ledgerHeader
		if acceptOn != "" {
			lines += rows[0].identity() + "\tjudged\t" + acceptOn + "\t#1\n"
		}
		write(t, accepted, lines)
		if expect {
			expected = filepath.Join(dir, "expect-prev.tsv")
			write(t, expected, rows[0].identity()+"\texpected\t#1\n")
		}
		l, _, err := readLedgers(accepted, expected)
		if err != nil {
			t.Fatal(err)
		}
		held := slices.Clone(rows)
		reconcile(held, prevSide, l.accepted, l.expected)
		return held[0].Status
	}
	for _, tc := range []struct {
		name     string
		acceptOn string
		expect   bool
		want     string
	}{
		{"no line", "", false, statusBlocking},
		{"an expectation", "", true, statusBlocking},
		{"an acceptance on another input", strings.Replace(input, "target t", "target u", 1), false, statusBlocking},
		{"an acceptance on its input", input, false, statusAccepted},
	} {
		if got := prev(tc.acceptOn, tc.expect); got != tc.want {
			t.Errorf("against prev with %s: status %s, want %s", tc.name, got, tc.want)
		}
	}
}

// The verdict names an accepted head evidence row too, as a note beside
// the problems.
func TestTheVerdictNamesAnAcceptedHeadEvidenceRow(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	refuse(t, dirs[legPossible], "head", "3")
	identify(t, out)
	rows := diffRows(t, out, nil)
	i := slices.IndexFunc(rows, func(r row) bool { return r.Subject == rowHeadEvidence })
	if i < 0 {
		t.Fatalf("rows %v, want the head evidence row", rows)
	}
	name := filepath.Join(t.TempDir(), "accepted.tsv")
	write(t, name, ledgerHeader+rows[i].identity()+"\tjudged\t"+inputLine(t, dirs[legDefaults])+"\t#1\n")
	l, _, err := readLedgers(name, "")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, trioSide, l.accepted, nil)
	f, err := os.Create(filepath.Join(out, "trio.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeTSV(f, rows); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	_, notes, err := checkTSV(out, trioSide, l, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, rowHeadEvidence) }) {
		t.Errorf("notes %q, want the accepted head evidence row named", notes)
	}
}

// A cap1 run's possible run must hold the findings the run counts: with no
// defaults run, a floor that holds more or fewer findings than the cap1 run
// omits and withholds, or fewer at a confidence it withholds, disagrees
// with it.
func TestACap1RunCountingOtherFindingsThanItsPossibleRunHoldsIsAContradiction(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		findings, omitted, held int
	}{
		{"fewer counted", 1, 0, 0},
		{"more counted", 3, 2, 0},
		{"a withheld confidence the floor lacks", 1, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := capSides(t)
			editJSON(t, filepath.Join(dirs[legCap1], "trio.json"), keep(0))
			editJSON(t, filepath.Join(dirs[legCap1], "head.json"), func(d map[string]any) {
				keep(0)(d)
				obj(d, "totals")["findings"], obj(d, "totals")["omitted"] = tc.findings, tc.omitted
				obj(d, "totals", "withheld")["probable"] = tc.held
			})
			refuse(t, dirs[legDefaults], "head", "2")
			identify(t, out)
			rows := diffRows(t, out, nil)
			if !exact(rows, legCap1, rowContradiction, classUnresolved) {
				t.Fatalf("rows %v, want the head's runs named as disagreeing at cap1", rows)
			}
			if got := crossCheck(t, out, rows); !agrees(got) {
				t.Fatalf("report-diff.py --check:\n%s", got)
			}
		})
	}
}

// A cap swap rows the unit it rests on in both directions: a departing
// record whose unit has members no report names is unresolved too.
func TestACapSwapOfAnUnnamedUnitIsUnresolved(t *testing.T) {
	out, dirs := capSides(t)
	var other map[string]any
	for _, leg := range []string{legDefaults, legPossible, legCap1} {
		both(t, dirs[leg], func(d map[string]any) {
			other = obj(d, "findings", 1)
			obj(other, "component")["id"], obj(other, "component")["symbol_count"] = "deadset-ts/c-0002", 2
		})
	}
	editJSON(t, filepath.Join(dirs[legCap1], "trio.json"), keep(1))
	editJSON(t, filepath.Join(dirs[legCap1], "head.json"), keep(0))
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legCap1, keyed(other, "cap"), classChanged) || !exact(rows, legCap1, keyed(other, "component unit"), classUnresolved) {
		t.Fatalf("rows %v, want the departing cap row and its unit unresolved", rows)
	}
	if got := crossCheck(t, out, rows); !agrees(got) {
		t.Fatalf("report-diff.py --check:\n%s", got)
	}
}

// Two claims under one key that change places are an order change, though
// both sides hold the same records.
func TestClaimsUnderOneKeyThatSwapPlacesAreAnOrderChange(t *testing.T) {
	copyOf := func(d map[string]any, confidence, message string) map[string]any {
		f := cloneObject(finding(d))
		f["confidence"], f["message"] = confidence, message
		return f
	}
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) {
		publish(d, copyOf(d, "probable", "one"), copyOf(d, "certain", "two"))
	})
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		publish(d, copyOf(d, "certain", "two"), copyOf(d, "probable", "one"))
	})
	identify(t, out)
	rows := diffRows(t, out, nil)
	if !exact(rows, legPossible, "findings order", classChanged) {
		t.Fatalf("rows %v, want the order change", rows)
	}
	if got := crossCheck(t, out, rows); !agrees(got) {
		t.Fatalf("report-diff.py --check:\n%s", got)
	}
}

// The cross-check names a run that exited with a report and wrote none
// where no row stands for that side: both sides' reports missing, or one
// side's missing beside the other's malformed one.
func TestTheCrossCheckNamesAReportExitWithNoReport(t *testing.T) {
	for _, tc := range []struct{ name, missing, malformed string }{
		{"both missing", "head", "trio"},
		{"the head missing beside a malformed reference", "head", "trio"},
		{"the reference missing beside a malformed head", "trio", "head"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legPossible)
			if err := os.Remove(filepath.Join(dirs[legPossible], tc.missing+".json")); err != nil {
				t.Fatal(err)
			}
			if tc.name == "both missing" {
				if err := os.Remove(filepath.Join(dirs[legPossible], tc.malformed+".json")); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, filepath.Join(dirs[legPossible], tc.malformed+".json"), "{")
			}
			identify(t, out)
			rows := diffRows(t, out, nil)
			got := crossCheck(t, out, rows)
			if !strings.Contains(got, "\tthe "+tc.missing+" run exited ") || !strings.Contains(got, " and wrote no report") {
				t.Fatalf("report-diff.py --check:\n%s\nwant the %s run's missing report named", got, tc.missing)
			}
		})
	}
}

// The cross-check derives both halves of a cap swap: either row left out is
// a problem it names.
func TestTheCrossCheckNamesEitherHalfOfACapSwap(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"the arrival", stateOmitted, ""},
		{"the departure", "", stateOmitted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := capSides(t)
			editJSON(t, filepath.Join(dirs[legCap1], "trio.json"), keep(1))
			editJSON(t, filepath.Join(dirs[legCap1], "head.json"), keep(0))
			identify(t, out)
			rows := diffRows(t, out, nil)
			if got := crossCheck(t, out, rows); !agrees(got) {
				t.Fatalf("report-diff.py --check disagrees with the rows:\n%s", got)
			}
			left := slices.DeleteFunc(slices.Clone(rows), func(r row) bool {
				return strings.HasSuffix(r.Subject, " cap") && (tc.before == "" || r.Before == tc.before) && (tc.after == "" || r.After == tc.after)
			})
			if len(left) != len(rows)-1 {
				t.Fatalf("rows %v, want one %s cap row", rows, tc.name)
			}
			if got := crossCheck(t, out, left); !names(got, "no row", " cap") {
				t.Fatalf("report-diff.py --check:\n%s\nwant the left-out cap row named", got)
			}
		})
	}
}

// A shown run's own listing is the deletion it advertises: where the
// reference wrote no report, a cap1 listing edit is a malformed report or a
// disagreement of the head's runs, never its companions' unit, so the lines
// that accepted the rows before the edit clear no row after it, and the
// cross-check names the old arrival as a row it does not derive.
func TestAListingEditKeepsNoOldAcceptance(t *testing.T) {
	members := func(d map[string]any) []any { return obj(d, "components", 0)["members"].([]any) }
	for _, tc := range []struct {
		name           string
		edit           func(d map[string]any)
		subject, class string
	}{
		{"a shortened listing", func(d map[string]any) { obj(d, "components", 0)["members"] = members(d)[:1] }, "report", classCrash},
		{"a duplicated member", func(d map[string]any) {
			obj(d, "components", 0)["members"] = []any{members(d)[0], members(d)[0]}
		}, "report", classCrash},
		{"the listing removed", func(d map[string]any) { delete(d, "components") }, rowContradiction, classUnresolved},
		{"the members reordered", func(d map[string]any) {
			obj(d, "components", 0)["members"] = []any{members(d)[1], members(d)[0]}
		}, rowContradiction, classUnresolved},
		{"a member swapped for another", func(d map[string]any) {
			members(d)[1] = map[string]any{"ref": otherRef, "name": "LambdaProcessor.other", "position": map[string]any{"path": "main.ts", "line": 30, "column": 3, "end_line": 32}}
		}, rowContradiction, classUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legDefaults, legPossible, legCap1)
			for _, leg := range []string{legDefaults, legPossible, legCap1} {
				editJSON(t, filepath.Join(dirs[leg], "head.json"), listing("helper.ts"))
				refuse(t, dirs[leg], "trio", "2")
			}
			identify(t, out)
			rows := diffRows(t, out, nil)
			lines := ledgerHeader
			for _, r := range rows {
				if r.Leg == legCap1 && !slices.Contains(blockedClasses, r.Class) {
					lines += r.identity() + "\tjudged\t" + tsvField(r.Input) + "\t#1\n"
				}
			}
			name := filepath.Join(t.TempDir(), "accepted.tsv")
			write(t, name, lines)
			l, _, err := readLedgers(name, "")
			if err != nil {
				t.Fatal(err)
			}
			blocks := func(rows []row) bool {
				held := slices.Clone(rows)
				reconcile(held, trioSide, l.accepted, nil)
				return slices.ContainsFunc(held, func(r row) bool { return r.Leg == legCap1 && r.Status == statusBlocking })
			}
			if blocks(rows) || !slices.ContainsFunc(rows, func(r row) bool { return r.Leg == legCap1 && r.Class == classNew }) {
				t.Fatalf("rows %v, want a new cap1 row and every cap1 row accepted before the edit", rows)
			}
			if got := crossCheck(t, out, rows); !agrees(got) {
				t.Fatalf("report-diff.py --check before the edit:\n%s", got)
			}
			editJSON(t, filepath.Join(dirs[legCap1], "head.json"), tc.edit)
			if after := diffRows(t, out, nil); !blocks(after) || !exact(after, legCap1, tc.subject, tc.class) {
				t.Errorf("rows %v: want a %s %s row at cap1 that the lines accepted before the edit do not clear", after, tc.subject, tc.class)
			}
			if got := crossCheck(t, out, rows); !names(got, "a row this check does not derive", " appeared") {
				t.Errorf("report-diff.py --check:\n%s\nwant the old arrival named as a row it does not derive", got)
			}
		})
	}
}

// A listing entry holds every member of its component once: an entry with
// fewer members than its findings count, or a member listed twice, makes the
// report malformed in both comparators.
func TestAListingThatIsNotItsComponentIsAMalformedReport(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(members []any) []any
	}{
		{"a member left out", func(members []any) []any { return members[:1] }},
		{"a member listed twice", func(members []any) []any { return []any{members[0], members[0]} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legPossible)
			both(t, dirs[legPossible], listing("helper.ts"))
			editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
				entry := obj(d, "components", 0)
				entry["members"] = tc.edit(entry["members"].([]any))
			})
			identify(t, out)
			rows := diffRows(t, out, nil)
			if !exact(rows, legPossible, "report", classCrash) {
				t.Fatalf("rows %v, want a report crash", rows)
			}
			if got := crossCheck(t, out, rows); !agrees(got) {
				t.Fatalf("report-diff.py --check:\n%s", got)
			}
		})
	}
}

// A shown record two units of its companion could each hold disagrees with
// its companion whatever the report's order: the specific copy first or
// last, the copy whose findings name fewer members has two units to be.
func TestARecordTwoUnitsCouldHoldIsAContradictionInEitherOrder(t *testing.T) {
	for _, specificFirst := range []bool{true, false} {
		t.Run(fmt.Sprint("specific first ", specificFirst), func(t *testing.T) {
			out, dirs := seedLegs(t, legDefaults, legPossible)
			var level string
			copyIn := func(d, f map[string]any, id string) map[string]any {
				c := cloneObject(f)
				obj(c, "component")["id"], obj(c, "component")["symbol_count"] = id, 2
				return c
			}
			both(t, dirs[legPossible], func(d map[string]any) {
				a := finding(d)
				level = fmt.Sprint(a["confidence"])
				b := refAt(placed(d, "b", 30, level), "ts://@example/target/main.ts#b")
				c := refAt(placed(d, "c", 40, level), "ts://@example/target/main.ts#c")
				publish(d, copyIn(d, a, "deadset-ts/c-0001"), copyIn(d, b, "deadset-ts/c-0001"), copyIn(d, a, "deadset-ts/c-0002"), copyIn(d, c, "deadset-ts/c-0002"))
			})
			both(t, dirs[legDefaults], func(d map[string]any) {
				a := finding(d)
				b := refAt(placed(d, "b", 30, fmt.Sprint(a["confidence"])), "ts://@example/target/main.ts#b")
				ab, bb, alone := copyIn(d, a, "deadset-ts/c-0001"), copyIn(d, b, "deadset-ts/c-0001"), copyIn(d, a, "deadset-ts/c-0002")
				if specificFirst {
					publish(d, ab, bb, alone)
				} else {
					publish(d, alone, ab, bb)
				}
				obj(d, "totals", "withheld")[level] = 1
			})
			identify(t, out)
			rows := diffRows(t, out, nil)
			if !exact(rows, legDefaults, rowContradiction, classUnresolved) {
				t.Fatalf("rows %v, want the head's runs named as disagreeing at defaults", rows)
			}
			if got := crossCheck(t, out, rows); !agrees(got) {
				t.Fatalf("report-diff.py --check:\n%s", got)
			}
		})
	}
}
