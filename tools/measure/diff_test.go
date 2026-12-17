package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// seed lays the seeded base report out as one target's trio and head sides,
// both exiting 1 in equal time, and returns the target's directory.
func seed(t *testing.T) (out, dir string) {
	t.Helper()
	out = t.TempDir()
	dir = filepath.Join(out, "defaults", "seeded", "target")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"json", "sarif", "text"} {
		data, err := os.ReadFile(filepath.Join("testdata", "seeded", "base", "report."+ext))
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"trio", "head"} {
			write(t, filepath.Join(dir, s+"."+ext), string(data))
		}
	}
	for _, s := range []string{"trio", "head"} {
		write(t, filepath.Join(dir, s+".exit"), "1\n")
		write(t, filepath.Join(dir, s+".time"), "2.0\n")
	}
	return out, dir
}

func write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// editJSON rewrites one JSON output of the head side.
func editJSON(t *testing.T, name string, edit func(doc map[string]any)) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := decodeObject(data)
	if err != nil {
		t.Fatal(err)
	}
	edit(doc)
	write(t, name, canon(doc))
}

func at(v any, path ...any) any {
	for _, step := range path {
		switch s := step.(type) {
		case string:
			v = v.(map[string]any)[s]
		case int:
			v = v.([]any)[s]
		}
	}
	return v
}

func obj(v any, path ...any) map[string]any { return at(v, path...).(map[string]any) }

func report(edit func(doc map[string]any)) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) { editJSON(t, filepath.Join(dir, "head.json"), edit) }
}

func sarif(edit func(doc map[string]any)) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) { editJSON(t, filepath.Join(dir, "head.sarif"), edit) }
}

func finding(doc map[string]any) map[string]any { return obj(doc, "findings", 0) }

// earlier is a copy of the first finding one line above it.
func earlier(doc map[string]any) map[string]any {
	f := cloneObject(finding(doc))
	obj(f, "position")["line"] = 1
	return f
}

// The seeded cases: one deliberate difference in every compared field, a
// missing report, a crash and a timeout, each with the class and subject of
// the blocking row it must give.
var seededCases = []struct {
	name    string
	edit    func(t *testing.T, dir string)
	class   string
	subject string
}{
	{"new finding", report(func(d map[string]any) {
		f := cloneObject(finding(d))
		obj(f, "position")["line"] = 40
		d["findings"] = append(d["findings"].([]any), f)
	}), classNew, "findings "},
	{"lost finding", report(func(d map[string]any) { d["findings"] = []any{} }), classLostTrue, "findings "},
	{"raised confidence", report(func(d map[string]any) { finding(d)["confidence"] = "certain" }), classRaised, " confidence"},
	{"lowered confidence", report(func(d map[string]any) { finding(d)["confidence"] = "possible" }), classLostTrue, " confidence"},
	{"fixability", report(func(d map[string]any) { finding(d)["fixability"] = "needs-review" }), classChanged, " fixability"},
	{"component membership", report(func(d map[string]any) { obj(finding(d), "component")["id"] = "deadset-ts/c-0002" }), classChanged, " component.id"},
	{"component size", report(func(d map[string]any) { obj(finding(d), "component")["symbol_count"] = 2 }), classChanged, " component.symbol_count"},
	{"root status", report(func(d map[string]any) { obj(finding(d), "component")["root"] = false }), classChanged, " component.root"},
	{"severity", report(func(d map[string]any) { finding(d)["severity"] = "warn" }), classChanged, " severity"},
	{"message", report(func(d map[string]any) { finding(d)["message"] = "another message" }), classChanged, " message"},
	{"withheld finding", report(func(d map[string]any) { d["withheld"] = []any{cloneObject(finding(d))} }), classNew, "withheld "},
	{"withheld finding published", report(func(map[string]any) {}), classRaised, " section"},
	{"published finding withheld", report(func(d map[string]any) {
		d["withheld"] = []any{finding(d)}
		d["findings"] = []any{}
	}), classLostTrue, " section"},
	{"withheld count", report(func(d map[string]any) { obj(d, "totals", "withheld")["possible"] = 3 }), classChanged, "report.totals.withheld.possible"},
	{"stale record", report(func(d map[string]any) {
		d["stale_suppressions"] = []any{map[string]any{"code": "DS1003", "path": "main.ts"}}
	}), classStale, "report.stale_suppressions"},
	{"note", report(func(d map[string]any) { d["notes"] = []any{"a note"} }), classNote, "report.notes"},
	{"omissions", report(func(d map[string]any) { obj(d, "totals")["omitted"] = 1 }), classChanged, "report.totals.omitted"},
	{"totals", report(func(d map[string]any) { obj(d, "totals")["findings"] = 2 }), classChanged, "report.totals.findings"},
	{"finding order", report(func(d map[string]any) { d["findings"] = []any{earlier(d), finding(d)} }), classChanged, "findings order"},
	{"sarif result", sarif(func(d map[string]any) { obj(d, "runs", 0)["results"] = []any{} }), classChanged, "sarif.runs[0].results "},
	{"sarif fingerprint", sarif(func(d map[string]any) {
		obj(d, "runs", 0, "results", 0, "partialFingerprints")["deadsetSymbolRef/v1"] = "0"
	}), classChanged, "sarif.runs[0].results "},
	{"sarif line hash", sarif(func(d map[string]any) {
		obj(d, "runs", 0, "results", 0, "partialFingerprints")["primaryLocationLineHash"] = "0:1"
	}), classChanged, "sarif.runs[0].results "},
	{"sarif driver name", sarif(func(d map[string]any) { obj(d, "runs", 0, "tool", "driver")["name"] = "deadset-js" }), classChanged, "sarif.runs[0].tool.driver.name"},
	{"text", func(t *testing.T, dir string) {
		write(t, filepath.Join(dir, "head.text"), "another rendering\n")
	}, classChanged, "text line 1"},
	{"exit code", func(t *testing.T, dir string) { write(t, filepath.Join(dir, "head.exit"), "0\n") }, classChanged, "exit"},
	{"refusal", func(t *testing.T, dir string) {
		write(t, filepath.Join(dir, "head.exit"), "2\n")
		for _, ext := range []string{"json", "sarif"} {
			if err := os.Remove(filepath.Join(dir, "head."+ext)); err != nil {
				t.Fatal(err)
			}
		}
	}, classRefused, "exit"},
	{"missing report", func(t *testing.T, dir string) {
		if err := os.Remove(filepath.Join(dir, "head.json")); err != nil {
			t.Fatal(err)
		}
	}, classMissing, "report"},
	{"malformed report", func(t *testing.T, dir string) { write(t, filepath.Join(dir, "head.json"), "{") }, classCrash, "report"},
	{"crash", func(t *testing.T, dir string) {
		write(t, filepath.Join(dir, "head.exit"), "139\n")
		for _, ext := range []string{"json", "sarif", "text"} {
			if err := os.Remove(filepath.Join(dir, "head."+ext)); err != nil {
				t.Fatal(err)
			}
		}
	}, classCrash, "exit"},
	{"timeout", func(t *testing.T, dir string) { write(t, filepath.Join(dir, "head.exit"), "timeout\n") }, classHang, "exit"},
	{"slow", func(t *testing.T, dir string) { write(t, filepath.Join(dir, "head.time"), "60.0\n") }, classHang, "time"},
	{"side missing", func(t *testing.T, dir string) {
		for _, ext := range []string{"json", "sarif", "text", "exit", "time"} {
			if err := os.Remove(filepath.Join(dir, "head."+ext)); err != nil {
				t.Fatal(err)
			}
		}
	}, classMissing, "side head"},
}

// trioEdits are the cases that also change the trio side's report first.
var trioEdits = map[string]func(d map[string]any){
	"raised confidence": func(d map[string]any) { finding(d)["confidence"] = "probable" },
	"finding order":     func(d map[string]any) { d["findings"] = []any{finding(d), earlier(d)} },
	"withheld finding published": func(d map[string]any) {
		d["withheld"] = []any{finding(d)}
		d["findings"] = []any{}
	},
}

func TestSeededDifferencesEachGiveTheirBlockingRow(t *testing.T) {
	for _, tc := range seededCases {
		t.Run(tc.name, func(t *testing.T) {
			out, dir := seed(t)
			class, subject := tc.class, tc.subject
			if edit, ok := trioEdits[tc.name]; ok {
				editJSON(t, filepath.Join(dir, "trio.json"), edit)
			}
			tc.edit(t, dir)
			rows, err := compareOut(out, "trio")
			if err != nil {
				t.Fatal(err)
			}
			reconcile(rows, trioSide, nil, nil)
			if !slices.ContainsFunc(rows, func(r row) bool {
				return r.Class == class && strings.Contains(r.Subject, subject) && r.Status == statusBlocking
			}) {
				t.Fatalf("no blocking %s row naming %q among %v", class, subject, rows)
			}
		})
	}
}

// The identity allowance leaves the versions and digests of the build out, and
// reads the dev set's contract and schema versions as the head's: changing
// every one of them gives no row.
func TestTheIdentityAllowanceGivesNoRow(t *testing.T) {
	out, dir := seed(t)
	editJSON(t, filepath.Join(dir, "head.json"), func(d map[string]any) {
		obj(d, "analyzer")["version"] = "9.9.9"
		d["generated_at"] = "2026-12-06T00:00:00Z"
	})
	editJSON(t, filepath.Join(dir, "head.sarif"), func(d map[string]any) {
		obj(d, "runs", 0, "tool", "driver")["version"] = "0.1.0"
		obj(d, "runs", 0, "tool", "driver")["semanticVersion"] = "0.1.0"
	})
	// The trio side is a merged report of the dev set: its versions, its
	// conformance record and every member of the merge.
	editJSON(t, filepath.Join(dir, "trio.json"), func(d map[string]any) {
		d["schema_version"] = "9.0.0"
		d["contract_version"] = "8.0.0"
		obj(d, "analyzer")["schema_versions_accepted"] = []any{"9.0.0"}
		obj(d, "analyzer")["conformance"] = map[string]any{"corpus_version": "7.0.0", "result": "pass", "digest": "sha256:" + strings.Repeat("0", 64)}
		d["merged_from"] = []any{map[string]any{"name": "deadset-ts", "version": "0.1.0", "digest": "sha256:" + strings.Repeat("1", 64), "languages": []any{"ts"}}}
		d["edge_evaluations"] = []any{}
		d["declared_gaps"] = []any{}
		obj(d, "totals")["pending"] = 0
		finding(d)["analyzer"] = "deadset-ts"
	})
	editJSON(t, filepath.Join(dir, "trio.sarif"), func(d map[string]any) {
		run := obj(d, "runs", 0)
		obj(run, "tool", "driver")["name"] = "deadset-ts"
		obj(run, "properties", "totals")["pending"] = 0
		totals := cloneObject(obj(run, "properties"))
		d["properties"] = totals
	})
	text, err := os.ReadFile(filepath.Join(dir, "head.text"))
	if err != nil {
		t.Fatal(err)
	}
	merged := strings.Replace(string(text), ", 0 omitted", ", 0 pending, 0 omitted, across ts", 1)
	merged = strings.Replace(merged, "summary:", "analyzer deadset-ts 8.0.0-dev.34 sha256:"+strings.Repeat("19", 32)+"\nsummary:", 1)
	changed := strings.Replace(string(text), "sarif /tmp/tmp.xRfeDQBIck/run/", "sarif /tmp/other/run/", 1)
	if changed == string(text) || merged == string(text) {
		t.Fatal("the seeded text names no summary line or SARIF path to change")
	}
	write(t, filepath.Join(dir, "trio.text"), "target.kind library (central: /tmp/tmp.a/deadset.b/central.json)\n"+merged)
	write(t, filepath.Join(dir, "head.text"), "target.kind library (central: /tmp/tmp.c/deadset.d/central.json)\n"+changed)
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows %v, want none", rows)
	}
}

// A previous tag's report whose contract or schema versions differ from the
// head's, other than the dev set's, gives a blocking row for each.
func TestAMovedVersionAgainstThePreviousTagBlocks(t *testing.T) {
	out, dir := seed(t)
	for _, ext := range []string{"json", "sarif", "text", "exit", "time"} {
		data, err := os.ReadFile(filepath.Join(dir, "trio."+ext))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "prev."+ext), string(data))
	}
	editJSON(t, filepath.Join(dir, "prev.json"), func(d map[string]any) {
		d["schema_version"] = "12.0.0"
		d["contract_version"] = "9.0.0"
	})
	rows, err := compareOut(out, "prev")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, prevSide, nil, nil)
	for _, subject := range []string{"report.schema_version", "report.contract_version"} {
		if !slices.ContainsFunc(rows, func(r row) bool {
			return r.Subject == subject && r.Status == statusBlocking
		}) {
			t.Errorf("no blocking row on %s among %v", subject, rows)
		}
	}
}

// A head run past 20 minutes is no hang where the trio's run passed them too
// and the head took under three times as long.
func TestASlowReferenceRunIsNoHang(t *testing.T) {
	out, dir := seed(t)
	write(t, filepath.Join(dir, "trio.time"), "1300.0\n")
	write(t, filepath.Join(dir, "head.time"), "1400.0\n")
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows %v, want none", rows)
	}
}

func TestAnAcceptedRowPassesAndARaisedRowNever(t *testing.T) {
	rows := []row{
		{Leg: "defaults", Target: "t", Subject: "s", Class: classChanged, Before: "a", After: "b"},
		{Leg: "defaults", Target: "t", Subject: "s confidence", Class: classRaised, Before: `"probable"`, After: `"certain"`},
		{Leg: "defaults", Target: "t", Subject: "s", Class: classChanged, Before: "a", After: "c"},
	}
	accepted := map[string]string{rows[0].identity(): "rule one", rows[1].identity(): "rule two"}
	reconcile(rows, trioSide, accepted, nil)
	got := []string{rows[0].Status, rows[1].Status, rows[2].Status}
	if want := []string{statusAccepted, statusBlocking, statusBlocking}; !slices.Equal(got, want) {
		t.Fatalf("statuses %v, want %v", got, want)
	}
}

// Against prev, an acceptance line matches only a fixture both sides answered
// alike.
func TestAgainstPrevOnlyAFixtureBothSidesAnsweredAlikeIsAccepted(t *testing.T) {
	rows := []row{
		{Leg: "defaults", Target: "corpus/f/proto", Subject: bothAnsweredAlike, Class: classMissing, Before: "report", After: "no report on either side"},
		{Leg: "defaults", Target: "own/t", Subject: "s", Class: classChanged, Before: "a", After: "b"},
	}
	ledger := map[string]string{rows[0].identity(): "one", rows[1].identity(): "two"}
	for _, c := range []struct {
		against            string
		accepted, expected map[string]string
		want               []string
	}{
		{against: prevSide, accepted: ledger, want: []string{statusAccepted, statusBlocking}},
		{against: prevSide, expected: ledger, want: []string{statusExpected, statusExpected}},
		{against: trioSide, accepted: ledger, want: []string{statusAccepted, statusAccepted}},
	} {
		held := slices.Clone(rows)
		reconcile(held, c.against, c.accepted, c.expected)
		if got := []string{held[0].Status, held[1].Status}; !slices.Equal(got, c.want) {
			t.Errorf("against %s, statuses %v, want %v", c.against, got, c.want)
		}
	}
}

// A target gives every one of its rows, however many: no cap stands in for a
// tail no one classes.
func TestATargetGivesEveryRow(t *testing.T) {
	c := &collector{leg: "defaults", target: "own/t"}
	for i := range 250 {
		c.add(fmt.Sprintf("s%d", i), classChanged, "a", "b")
	}
	if len(c.rows) != 250 || slices.ContainsFunc(c.rows, func(r row) bool { return strings.HasPrefix(r.After, "more than") }) {
		t.Fatalf("%d rows, want the 250 added", len(c.rows))
	}
}

// Two identical rows of one target are two occurrences: the second carries
// its number, so a ledger line accepts one occurrence only.
func TestEachIdenticalRowNeedsItsOwnLedgerLine(t *testing.T) {
	c := &collector{leg: "defaults", target: "own/t"}
	for range 2 {
		c.add("findings k", classNew, absent, `"certain"`)
	}
	if len(c.rows) != 2 || c.rows[1].Subject != "findings k #2" {
		t.Fatalf("rows %v, want the second numbered", c.rows)
	}
	for _, tc := range []struct {
		ledger []int
		want   []string
	}{
		{[]int{0}, []string{statusAccepted, statusBlocking}},
		{[]int{0, 1}, []string{statusAccepted, statusAccepted}},
	} {
		ledger := map[string]string{}
		for _, i := range tc.ledger {
			ledger[c.rows[i].identity()] = "a rule"
		}
		rows := slices.Clone(c.rows)
		reconcile(rows, trioSide, ledger, nil)
		if got := []string{rows[0].Status, rows[1].Status}; !slices.Equal(got, tc.want) {
			t.Errorf("ledger lines %v: statuses %v, want %v", tc.ledger, got, tc.want)
		}
	}
}

// A report where the before side published none gives each of its findings
// a new row, so each needs its own adjudication.
func TestAReportAfterARefusalRowsEachFinding(t *testing.T) {
	out, dir := seed(t)
	for _, ext := range []string{"json", "sarif"} {
		if err := os.Remove(filepath.Join(dir, "trio."+ext)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(dir, "trio.exit"), "3\n")
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rows, func(r row) bool { return r.Class == classNew && strings.HasPrefix(r.Subject, "findings ") }) {
		t.Fatalf("no new finding row among %v", rows)
	}
}

// Each form a finding row takes, numbered, moved between sections or after a
// side that published no report, matches its shared lines both ways.
func TestSharedLinesAndEveryFindingRowFormMatch(t *testing.T) {
	k := `["DS1002","go://m#f","f","f.go",1,6]`
	shared := []string{
		"defaults\tt\tnew\tfindings " + k + "\t\t\"certain\"",
		"defaults\tt\tnew\tfindings " + k + "\t\t\"certain\"",
		"defaults\tm\tnew\tfindings " + k + "\t\t\"possible\"",
		"defaults\tm\tgone\twithheld " + k + "\t\"possible\"\t",
		"defaults\tr\tmissing\ttrio\t\t",
	}
	rows := []row{
		{Leg: "defaults", Target: "t", Subject: "findings " + k, Class: classNew},
		{Leg: "defaults", Target: "t", Subject: "findings " + k + " #2", Class: classNew},
		{Leg: "defaults", Target: "m", Subject: "findings " + k + " section", Class: classRaised},
		{Leg: "defaults", Target: "r", Subject: "findings " + k, Class: classNew},
	}
	if problems := sharedAgainstRows(shared, rows); len(problems) != 0 {
		t.Fatalf("problems %v, want none", problems)
	}
	if problems := sharedAgainstRows(shared[:1], rows[:2]); len(problems) != 0 {
		t.Fatalf("one shared line for two numbered rows: problems %v, want none", problems)
	}
	if problems := sharedAgainstRows(nil, rows[2:3]); len(problems) != 1 {
		t.Fatalf("a moved row with no shared line: problems %v, want one", problems)
	}
}

func TestSharedRowsMatchTheFullComparison(t *testing.T) {
	out, dir := seed(t)
	editJSON(t, filepath.Join(dir, "head.json"), func(d map[string]any) {
		obj(finding(d), "component")["root"] = false
		finding(d)["severity"] = "warn"
	})
	lines, err := sharedLines(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 {
		t.Fatalf("shared lines %q, want the root and the severity", lines)
	}
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if problems := sharedAgainstRows(lines, rows); len(problems) > 0 {
		t.Fatal(problems)
	}
}

// seedCorpus lays the seeded base report out as one corpus target declaring
// expect, and returns the target's directory.
func seedCorpus(t *testing.T, expect string) (out, dir string) {
	t.Helper()
	out, base := seed(t)
	dir = filepath.Join(out, "defaults", "corpus", "fixture", "ts")
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(base, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(out, "defaults", "seeded")); err != nil {
		t.Fatal(err)
	}
	declared := filepath.Join(out, "targets", "corpus", "fixture", "ts")
	if err := os.MkdirAll(declared, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(declared, "expect"), expect+"\n")
	return out, dir
}

func hasRow(rows []row, class, subject string) bool {
	return slices.ContainsFunc(rows, func(r row) bool { return r.Class == class && r.Subject == subject })
}

// A fixture that expects a report and gets none on the head is a crash where
// the reference answered it.
func TestAReportExpectedFixtureWithNoReportIsACrash(t *testing.T) {
	out, dir := seedCorpus(t, "report")
	for _, ext := range []string{".json", ".sarif"} {
		if err := os.Remove(filepath.Join(dir, "head"+ext)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(dir, "head.exit"), "3\n")
	write(t, filepath.Join(dir, "head.class"), "run failure: interrupted-run\n")
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if !hasRow(rows, classCrash, "expect head") {
		t.Fatalf("rows %v, want a crash for the head", rows)
	}
}

// Both sides refusing a report-expected fixture alike is one missing row,
// which blocks until a ledger accepts it.
func TestAFixtureBothSidesRefuseAlikeIsOneMissingRow(t *testing.T) {
	out, dir := seedCorpus(t, "report")
	for _, s := range []string{"trio", "head"} {
		for _, ext := range []string{".json", ".sarif"} {
			if err := os.Remove(filepath.Join(dir, s+ext)); err != nil {
				t.Fatal(err)
			}
		}
		write(t, filepath.Join(dir, s+".exit"), "2\n")
		write(t, filepath.Join(dir, s+".class"), "deadset: edges: a refused document\n")
	}
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, trioSide, nil, nil)
	if len(rows) != 1 || !hasRow(rows, classMissing, "expect") || rows[0].Status != statusBlocking {
		t.Fatalf("rows %v, want one blocking missing row", rows)
	}
	if want := "no report on either side: exit 2, deadset: edges: a refused document"; rows[0].After != want {
		t.Fatalf("after %q, want %q", rows[0].After, want)
	}
}

// A repository target every side refused alike, with no report, is one
// blocking missing row: a runner fault must not pass as no difference.
func TestARepositoryTargetNoSideReportedIsOneMissingRow(t *testing.T) {
	out, dir := seed(t)
	for _, s := range []string{"trio", "head"} {
		for _, ext := range []string{".json", ".sarif"} {
			if err := os.Remove(filepath.Join(dir, s+ext)); err != nil {
				t.Fatal(err)
			}
		}
		write(t, filepath.Join(dir, s+".exit"), "3\n")
	}
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	reconcile(rows, trioSide, nil, nil)
	if !hasRow(rows, classMissing, "expect") || slices.ContainsFunc(rows, func(r row) bool { return r.Status != statusBlocking }) {
		t.Fatalf("rows %v, want a blocking missing row", rows)
	}
}

// A repository target whose run fails with the same exit and another class,
// a setup failure turned product fault, is a row.
func TestARepositoryTargetFailingWithAnotherClassIsARow(t *testing.T) {
	out, dir := seed(t)
	for s, class := range map[string]string{"trio": "setup failure: unreadable-configuration", "head": "run failure: product-fault"} {
		for _, ext := range []string{".json", ".sarif"} {
			if err := os.Remove(filepath.Join(dir, s+ext)); err != nil {
				t.Fatal(err)
			}
		}
		write(t, filepath.Join(dir, s+".exit"), "3\n")
		write(t, filepath.Join(dir, s+".class"), class+"\n")
	}
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if !hasRow(rows, classChanged, "class") || !hasRow(rows, classCrash, "expect head") {
		t.Fatalf("rows %v, want the changed class and the head's missing report", rows)
	}
}

// A fixture's analyzer reports are compared where the run refused after the
// analyzers ran, so a finding they lose is a row.
func TestAnAnalyzerReportIsCompared(t *testing.T) {
	out, dir := seedCorpus(t, "report")
	data, err := os.ReadFile(filepath.Join(dir, "head.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"trio", "head"} {
		write(t, filepath.Join(dir, s+".analyzer.deadset-ts.json"), string(data))
	}
	editJSON(t, filepath.Join(dir, "head.analyzer.deadset-ts.json"), func(d map[string]any) {
		d["findings"] = []any{}
		obj(d, "analyzer")["conformance"] = map[string]any{"corpus_version": "0.0.1", "result": "pass", "digest": "sha256:" + strings.Repeat("0", 64)}
	})
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rows, func(r row) bool {
		return r.Class == classLostTrue && strings.HasPrefix(r.Subject, "analyzer deadset-ts findings ")
	}) {
		t.Fatalf("rows %v, want a lost finding in the analyzer report", rows)
	}
	if slices.ContainsFunc(rows, func(r row) bool { return strings.Contains(r.Subject, "conformance") }) {
		t.Fatalf("rows %v: the analyzer's conformance record is its build identity", rows)
	}
}

// A declared setup failure must fail with its own class on both sides: the
// same exit with another class is a row.
func TestASetupFailureWithAnotherClassIsARow(t *testing.T) {
	out, dir := seedCorpus(t, "missing-module")
	for _, s := range []string{"trio", "head"} {
		for _, ext := range []string{".json", ".sarif"} {
			if err := os.Remove(filepath.Join(dir, s+ext)); err != nil {
				t.Fatal(err)
			}
		}
		write(t, filepath.Join(dir, s+".exit"), "3\n")
	}
	write(t, filepath.Join(dir, "trio.class"), "setup failure: missing-module\n")
	write(t, filepath.Join(dir, "head.class"), "run failure: interrupted-run\n")
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if !hasRow(rows, classCrash, "expect head") || !hasRow(rows, classChanged, "class") || hasRow(rows, classMissing, "expect reference") {
		t.Fatalf("rows %v, want a crash for the head and a changed class only", rows)
	}
}

func TestAChangedStepExitIsARow(t *testing.T) {
	out, dir := seed(t)
	write(t, filepath.Join(dir, "trio.step.exit"), "0\n")
	write(t, filepath.Join(dir, "head.step.exit"), "1\n")
	rows, err := compareOut(out, "trio")
	if err != nil {
		t.Fatal(err)
	}
	if !hasRow(rows, classChanged, "step exit") {
		t.Fatalf("rows %v, want a changed step exit", rows)
	}
}

// A target of the matrix no side ran is missing, which makes the verdict
// partial; a run outside the matrix is a problem.
func TestAnUnrunTargetMakesTheVerdictPartial(t *testing.T) {
	out, dir := seed(t)
	for _, s := range []string{"trio", "head"} {
		write(t, filepath.Join(dir, s+".identity"), "candidate abc\n")
	}
	in := &verdictInput{out: out, candidate: "abc", sides: []string{"trio", "head"}}
	problems, missing, err := checkMatrix(in, []string{"seeded/other", "seeded/target"})
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("problems %v, want none", problems)
	}
	// Three legs, two sides each, for seeded/other; seeded/target ran in defaults only.
	if len(missing) != 10 || !slices.Contains(missing, "defaults seeded/other: side head did not run") {
		t.Fatalf("missing %v, want seeded/other in every leg and seeded/target outside defaults", missing)
	}
	problems, _, err = checkMatrix(in, []string{"seeded/other"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(problems, "defaults seeded/target: a target outside the expected matrix") {
		t.Fatalf("problems %v, want seeded/target outside the matrix", problems)
	}
}

// A side whose identity names an older build than the candidate is a problem,
// whatever else its identity names.
func TestAnIdentityNamingAnotherCandidateIsAProblem(t *testing.T) {
	_, dir := seed(t)
	write(t, filepath.Join(dir, "head.identity"), "candidate new\ntarget x\ncandidate old\n")
	problems, absentRun, err := checkRun(dir, "head", "new")
	if err != nil || absentRun {
		t.Fatal(err, absentRun)
	}
	if !slices.Contains(problems, "identity names candidate old, not new") {
		t.Fatalf("problems %v, want the older candidate named", problems)
	}
}

// No ledger line accepts a crash, and a duplicate or unmatched line is a
// problem.
func TestALedgerRefusesBlockedClassesDuplicatesAndUnmatchedLines(t *testing.T) {
	out, dir := seed(t)
	editJSON(t, filepath.Join(dir, "head.json"), func(d map[string]any) { finding(d)["message"] = "another message" })
	rows, err := compareOut(out, "trio")
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %v, err %v, want one", rows, err)
	}
	reconcile(rows, trioSide, nil, nil)
	f, err := os.Create(filepath.Join(out, "trio.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeTSV(f, rows); err != nil {
		t.Fatal(err)
	}
	f.Close()
	ledger := filepath.Join(out, "accepted.tsv")
	crash := "defaults\tseeded/target\texit\tcrash\t1\t3\ta rule"
	write(t, ledger, tsvHeader+"\n"+rows[0].identity()+"\tthe rule\n"+rows[0].identity()+"\tthe rule\n"+crash+"\n")
	l, problems, err := readLedgers(ledger, "")
	if err != nil {
		t.Fatal(err)
	}
	found, err := checkTSV(out, "trio", l, []string{"seeded/target"})
	if err != nil {
		t.Fatal(err)
	}
	problems = append(problems, found...)
	for _, want := range []string{"a duplicate line", "a crash row, which nothing accepts", "matches no row", "rerun diff"} {
		if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, want) }) {
			t.Errorf("problems %v, want one naming %q", problems, want)
		}
	}
	// Against the previous tag, the trio's ledger is not required to match,
	// and it accepts none of the same change; a ledger line of a target the
	// measurement did not run never has to match.
	for _, ext := range []string{"json", "sarif", "text", "exit", "time"} {
		data, err := os.ReadFile(filepath.Join(dir, "trio."+ext))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "prev."+ext), string(data))
	}
	prevRows, err := compareOut(out, "prev")
	if err != nil || len(prevRows) != 1 {
		t.Fatalf("prev rows %v, err %v, want one", prevRows, err)
	}
	reconcile(prevRows, prevSide, l.accepted, l.expected)
	pf, err := os.Create(filepath.Join(out, "prev.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeTSV(pf, prevRows); err != nil {
		t.Fatal(err)
	}
	pf.Close()
	prevFound, err := checkTSV(out, "prev", l, []string{"seeded/target"})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(prevFound, func(p string) bool { return strings.Contains(p, "matches no row") || strings.Contains(p, "rerun diff") }) ||
		!slices.ContainsFunc(prevFound, func(p string) bool { return strings.Contains(p, "blocking row") }) {
		t.Errorf("prev problems %v, want the trio-accepted row blocking and no unmatched trio ledger line", prevFound)
	}
	unrun, err := checkTSV(out, "trio", l, []string{"other/target"})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(unrun, func(p string) bool { return strings.Contains(p, "matches no row") }) {
		t.Errorf("problems %v, want no unmatched line of an unmeasured target", unrun)
	}
	if slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, "blocking row") }) {
		t.Errorf("problems %v: the accepted row blocks", problems)
	}
}

// A measurement of some sets expects only their targets.
func TestTheExpectedMatrixHoldsOnlyTheNamedSets(t *testing.T) {
	targets := filepath.Join(t.TempDir(), "targets.json")
	write(t, targets, `{"own": [{"name": "a", "nested": ["x/y"]}], "fleet": [{"name": "b"}]}`)
	got, err := expectedTargets(targets, []string{"own"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"own/a", "own/a@x:y"}; !slices.Equal(got, want) {
		t.Fatalf("expected %v, want %v", got, want)
	}
	all, err := expectedTargets(targets, []string{"corpus", "fleet"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(all, "fleet/b") || slices.Contains(all, "own/a") || !strings.HasPrefix(all[0], "corpus/") {
		t.Fatalf("expected %v, want the corpus and fleet/b only", all)
	}
}
