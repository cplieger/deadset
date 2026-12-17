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

	out, dirs = seedLegs(t, legDefaults, legPossible, legCap1)
	other := func(d map[string]any) {
		f := cloneObject(finding(d))
		obj(f, "symbol")["ref"] = "ts://@example/target/main.ts#LambdaProcessor.other"
		obj(f, "position")["line"] = 30
		d["findings"] = append(d["findings"].([]any), f)
	}
	for _, leg := range []string{legPossible, legDefaults} {
		for _, s := range []string{"trio", "head"} {
			editJSON(t, filepath.Join(dirs[leg], s+".json"), other)
		}
	}
	// The trio's cap kept the first finding, the head's the other.
	editJSON(t, filepath.Join(dirs[legCap1], "head.json"), func(d map[string]any) {
		other(d)
		d["findings"] = d["findings"].([]any)[1:]
	})
	rows, err = compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if anyRow(rows, classNew, "#LambdaProcessor") || anyRow(rows, classLostTrue, "#LambdaProcessor") || !anyRow(rows, classChanged, "#LambdaProcessor.other") {
		t.Fatalf("rows %v, want which finding the cap kept as a change only", rows)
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
