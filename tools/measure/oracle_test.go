package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// seedOracle lays out a measurement whose head reports the fixture's findings
// and whose trio reports none, so every finding is a changed unit, over a
// copy of the fixture's tree.
func seedOracle(t *testing.T, fixture string) string {
	t.Helper()
	out := t.TempDir()
	dir := filepath.Join(out, "defaults", "seeded", fixture)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tree := filepath.Join(out, "tree")
	if err := copyTree(context.Background(), filepath.Join("testdata", "oracle", fixture, "tree"), tree); err != nil {
		t.Fatal(err)
	}
	head, err := os.ReadFile(filepath.Join("testdata", "oracle", fixture, "head.json"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "head.json"), string(head))
	write(t, filepath.Join(dir, "trio.json"), `{"findings": []}`)
	for _, s := range []string{"trio", "head"} {
		write(t, filepath.Join(dir, s+".exit"), "1\n")
	}
	write(t, filepath.Join(dir, "target"), tree+"\n.\nrepo\n")
	return out
}

// The oracle passes each true unit, joint deletions included, and catches the
// seeded false dead, whose deletion breaks the build.
func TestTheOracleCatchesTheSeededFalseDeadOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and tests four modules")
	}
	for fixture, want := range map[string]string{
		"chain": "pass", "shared-helper": "pass", "proto-joint": "pass", "false-dead": "false-dead",
	} {
		t.Run(fixture, func(t *testing.T) {
			results, err := runOracle(context.Background(), seedOracle(t, fixture), []string{"trio"})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 {
				t.Fatalf("results %v, want one unit", results)
			}
			if results[0].verdict != want {
				t.Fatalf("verdict %s (%s), want %s", results[0].verdict, results[0].detail, want)
			}
		})
	}
}

// A finding both sides report alike is no unit; a finding whose confidence
// changed puts its whole component's deletable findings in one unit.
func TestAChangedFindingAdvertisesItsWholeComponent(t *testing.T) {
	finding := func(ref, component, confidence string) map[string]any {
		return map[string]any{
			"code": "DS1001", "symbol": map[string]any{"ref": ref}, "position": map[string]any{"path": "a.go", "line": json.Number(strconv.Itoa(len(ref)))},
			"component": map[string]any{"id": component}, "confidence": confidence, "fixability": fixabilityDeletable,
		}
	}
	before := map[string]any{"findings": []any{finding("a", "c-1", "certain"), finding("bb", "c-1", "certain"), finding("ccc", "c-2", "certain")}}
	after := map[string]any{"findings": []any{finding("a", "c-1", "probable"), finding("bb", "c-1", "certain"), finding("ccc", "c-2", "certain")}}
	if units := changedUnits("defaults", "t", before, before); len(units) != 0 {
		t.Fatalf("units %v, want none for identical reports", units)
	}
	units := changedUnits("defaults", "t", before, after)
	if len(units) != 1 || units[0].component != "c-1" || units[0].refs() != "a,bb" {
		t.Fatalf("units %v, want c-1 with a and bb", units)
	}
}

func TestDeleteSpansRemovesFromTheLastUpAndAWholeFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.txt")
	write(t, file, "1\n2\n3\n4\n5\n")
	if err := deleteSpans(file, [][2]int{{2, 2}, {4, 5}}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); string(data) != "1\n3\n" {
		t.Fatalf("left %q, want 1 and 3", data)
	}
	if err := deleteSpans(file, [][2]int{{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("stat %v, want the file removed", err)
	}
	write(t, file, "1\n2\n")
	if err := deleteSpans(file, [][2]int{{2, 3}}); err == nil || !strings.Contains(err.Error(), "has 2 lines") {
		t.Fatalf("err %v, want a span past the file's end refused", err)
	}
}

func TestTheCallerAndConsumerRules(t *testing.T) {
	f := func(ref, confidence, fixability string) any {
		return map[string]any{
			"code": "DS1001", "symbol": map[string]any{"ref": ref}, "position": map[string]any{"path": "a.go"},
			"confidence": confidence, "fixability": fixability,
		}
	}
	report := func(findings ...any) map[string]any { return map[string]any{"findings": findings} }
	before := report(f("subject", "certain", "deletable"), f("other", "possible", "deletable"))
	subject := before["findings"].([]any)[0].(map[string]any)
	if p := judgeCaller(before, report(f("other", "possible", "deletable")), subject); len(p) != 0 {
		t.Fatalf("problems %v, want none when only the subject's finding goes", p)
	}
	if p := judgeCaller(before, before, subject); !slices.Contains(p, "its finding stays") {
		t.Fatalf("problems %v, want the staying finding named", p)
	}
	if p := judgeCaller(before, report(f("other", "certain", "deletable")), subject); len(p) != 1 || !strings.HasPrefix(p[0], "raised") {
		t.Fatalf("problems %v, want the raised finding named", p)
	}
	// A finding the new caller exposes, a field of a now-live type, is no
	// problem: the rule is that the subject's finding goes and none rises.
	if p := judgeCaller(before, report(f("other", "possible", "deletable"), f("new", "possible", "deletable")), subject); len(p) != 0 {
		t.Fatalf("problems %v, want none for an added finding", p)
	}
	if p := judgeConsumer(before, report(f("subject", "probable", "deletable"), f("other", "possible", "deletable"), f("new", "probable", "manual"))); len(p) != 0 {
		t.Fatalf("problems %v, want none when what changes is probable", p)
	}
	if p := judgeConsumer(before, report(f("subject", "certain", "deletable"), f("other", "possible", "deletable"), f("new", "certain", "manual"))); len(p) != 1 || !strings.Contains(p[0], "at certain") {
		t.Fatalf("problems %v, want the certain addition named", p)
	}
}

// A package whose first file is constrained is broken through a file every
// configuration builds, which names that file's package.
func TestBreakPackageSkipsAConstrainedFile(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.go"), "//go:build linux\n\npackage constrained\n")
	write(t, filepath.Join(dir, "b.go"), "package p\n")
	if err := breakPackage(context.Background(), &targetTree{kind: setCorpus}, dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, unreadFile)); err != nil || !strings.HasPrefix(string(data), "package p\n") {
		t.Fatalf("unread file %q, %v", data, err)
	}
}

// A side that wrote no report gives no unit: its blocking row is the diff's.
func TestASideWithoutAReportGivesNoUnit(t *testing.T) {
	out := seedOracle(t, "chain")
	dir := filepath.Join(out, "defaults", "seeded", "chain")
	if err := os.Remove(filepath.Join(dir, "trio.json")); err != nil {
		t.Fatal(err)
	}
	results, err := runOracle(context.Background(), out, []string{"trio"})
	if err != nil || len(results) != 0 {
		t.Fatalf("results %v, err %v, want none", results, err)
	}
}
