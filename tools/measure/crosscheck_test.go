package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// crossCheck writes rows as out's trio TSV and runs report-diff.py --check on
// it, returning its output.
func crossCheck(t *testing.T, out string, rows []row) string {
	t.Helper()
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatalf("report-diff.py needs python3: %v", err)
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
	got, err := exec.CommandContext(t.Context(), python, "-I", "report-diff.py", "--check", out, "--against", "trio").Output()
	if failed := (*exec.ExitError)(nil); err != nil && !errors.As(err, &failed) {
		t.Fatal(err)
	}
	return string(got)
}

// seededEdit is the edit of the seeded case name.
func seededEdit(t *testing.T, name string) func(t *testing.T, dir string) {
	t.Helper()
	for _, c := range seededCases {
		if c.name == name {
			return c.edit
		}
	}
	t.Fatalf("no seeded case %q", name)
	return nil
}

func agrees(output string) bool {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	last := lines[len(lines)-1]
	return strings.HasPrefix(last, "report-diff check: trio sha256:") && strings.HasSuffix(last, ", 0 problems")
}

// report-diff.py --check, which pairs no finding, agrees with the rows of
// every seeded case and of a publication across the minimum.
func TestTheCrossCheckAgreesWithTheRows(t *testing.T) {
	for _, tc := range seededCases {
		t.Run(tc.name, func(t *testing.T) {
			out := seedCase(t, tc.name, tc.edit)
			rows, err := compareOut(out, "trio")
			if err != nil {
				t.Fatal(err)
			}
			reconcile(rows, trioSide, nil, nil)
			if got := crossCheck(t, out, rows); !agrees(got) {
				t.Fatalf("report-diff.py --check:\n%s", got)
			}
		})
	}
}

// A row the comparison got wrong is a problem of the cross-check: a raise
// written as a change, a publication across the minimum written as new, a
// difference with no row, and a row naming no finding.
func TestTheCrossCheckNamesAWrongRow(t *testing.T) {
	retag := func(from, to string) func([]row) []row {
		return func(rows []row) []row {
			for i := range rows {
				if rows[i].Class == from {
					rows[i].Class = to
				}
			}
			return rows
		}
	}
	for _, tc := range []struct {
		name   string
		seed   func(t *testing.T) string
		tamper func([]row) []row
		want   string
	}{
		{"a raise written as a change", func(t *testing.T) string {
			return seedCase(t, "raised confidence", seededEdit(t, "raised confidence"))
		}, retag(classRaised, classChanged), "a raised confidence has no raised row"},
		{"a promotion written as new", func(t *testing.T) string {
			out, dirs := seedLegs(t, legDefaults, legPossible)
			editJSON(t, filepath.Join(dirs[legDefaults], "trio.json"), func(d map[string]any) { atPossible(d); withhold(d) })
			for _, s := range []string{"trio", "head"} {
				editJSON(t, filepath.Join(dirs[legPossible], s+".json"), atPossible)
			}
			editJSON(t, filepath.Join(dirs[legDefaults], "head.json"), atPossible)
			return out
		}, retag(classRaised, classNew), "no raised row names it"},
		{"a difference with no row", func(t *testing.T) string {
			return seedCase(t, "severity", seededEdit(t, "severity"))
		}, func(rows []row) []row {
			return slices.DeleteFunc(rows, func(r row) bool { return strings.HasPrefix(r.Subject, "finding ") })
		}, "no row names it"},
		{"a row naming no finding", func(t *testing.T) string {
			out, _ := seedLegs(t, legDefaults, legPossible)
			return out
		}, func(rows []row) []row {
			return append(rows, row{Leg: legDefaults, Target: "seeded/target", Subject: `finding ["ts://x#y","DS1002","x.ts"] appeared`, N: 1, Class: classNew})
		}, "names no published declaration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := tc.seed(t)
			rows, err := compareOut(out, "trio")
			if err != nil {
				t.Fatal(err)
			}
			if got := crossCheck(t, out, tc.tamper(rows)); agrees(got) || !strings.Contains(got, tc.want) {
				t.Fatalf("report-diff.py --check:\n%s\nwant a problem naming %q", got, tc.want)
			}
		})
	}
}

// A verdict takes the cross-check only of the TSV as it is now, and only
// where it found no problem.
func TestAVerdictTakesOnlyTheCrossCheckOfItsTSV(t *testing.T) {
	out := t.TempDir()
	tsv := []byte(tsvHeader + "\n")
	write(t, filepath.Join(out, "trio.tsv"), string(tsv))
	name := filepath.Join(out, "report-diff.trio.txt")
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(tsv))
	for _, tc := range []struct {
		name, text string
		pass       bool
	}{
		{"missing", "", false},
		{"another TSV", "report-diff check: trio sha256:" + strings.Repeat("0", 64) + " 1 declarations, 0 problems\n", false},
		{"a problem", "defaults\tt\tr\tx\nreport-diff check: trio " + digest + " 1 declarations, 1 problems\n", false},
		{"agreed", "report-diff check: trio " + digest + " 1 declarations, 0 problems\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_ = os.Remove(name)
			if tc.text != "" {
				write(t, name, tc.text)
			}
			problems, err := checkCrossCheck(out, "trio")
			if err != nil {
				t.Fatal(err)
			}
			if (len(problems) == 0) != tc.pass {
				t.Fatalf("problems %v, want pass %v", problems, tc.pass)
			}
		})
	}
}
