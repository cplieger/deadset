package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// seedLegs lays the seeded base report out as one target's trio and head
// sides at each of legs, and returns each leg's target directory.
func seedLegs(t *testing.T, legs ...string) (out string, dirs map[string]string) {
	t.Helper()
	out, base := seed(t)
	dirs = map[string]string{legDefaults: base}
	for _, leg := range legs {
		if leg == legDefaults {
			continue
		}
		dir := filepath.Join(out, leg, "seeded", "target")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"trio", "head"} {
			for _, ext := range []string{"json", "exit"} {
				data, err := os.ReadFile(filepath.Join(base, s+"."+ext))
				if err != nil {
					t.Fatal(err)
				}
				write(t, filepath.Join(dir, s+"."+ext), string(data))
			}
		}
		dirs[leg] = dir
	}
	if !slices.Contains(legs, legDefaults) {
		if err := os.RemoveAll(filepath.Join(out, legDefaults)); err != nil {
			t.Fatal(err)
		}
		delete(dirs, legDefaults)
	}
	return out, dirs
}

// withhold is a report edit that withholds every finding at the minimum, as
// a real report does: it counts them and lists none.
func withhold(d map[string]any) {
	n := len(d["findings"].([]any))
	d["findings"] = []any{}
	totals := obj(d, "totals")
	totals["findings"] = 0
	obj(totals, "withheld")["possible"] = n
	obj(totals, "by_severity")["deny"] = 0
}

func atPossible(d map[string]any) { finding(d)["confidence"] = "possible" }

func blockingRow(rows []row, class, subject string) bool {
	return slices.ContainsFunc(rows, func(r row) bool {
		return r.Class == class && strings.Contains(r.Subject, subject) && r.Status == statusBlocking
	})
}

func anyRow(rows []row, class, subject string) bool {
	return slices.ContainsFunc(rows, func(r row) bool { return r.Class == class && strings.Contains(r.Subject, subject) })
}

const seededRef = "ts://@example/target/main.ts#LambdaProcessor.spare"

// A finding the trio withheld at a leg, which the trio's possible run
// publishes, and the head publishes there is raised: nothing clears it,
// whatever else changed with it. No report lists what it withheld, so the
// possible run is the only evidence of it.
func TestAPublicationAcrossTheMinimumIsRaised(t *testing.T) {
	for _, tc := range []struct {
		name string
		head func(d map[string]any)
	}{
		{"at the same confidence", atPossible},
		{"with another code and column", func(d map[string]any) {
			finding(d)["confidence"] = "probable"
			finding(d)["code"] = "DS1002"
			obj(finding(d), "position")["column"] = 4
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legDefaults, legPossible)
			editJSON(t, filepath.Join(dirs[legDefaults], "trio.json"), func(d map[string]any) { atPossible(d); withhold(d) })
			for _, s := range []string{"trio", "head"} {
				editJSON(t, filepath.Join(dirs[legPossible], s+".json"), atPossible)
			}
			editJSON(t, filepath.Join(dirs[legDefaults], "head.json"), tc.head)
			rows, err := compareOut(out, "trio")
			if err != nil {
				t.Fatal(err)
			}
			reconcile(rows, trioSide, nil, nil)
			if !blockingRow(rows, classRaised, seededRef) || anyRow(rows, classNew, seededRef) {
				t.Fatalf("rows %v, want the publication raised and not new", rows)
			}
		})
	}
}

// At the cap1 leg a finding the trio withheld is raised where the head
// publishes it, and a finding only the cap kept out is a change of which
// finding the cap kept, neither new nor lost.
func TestTheCap1LegTellsAWithheldFindingFromAnOmittedOne(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible, legCap1)
	for _, s := range []string{"trio", "head"} {
		editJSON(t, filepath.Join(dirs[legPossible], s+".json"), atPossible)
		editJSON(t, filepath.Join(dirs[legDefaults], s+".json"), func(d map[string]any) { atPossible(d); withhold(d) })
	}
	editJSON(t, filepath.Join(dirs[legCap1], "trio.json"), func(d map[string]any) { atPossible(d); withhold(d) })
	editJSON(t, filepath.Join(dirs[legCap1], "head.json"), atPossible)
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, trioSide, nil, nil)
	if !blockingRow(rows, classRaised, seededRef) || anyRow(rows, classNew, seededRef) {
		t.Fatalf("rows %v, want the cap1 publication raised", rows)
	}

	// The trio's cap kept the first finding, the head's the other: each is
	// the finding the other side's cap left out, at the same confidence.
	out = capLegs(t, func(d map[string]any) { d["findings"] = d["findings"].([]any)[:1] }, func(d map[string]any) {
		d["findings"] = d["findings"].([]any)[1:]
	})
	rows, err = compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	var caps []string
	for _, r := range rows {
		if r.Leg != legCap1 {
			t.Fatalf("rows %v, want rows at cap1 only", rows)
		}
		if strings.HasPrefix(r.Subject, "finding ") {
			caps = append(caps, r.Class+" "+r.Subject[strings.LastIndex(r.Subject, " ")+1:])
		}
	}
	if !slices.Equal(caps, []string{"changed cap", "changed cap"}) || !anyRow(rows, classChanged, otherRef) || !anyRow(rows, classChanged, seededRef) {
		t.Fatalf("rows %v, want which finding each cap kept as two cap rows", rows)
	}
}

// An appearance where the trio has no run at the possible leg is unresolved:
// nothing can tell a new finding from one the trio withheld.
func TestAnAppearanceWithNoPossibleRunIsUnresolved(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults)
	editJSON(t, filepath.Join(dirs[legDefaults], "head.json"), func(d map[string]any) {
		f := cloneObject(finding(d))
		obj(f, "symbol")["ref"] = "ts://@example/target/main.ts#LambdaProcessor.other"
		d["findings"] = append(d["findings"].([]any), f)
	})
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, trioSide, nil, nil)
	if !blockingRow(rows, classUnresolved, "#LambdaProcessor.other") || anyRow(rows, classNew, "#LambdaProcessor.other") {
		t.Fatalf("rows %v, want the appearance unresolved", rows)
	}
}

// A finding whose confidence rose while its code and column changed is one
// raised finding, not a lost finding beside a new one.
func TestARaiseUnderAnotherCodeIsRaised(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), atPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		finding(d)["confidence"] = "probable"
		finding(d)["code"] = "DS1002"
		obj(finding(d), "position")["column"] = 4
	})
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, trioSide, nil, nil)
	if !blockingRow(rows, classRaised, seededRef) || anyRow(rows, classNew, seededRef) || anyRow(rows, classLostTrue, seededRef) {
		t.Fatalf("rows %v, want one raised finding", rows)
	}
}

// two is the seeded finding twice, at lines 3 and 5 with the given
// confidences.
func two(c3, c5 string, lines ...int) func(d map[string]any) {
	return func(d map[string]any) {
		a, b := cloneObject(finding(d)), cloneObject(finding(d))
		a["confidence"], b["confidence"] = c3, c5
		obj(a, "position")["line"], obj(b, "position")["line"] = lines[0], lines[1]
		d["findings"] = []any{a, b}
	}
}

// Two findings of one declaration that no position pairs are unresolved
// where some pairing of them raises a confidence; where every pairing lowers
// one, they are one lost row, and no finding of them is new.
func TestFindingsNoPositionPairsAreJudgedAsAGroup(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after func(d map[string]any)
		class         string
	}{
		{"a raise is possible", two("certain", "possible", 3, 5), two("possible", "certain", 4, 6), classUnresolved},
		{"every pairing lowers", two("certain", "certain", 3, 5), two("possible", "possible", 4, 6), classLostTrue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legPossible)
			editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), tc.before)
			editJSON(t, filepath.Join(dirs[legPossible], "head.json"), tc.after)
			rows, err := compareOut(out, "trio")
			if err != nil {
				t.Fatal(err)
			}
			if !anyRow(rows, tc.class, seededRef) || anyRow(rows, classNew, seededRef) {
				t.Fatalf("rows %v, want one %s group and no new finding", rows, tc.class)
			}
		})
	}
	// Positions that pair each finding are compared pair by pair.
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), two("certain", "certain", 3, 5))
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), two("possible", "possible", 3, 5))
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	lowered := 0
	for _, r := range rows {
		if r.Class == classLostTrue && strings.HasSuffix(r.Subject, " confidence") {
			lowered++
		}
	}
	if lowered != 2 || anyRow(rows, classUnresolved, seededRef) {
		t.Fatalf("rows %v, want two lowered confidences", rows)
	}
}

// A component is compared by its members: another build's number for the
// same members is no row, and a member added to it is one.
func TestAComponentIsComparedByItsMembers(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		obj(finding(d), "component")["id"] = "deadset/c-9"
	})
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows %v, want none for a renumbered component", rows)
	}
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		f := cloneObject(finding(d))
		obj(f, "symbol")["ref"] = "ts://@example/target/main.ts#LambdaProcessor.other"
		d["findings"] = append(d["findings"].([]any), f)
	})
	rows, err = compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if !anyRow(rows, classChanged, seededRef) {
		t.Fatalf("rows %v, want the component's new member", rows)
	}
}

// The saved 97f65ab reports of corpus/target-kind-per-language-go-library/go:
// both sides withhold Fetch at the defaults and cap1 legs and publish it at
// possible. A head that publishes it at defaults or cap1 is raised, read from
// real reports, which list no withheld finding.
func TestASavedReportPublishedAcrossTheMinimumIsRaised(t *testing.T) {
	const target = "corpus/target-kind-per-language-go-library/go"
	const fetch = "go://example.com/service/client#Fetch"
	for _, leg := range []string{legDefaults, legCap1} {
		t.Run(leg, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "out")
			if err := copyTree(t.Context(), filepath.Join("testdata", "replay", "promotion"), out); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(out, legPossible, target, "head.json"))
			if err != nil {
				t.Fatal(err)
			}
			possible, err := decodeObject(data)
			if err != nil {
				t.Fatal(err)
			}
			editJSON(t, filepath.Join(out, leg, target, "head.json"), func(d map[string]any) {
				d["findings"] = possible["findings"]
				obj(d, "totals", "withheld")["possible"] = 0
				obj(d, "totals")["findings"] = 1
				obj(d, "totals", "by_severity")["deny"] = 1
			})
			rows, err := compareOut(out, "trio")
			if err != nil {
				t.Fatal(err)
			}
			reconcile(rows, trioSide, nil, nil)
			if !blockingRow(rows, classRaised, fetch) || anyRow(rows, classNew, fetch) {
				t.Fatalf("rows %v, want Fetch's publication raised", rows)
			}
		})
	}
}

const otherRef = "ts://@example/target/main.ts#LambdaProcessor.other"

// diffRows is every row against the trio under out, with its status.
func diffRows(t *testing.T, out string, accepted map[string]string) []row {
	t.Helper()
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, trioSide, accepted, nil)
	return rows
}

// part is the seeded finding as a part of its declaration: the same ref,
// the given name, line and confidence.
func part(d map[string]any, name string, line int, confidence string) map[string]any {
	f := cloneObject(finding(d))
	obj(f, "symbol")["name"] = name
	obj(f, "position")["line"] = line
	f["confidence"] = confidence
	return f
}

// publish sets a report's findings and its findings total.
func publish(d map[string]any, findings ...map[string]any) {
	list := make([]any, len(findings))
	for i, f := range findings {
		list[i] = f
	}
	d["findings"] = list
	obj(d, "totals")["findings"] = len(findings)
}

// A finding the head reports under another ref is the same finding where it
// is reported at the same place, so a raise under a new ref is raised. Where
// it is reported elsewhere in the file, nothing tells it from a new finding,
// and the raise is unresolved: never a new finding beside a lost one.
func TestARaiseUnderAnotherRefIsNeverNew(t *testing.T) {
	for _, tc := range []struct {
		name  string
		line  int
		class string
	}{
		{"at the same place", 16, classRaised},
		{"elsewhere in the file", 40, classUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legPossible)
			editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { finding(d)["confidence"] = "probable" })
			editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
				obj(finding(d), "symbol")["ref"] = otherRef
				obj(finding(d), "position")["line"] = tc.line
			})
			rows := diffRows(t, out, nil)
			if !blockingRow(rows, tc.class, otherRef) || anyRow(rows, classNew, "LambdaProcessor") {
				t.Fatalf("rows %v, want the rekeyed finding %s and nothing new", rows, tc.class)
			}
		})
	}
}

// Two parts of one declaration share its ref and differ in name and
// position. Parts that swap positions and confidences are each raised or
// lowered, never two pairs whose names changed.
func TestPartsThatSwapConfidencesAreRaised(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) {
		publish(d, part(d, "a", 16, "probable"), part(d, "b", 20, "certain"))
	})
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		publish(d, part(d, "b", 16, "probable"), part(d, "a", 20, "certain"))
	})
	rows := diffRows(t, out, nil)
	if !blockingRow(rows, classRaised, seededRef) && !blockingRow(rows, classUnresolved, seededRef) {
		t.Fatalf("rows %v, want part a raised", rows)
	}
}

// capLegs seeds the trio and the head with the seeded finding and other, a
// probable finding at line 30, at the possible and defaults legs, and at the
// cap1 leg with what each side's cap kept.
func capLegs(t *testing.T, trio, head func(d map[string]any)) string {
	t.Helper()
	out, dirs := seedLegs(t, legDefaults, legPossible, legCap1)
	both := func(d map[string]any) {
		o := cloneObject(finding(d))
		obj(o, "symbol")["ref"] = otherRef
		obj(o, "position")["line"] = 30
		o["confidence"] = "probable"
		publish(d, finding(d), o)
	}
	for _, leg := range []string{legPossible, legDefaults} {
		for _, s := range []string{"trio", "head"} {
			editJSON(t, filepath.Join(dirs[leg], s+".json"), both)
		}
	}
	for s, edit := range map[string]func(d map[string]any){"trio": trio, "head": head} {
		editJSON(t, filepath.Join(dirs[legCap1], s+".json"), func(d map[string]any) {
			both(d)
			edit(d)
			obj(d, "totals")["findings"] = 2
			obj(d, "totals")["omitted"] = 1
		})
	}
	return out
}

// A cap row is the same finding at the same confidence the other side's cap
// left out. A head whose cap keeps the other finding at a higher confidence
// than the trio's uncapped run gave it has raised it.
func TestACapRowNeedsTheFindingTheCapLeftOut(t *testing.T) {
	out := capLegs(t, func(d map[string]any) { d["findings"] = d["findings"].([]any)[:1] }, func(d map[string]any) {
		o := d["findings"].([]any)[1].(map[string]any)
		o["confidence"] = "certain"
		d["findings"] = []any{o}
	})
	rows := diffRows(t, out, nil)
	if !blockingRow(rows, classRaised, otherRef) {
		t.Fatalf("rows %v, want the other finding raised at cap1", rows)
	}
}

// Of two findings of one part, the trio publishes one and withholds the
// other. A head whose cap1 run publishes the withheld one in place of the
// published one has published it across the minimum, whatever the counts.
func TestAWithheldFindingInPlaceOfAPublishedOneIsRaised(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible, legCap1)
	held := func(d map[string]any) map[string]any { return part(d, "LambdaProcessor.spare", 30, "possible") }
	for _, s := range []string{"trio", "head"} {
		editJSON(t, filepath.Join(dirs[legPossible], s+".json"), func(d map[string]any) { publish(d, finding(d), held(d)) })
		editJSON(t, filepath.Join(dirs[legDefaults], s+".json"), func(d map[string]any) { obj(d, "totals", "withheld")["possible"] = 1 })
	}
	editJSON(t, filepath.Join(dirs[legCap1], "trio.json"), func(d map[string]any) { obj(d, "totals", "withheld")["possible"] = 1 })
	editJSON(t, filepath.Join(dirs[legCap1], "head.json"), func(d map[string]any) {
		f := held(d)
		f["confidence"] = "certain"
		publish(d, f)
		obj(d, "totals", "withheld")["possible"] = 1
	})
	rows := diffRows(t, out, nil)
	if !slices.ContainsFunc(rows, func(r row) bool {
		return r.Leg == legCap1 && r.Class == classRaised && strings.Contains(r.Subject, seededRef)
	}) {
		t.Fatalf("rows %v, want the withheld finding raised at cap1", rows)
	}
}

// Evidence that contradicts itself tells nothing: a trio run that counts a
// withheld finding its possible run does not hold, or a possible run whose
// findings are not findings, leaves the head's publication unresolved.
func TestContradictoryPublicationEvidenceIsUnresolved(t *testing.T) {
	for _, tc := range []struct {
		name     string
		possible string
	}{
		{"a withheld finding the possible run lacks", ""},
		{"a possible run listing a null", "null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, dirs := seedLegs(t, legDefaults, legPossible)
			editJSON(t, filepath.Join(dirs[legDefaults], "trio.json"), withhold)
			editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) {
				d["findings"] = []any{}
				if tc.possible == "null" {
					d["findings"] = []any{nil}
				}
				obj(d, "totals")["findings"] = len(d["findings"].([]any))
			})
			rows := diffRows(t, out, nil)
			if !slices.ContainsFunc(rows, func(r row) bool {
				return r.Leg == legDefaults && r.Class == classUnresolved && strings.Contains(r.Subject, seededRef)
			}) || slices.ContainsFunc(rows, func(r row) bool { return r.Leg == legDefaults && r.Class == classNew }) {
				t.Fatalf("rows %v, want the head's finding unresolved at defaults", rows)
			}
		})
	}
}

// A trio that refused one leg but answered the possible leg still tells what
// it found: a head finding its possible run holds is unresolved at the
// refused leg, never new.
func TestAFindingAfterARefusedLegIsReadAgainstTheOtherLegs(t *testing.T) {
	out, dirs := seedLegs(t, legDefaults, legPossible)
	write(t, filepath.Join(dirs[legDefaults], "trio.exit"), "2\n")
	for _, ext := range []string{"json", "sarif"} {
		if err := os.Remove(filepath.Join(dirs[legDefaults], "trio."+ext)); err != nil {
			t.Fatal(err)
		}
	}
	rows := diffRows(t, out, nil)
	if !blockingRow(rows, classUnresolved, seededRef) || anyRow(rows, classNew, seededRef) {
		t.Fatalf("rows %v, want the finding unresolved after the refused leg", rows)
	}
}

// listing is a component listing of the seeded component: the seeded
// finding and a helper at path.
func listing(path string) func(d map[string]any) {
	return func(d map[string]any) {
		obj(finding(d), "component")["symbol_count"] = 2
		d["components"] = []any{map[string]any{
			"id": obj(finding(d), "component")["id"],
			"members": []any{
				map[string]any{"ref": seededRef, "name": "LambdaProcessor.spare", "position": obj(finding(d), "position")},
				map[string]any{"ref": "ts://@example/target/helper.ts#helper", "name": "helper", "position": map[string]any{"path": path, "line": 1, "column": 1, "end_line": 1}},
			},
		}}
	}
}

// A component listing is compared member by member with each member's
// position: a member listed in another file is a row.
func TestAListedMemberThatMovedIsARow(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), listing("helper_linux.ts"))
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), listing("helper_windows.ts"))
	rows := diffRows(t, out, nil)
	if !anyRow(rows, classChanged, "report.components") {
		t.Fatalf("rows %v, want the moved member", rows)
	}
}

// A ledger line accepts the one finding it names: the new local x the review
// adjudicated accepts no other local of the function reported in its place.
func TestAnAcceptedNewFindingAcceptsNoOtherFinding(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { publish(d) })
	local := func(name string, line int) func(d map[string]any) {
		return func(d map[string]any) {
			f := part(d, name, line, "certain")
			f["code"] = "DS1002"
			publish(d, f)
		}
	}
	head := filepath.Join(dirs[legPossible], "head.json")
	base, err := os.ReadFile(head)
	if err != nil {
		t.Fatal(err)
	}
	editJSON(t, head, local("x", 10))
	ledger := map[string]string{}
	for _, r := range diffRows(t, out, nil) {
		if r.Class == classNew {
			ledger[r.identity()] = "x was adjudicated dead"
		}
	}
	if len(ledger) != 1 {
		t.Fatalf("ledger %v, want x's one new row", ledger)
	}
	write(t, head, string(base))
	editJSON(t, head, local("y", 20))
	rows := diffRows(t, out, ledger)
	if slices.ContainsFunc(rows, func(r row) bool { return r.Status == statusAccepted }) || !blockingRow(rows, classNew, seededRef) {
		t.Fatalf("rows %v, want y's new row blocking", rows)
	}
}

// A head publishing more findings of one part than the trio, where no
// position tells which are new, is unresolved: no row stands for a new
// finding no one can name.
func TestMoreFindingsOfOnePartThanPositionsTellAreUnresolved(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	name := "LambdaProcessor.spare"
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) {
		publish(d, part(d, name, 10, "probable"), part(d, name, 20, "probable"))
	})
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		publish(d, part(d, name, 11, "probable"), part(d, name, 21, "probable"), part(d, name, 31, "probable"))
	})
	rows := diffRows(t, out, nil)
	if !blockingRow(rows, classUnresolved, seededRef) || anyRow(rows, classNew, seededRef) {
		t.Fatalf("rows %v, want the part unresolved", rows)
	}
}

// The order of the findings both sides publish is compared even where
// another finding changed.
func TestAnOrderChangeBesideAnEditIsARow(t *testing.T) {
	out, dirs := seedLegs(t, legPossible)
	three := func(d map[string]any) []map[string]any {
		var out []map[string]any
		for i, ref := range []string{seededRef, otherRef, "ts://@example/target/main.ts#LambdaProcessor.third"} {
			f := cloneObject(finding(d))
			obj(f, "symbol")["ref"] = ref
			obj(f, "position")["line"] = 10 * (i + 1)
			out = append(out, f)
		}
		return out
	}
	editJSON(t, filepath.Join(dirs[legPossible], "trio.json"), func(d map[string]any) { publish(d, three(d)...) })
	editJSON(t, filepath.Join(dirs[legPossible], "head.json"), func(d map[string]any) {
		f := three(d)
		f[2]["message"] = "another message"
		publish(d, f[1], f[0], f[2])
	})
	rows := diffRows(t, out, nil)
	if !anyRow(rows, classChanged, "findings order") {
		t.Fatalf("rows %v, want the order row", rows)
	}
}
