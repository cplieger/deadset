package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// The oracle passes each true unit, joint deletions included, and catches
// each seeded false dead: a deletion that breaks the build, one only a
// consumer of a library sees, one only another configuration's build sees,
// and a schema type its regenerated bindings lose.
func TestTheOracleCatchesTheSeededFalseDeadOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and tests seven modules")
	}
	for fixture, want := range map[string]struct{ verdict, by string }{
		"chain": {"pass", "go test"}, "shared-helper": {"pass", "go build"}, "proto-joint": {"pass", "go generate"},
		"false-dead": {"false-dead", ".: go build"}, "consumer-only": {"false-dead", "a consumer loses .#Exported"},
		"windows-caller": {"false-dead", ".: go vet windows-amd64"}, "proto-generated": {"false-dead", ".: go build"},
	} {
		t.Run(fixture, func(t *testing.T) {
			results, err := runOracle(context.Background(), seedOracle(t, fixture), []string{"trio"})
			if err != nil {
				t.Fatal(err)
			}
			if len(results) != 1 {
				t.Fatalf("results %v, want one unit", results)
			}
			if results[0].verdict != want.verdict || !strings.Contains(results[0].detail, want.by) {
				t.Fatalf("verdict %s (%s), want %s by %s", results[0].verdict, results[0].detail, want.verdict, want.by)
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
	if units := changedUnits("defaults", "t", before, before, nil); len(units) != 0 {
		t.Fatalf("units %v, want none for identical reports", units)
	}
	units := changedUnits("defaults", "t", before, after, nil)
	if len(units) != 1 || units[0].component != "c-1" || units[0].refs() != "a,bb" {
		t.Fatalf("units %v, want c-1 with a and bb", units)
	}
}

// deleteIn writes files into a fresh directory, deletes the findings'
// subjects there, and returns the error and what is left of each file.
func deleteIn(t *testing.T, files map[string]string, findings ...map[string]any) (map[string]string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		write(t, filepath.Join(dir, name), content)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	err = deleteUnit(root, findings)
	left := map[string]string{}
	for name := range files {
		if data, readErr := os.ReadFile(filepath.Join(dir, name)); readErr == nil {
			left[name] = string(data)
		}
	}
	return left, err
}

func subjectAt(path string, line, column, end int) map[string]any {
	return map[string]any{
		"symbol":   map[string]any{"ref": fmt.Sprintf("%s:%d", path, line)},
		"position": map[string]any{"path": path, "line": json.Number(strconv.Itoa(line)), "column": json.Number(strconv.Itoa(column)), "end_line": json.Number(strconv.Itoa(end))},
	}
}

// A Go subject goes by its declaration, so a neighbour on the same line, a
// grouped spec and a struct field each go alone.
func TestDeleteUnitRemovesExactlyTheGoDeclarationsNamed(t *testing.T) {
	src := "package p\n\nimport \"strings\"\n\nfunc A() {}; func B() string { return strings.ToUpper(\"b\") }\n\nvar (\n\tX = 1\n\tY = 2\n)\n\ntype T struct {\n\tKept int\n\tGone int // a comment\n}\n"
	left, err := deleteIn(t, map[string]string{"p.go": src}, subjectAt("p.go", 5, 19, 5), subjectAt("p.go", 9, 2, 9), subjectAt("p.go", 14, 2, 14))
	if err != nil {
		t.Fatal(err)
	}
	got := left["p.go"]
	for _, kept := range []string{"func A() {}", "X = 1", "Kept int"} {
		if !strings.Contains(got, kept) {
			t.Errorf("left %q, want %q kept", got, kept)
		}
	}
	for _, gone := range []string{"func B", "Y = 2", "Gone", "strings"} {
		if strings.Contains(got, gone) {
			t.Errorf("left %q, want %q gone", got, gone)
		}
	}
	left, err = deleteIn(t, map[string]string{"p.go": src}, subjectAt("p.go", 8, 2, 8), subjectAt("p.go", 9, 2, 9))
	if err != nil || strings.Contains(left["p.go"], "var") {
		t.Fatalf("left %q, %v, want the whole group gone", left["p.go"], err)
	}
}

// A file subject holding a member subject removes the file; a span past the
// end, a position naming no declaration, one name of several and a shared
// line of another language judge nothing.
func TestDeleteUnitMergesNestedSpansAndRefusesWhatItCannotEditExactly(t *testing.T) {
	left, err := deleteIn(t, map[string]string{"a.ts": "export const a = 1;\nexport function f() {}\n"}, subjectAt("a.ts", 2, 17, 2), subjectAt("a.ts", 1, 1, 2))
	if err != nil || len(left) != 0 {
		t.Fatalf("left %v, %v, want the file removed", left, err)
	}
	left, err = deleteIn(t, map[string]string{"a.ts": "const a = 1;\nexport function f() {\n}\nconst b = 2;\n"}, subjectAt("a.ts", 2, 17, 3), subjectAt("a.ts", 3, 1, 3))
	if err != nil || left["a.ts"] != "const a = 1;\nconst b = 2;\n" {
		t.Fatalf("left %q, %v, want the overlapping spans merged", left["a.ts"], err)
	}
	for name, c := range map[string]struct {
		file    map[string]string
		finding map[string]any
	}{
		"past the end":         {map[string]string{"a.ts": "x\n"}, subjectAt("a.ts", 1, 1, 3)},
		"no declaration":       {map[string]string{"p.go": "package p\n\nfunc A() {}\n"}, subjectAt("p.go", 3, 1, 3)},
		"one of several names": {map[string]string{"p.go": "package p\n\nvar X, Y = 1, 2\n"}, subjectAt("p.go", 3, 5, 3)},
		"shared line":          {map[string]string{"a.ts": "const a = 1; export function f() {}\nconst b = 2;\n"}, subjectAt("a.ts", 1, 21, 1)},
		"outside the target":   {map[string]string{"a.ts": "x\n"}, subjectAt("../a.ts", 1, 1, 1)},
	} {
		if _, err := deleteIn(t, c.file, c.finding); !errors.Is(err, errNoEdit) {
			t.Errorf("%s: err %v, want no exact edit", name, err)
		}
	}
}

// A copy keeps a link inside the tree and refuses one that leaves it.
func TestCopyTreeRefusesALinkOutOfTheTree(t *testing.T) {
	from := t.TempDir()
	write(t, filepath.Join(from, "a.txt"), "a")
	if err := os.Symlink("a.txt", filepath.Join(from, "inside")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(context.Background(), from, filepath.Join(t.TempDir(), "copy")); err != nil {
		t.Fatalf("copy with an inward link: %v", err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(from, "outside")); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(context.Background(), from, filepath.Join(t.TempDir(), "copy")); !errors.Is(err, errOutwardLink) {
		t.Fatalf("err %v, want the outward link refused", err)
	}
}

// A tree with a link out of it, a tree whose only check fails unmodified, and
// a schema edit in a tree that does not regenerate its bindings leave their
// unit unjudged, which fails the oracle.
func TestAnUnjudgedUnitFailsTheOracle(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the go tool")
	}
	linked := seedOracle(t, "chain")
	if err := os.Symlink(t.TempDir(), filepath.Join(linked, "tree", "out")); err != nil {
		t.Fatal(err)
	}
	broken := seedOracle(t, "chain")
	write(t, filepath.Join(broken, "tree", "broken.go"), "package main\n\nvar _ int = \"no\"\n")
	unregenerated := seedOracle(t, "proto-joint")
	if err := os.Remove(filepath.Join(unregenerated, "tree", "pb", "doc.go")); err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"outward link": linked, "failing control": broken, "no regeneration": unregenerated} {
		results, err := runOracle(context.Background(), out, []string{"trio"})
		if err != nil || len(results) != 1 || results[0].verdict != verdictUnjudged {
			t.Fatalf("%s: results %v, err %v, want one unjudged unit", name, results, err)
		}
	}
}

// A capped report's unit is completed from the full leg's report, and is
// unjudged where no report lists every member.
func TestACappedUnitTakesItsMembersFromTheFullLeg(t *testing.T) {
	member := func(ref string) map[string]any {
		return map[string]any{
			"symbol": map[string]any{"ref": ref}, "fixability": fixabilityDeletable, "configurations": []any{"linux-amd64"},
			"component": map[string]any{"id": "deadset/c-1", "symbol_count": json.Number("2")},
		}
	}
	capped := map[string]any{"findings": []any{member("a")}}
	full := map[string]any{"findings": []any{member("a"), member("b")}}
	none := map[string]any{"findings": []any{}}
	if units := changedUnits("cap1", "t", none, capped, full); len(units) != 1 || units[0].refs() != "a,b" || units[0].missing != "" {
		t.Fatalf("units %+v, want one unit of a and b", units)
	}
	if units := changedUnits("cap1", "t", none, capped, nil); len(units) != 1 || units[0].missing == "" {
		t.Fatalf("units %+v, want one unit missing a member", units)
	}
}

// A unit held in a configuration other than the native build vets the
// module under it, and two legs giving one edit judge it once.
func TestConfigurationsReplayAndOneEditJudgesOnce(t *testing.T) {
	commands := goCommands(".", []configuration{{ID: "linux-amd64", OS: "linux", Arch: "amd64"}, {ID: "windows-amd64", OS: "windows", Arch: "amd64"}})
	if len(commands) != 4 || commands[3].name != "go vet windows-amd64" || !slices.Contains(commands[3].env, "GOOS=windows") {
		t.Fatalf("commands %+v, want the windows vet added", commands)
	}
	u := unit{target: "t", findings: []map[string]any{subjectAt("a.go", 1, 6, 1)}}
	v := unit{target: "t", leg: "possible", findings: []map[string]any{subjectAt("a.go", 1, 6, 1)}}
	if u.edit() != v.edit() {
		t.Fatalf("edits %q and %q, want one", u.edit(), v.edit())
	}
}

// An npm package runs only the scripts its package.json names.
func TestNpmCommandsRunOnlyTheNamedScripts(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "package.json"), `{"scripts": {"test": "node test.js"}}`)
	commands, err := npmCommands(filepath.Join(dir, "package.json"), ".")
	if err != nil || len(commands) != 1 || commands[0].name != "npm test" {
		t.Fatalf("commands %+v, %v, want npm test alone", commands, err)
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
	if p := judgeConsumer(before, report(f("subject", "probable", "deletable"), f("other", "possible", "deletable"), f("new", "probable", "manual")), map[string]bool{"subject": true, "new": true}); len(p) != 0 {
		t.Fatalf("problems %v, want none when what changes is probable", p)
	}
	if p := judgeConsumer(before, report(f("subject", "certain", "deletable"), f("other", "possible", "deletable"), f("new", "certain", "manual")), map[string]bool{"subject": true, "new": true}); len(p) != 1 || !strings.Contains(p[0], "at certain") {
		t.Fatalf("problems %v, want the certain addition named", p)
	}
	if p := judgeConsumer(before, report(f("subject", "certain", "deletable"), f("other", "possible", "deletable"), f("new", "probable", "manual")), map[string]bool{"subject": true}); len(p) != 1 || !strings.Contains(p[0], "does not name") {
		t.Fatalf("problems %v, want the addition the consumer does not name", p)
	}
	// Any finding of the subject's declaration staying breaks the caller
	// rule, whatever its code.
	other := report(f("subject", "certain", "deletable"))
	other["findings"].([]any)[0].(map[string]any)["code"] = "DS1102"
	if p := judgeCaller(before, other, subject); !slices.Contains(p, "its finding stays") {
		t.Fatalf("problems %v, want the staying finding of another code named", p)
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

// A side that wrote no report holds no finding: every unit of the head's
// report is judged against it, so a report that follows a refusal cannot
// advertise a false dead unchecked.
func TestAReportAfterARefusalHasEveryUnitJudged(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and tests one module")
	}
	out := seedOracle(t, "false-dead")
	dir := filepath.Join(out, "defaults", "seeded", "false-dead")
	if err := os.Remove(filepath.Join(dir, "trio.json")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "trio.exit"), "3\n")
	results, err := runOracle(context.Background(), out, []string{"trio"})
	if err != nil || len(results) != 1 || results[0].verdict != verdictFalseDead {
		t.Fatalf("results %v, err %v, want the seeded false dead", results, err)
	}
}

// A Go library's surface is each exported name of its importable packages,
// with the exported members of its types; a main package, an internal one
// and a nested module are no part of it.
func TestGoSurfaceNamesWhatAConsumerCanImport(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"sub", "internal/i", "cmd/c", "nested"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(dir, "go.mod"), "module example.com/m\n")
	write(t, filepath.Join(dir, "m.go"), "package m\n\nfunc F() {}\nfunc g() {}\n\ntype T struct {\n\tA int\n\tb int\n}\n\nfunc (*T) M() {}\n\nvar V, w = 1, 2\n")
	write(t, filepath.Join(dir, "m_test.go"), "package m\n\nfunc TestOnly() {}\n")
	write(t, filepath.Join(dir, "sub", "s.go"), "package sub\n\ntype I interface{ Do() }\n")
	write(t, filepath.Join(dir, "internal", "i", "i.go"), "package i\n\nfunc Hidden() {}\n")
	write(t, filepath.Join(dir, "cmd", "c", "c.go"), "package main\n\nfunc Main() {}\n")
	write(t, filepath.Join(dir, "nested", "go.mod"), "module example.com/nested\n")
	write(t, filepath.Join(dir, "nested", "n.go"), "package nested\n\nfunc N() {}\n")
	got, err := goSurface(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := ".#F\n.#T\n.#T.A\n.#T.M\n.#V\nsub#I\nsub#I.Do\n"; string(got) != want {
		t.Fatalf("surface %q, want %q", got, want)
	}
	if lost := lostNames(got, []byte(".#F\n.#T\n.#V\nsub#I\nsub#I.Do\n")); !slices.Equal(lost, []string{".#T.A", ".#T.M"}) {
		t.Fatalf("lost %v, want the two members", lost)
	}
}

// An npm library's surface is each export of the entries its package.json
// names, with the public members of its classes; a private package has no
// consumer leg.
func TestNpmSurfaceNamesTheEntriesExports(t *testing.T) {
	modules, err := filepath.Abs(filepath.Join("..", "..", "internal", "frontends", "js", "npm", "node_modules"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(modules, "typescript")); err != nil {
		t.Skip("the worker package's dependencies are not installed")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "package.json"), `{"name": "p", "exports": {".": "./index.ts", "./extra": {"types": "./extra.ts"}}}`)
	write(t, filepath.Join(dir, "index.ts"), "export function f() {}\nexport class C {\n  m() {}\n  private p = 1;\n}\nexport { g as h } from \"./extra.ts\";\n")
	write(t, filepath.Join(dir, "extra.ts"), "export function g() {}\nfunction local() {}\n")
	commands, err := surfaceCommands(dir, map[string]bool{"ts": true})
	if err != nil || len(commands) != 1 {
		t.Fatalf("commands %+v, %v, want one consumer leg", commands, err)
	}
	got, err := commands[0].run(context.Background(), dir, []string{"PATH=" + os.Getenv("PATH"), "NODE_PATH=" + modules})
	if err != nil {
		t.Fatalf("%v: %s", err, got)
	}
	if want := ".#C\n.#C.m\n.#f\n.#h\n./extra#g\n"; string(got) != want {
		t.Fatalf("surface %q, want %q", got, want)
	}
	write(t, filepath.Join(dir, "package.json"), `{"name": "p", "private": true}`)
	if commands, err := surfaceCommands(dir, map[string]bool{"ts": true}); err != nil || len(commands) != 0 {
		t.Fatalf("commands %+v, %v, want none for a private package", commands, err)
	}
}

// A report's library languages come from its target kind, or per language
// where the kinds are mixed.
func TestLibraryLanguagesReadTheTargetKind(t *testing.T) {
	if got := libraryLanguages(map[string]any{"target": map[string]any{"kind": "application"}}); len(got) != 0 {
		t.Fatalf("languages %v, want none for an application", got)
	}
	mixed := map[string]any{"target": map[string]any{"kind": "mixed", "language_kinds": map[string]any{"go": "library", "ts": "application"}}}
	if got := libraryLanguages(mixed); !got["go"] || got["ts"] {
		t.Fatalf("languages %v, want go alone", got)
	}
}
