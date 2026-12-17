package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeHost answers each run from the file of the tree's responses directory
// the run's state names: caller, unread or consumer where the check's file is
// in the tree, order-b where the configuration lists b first, else base. A
// response's first line is the exit code, the rest the report on stdout; the
// .err file beside it is the run's stderr.
const fakeHost = `#!/bin/bash
state=base
if [ -n "$(find . -path ./responses -prune -o -name zz_metamorphic_caller.go -print)" ]; then state=caller
elif [ -f c/zz_metamorphic_unread.go ]; then state=consumer
elif [ -n "$(find . -path ./responses -prune -o -name zz_metamorphic_unread.go -print)" ]; then state=unread
elif tr -d ' \n' <deadset.json | grep -q '"configurations":\["b"'; then state=order-b
fi
[ -f "responses/$state" ] || state=base
[ -f "responses/$state.err" ] && cat "responses/$state.err" >&2
tail -n +2 "responses/$state"
exit "$(head -1 "responses/$state")"
`

const fakeBase = `{"findings": [
 {"code": "DS1001", "language": "go", "confidence": "certain", "fixability": "deletable",
  "symbol": {"ref": "go://example.com/t#dead", "kind": "function", "name": "dead"}, "position": {"path": "main.go", "line": 5, "column": 6}},
 {"code": "DS1001", "language": "go", "confidence": "certain", "fixability": "deletable",
  "symbol": {"ref": "go://example.com/t/lib#Unused", "kind": "function", "name": "Unused"}, "position": {"path": "lib/lib.go", "line": 4, "column": 6}}
], "notes": [], "type_error_skips": [], "consumers": {"declared": 1, "loaded": [{"id": "example.com/c"}], "unavailable": []}}`

// seedMetamorphic lays out a measurement of one Go corpus fixture whose head
// is fakeHost, answering with responses (base where a state has none).
func seedMetamorphic(t *testing.T, responses map[string]string) *metamorphic {
	t.Helper()
	out := t.TempDir()
	tree := filepath.Join(out, "tree")
	files := map[string]string{
		"options":           "--target=t\n--config=" + filepath.Join(tree, "deadset.json") + "\n--scope=" + filepath.Join(tree, "scope.json") + "\n",
		"deadset.json":      `{"analysis": {"configurations": ["a", "b"]}}`,
		"scope.json":        `{"consumers": [{"path": "c"}]}`,
		"t/go.mod":          "module example.com/t\n",
		"t/main.go":         "package main\n\nimport \"example.com/t/lib\"\n\nfunc dead() {}\n\nfunc main() { lib.Live() }\n",
		"t/lib/lib.go":      "package lib\n\nfunc Live() {}\n\nfunc Unused() {}\n",
		"c/go.mod":          "module example.com/c\n",
		"t/examples/go.mod": "module example.com/t/examples\n\nrequire example.com/t v0.0.0\n",
		"t/other/go.mod":    "module example.com/t/other\n",
		"c/c.go":            "package c\n\nimport \"example.com/t/lib\"\n\nvar _ = lib.Unused\n",
		"responses/base":    "1\n" + fakeBase,
	}
	for state, body := range responses {
		files["responses/"+state] = body
	}
	for name, content := range files {
		p := filepath.Join(tree, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, p, content)
	}
	if err := os.MkdirAll(filepath.Join(out, "head", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "head", "bin", "deadset"), []byte(fakeHost), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(out, "defaults", "corpus", "fx", "go")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "head.json"), fakeBase)
	write(t, filepath.Join(dir, "head.exit"), "1\n")
	write(t, filepath.Join(dir, "target"), tree+"\nt\ncorpus\n")
	return &metamorphic{out: out, side: headSide, form: formStdout, callers: 1, packages: 1}
}

// Each check fails where the mutated run crashes, says nothing of the
// reading it lost, or changes what the property forbids, and passes where
// the run answers as the property says or refuses with a setup failure.
func TestTheMetamorphicJudgesCatchCrashesAndSilentLosses(t *testing.T) {
	without := func(drop string) string {
		return "1\n" + strings.Replace(fakeBase, drop, "", 1)
	}
	deadFinding := `
 {"code": "DS1001", "language": "go", "confidence": "certain", "fixability": "deletable",
  "symbol": {"ref": "go://example.com/t#dead", "kind": "function", "name": "dead"}, "position": {"path": "main.go", "line": 5, "column": 6}},`
	skip := strings.Replace(fakeBase, `"type_error_skips": []`, `"type_error_skips": [{"path": "zz_metamorphic_unread.go", "line": 3, "message": "x"}]`, 1)
	unavailable := strings.Replace(strings.Replace(fakeBase, `"unavailable": []`, `"unavailable": [{"id": "example.com/c", "role": "consumer", "reason": "r"}]`, 1),
		`"certain", "fixability": "deletable",
  "symbol": {"ref": "go://example.com/t/lib#Unused"`, `"probable", "fixability": "deletable",
  "symbol": {"ref": "go://example.com/t/lib#Unused"`, 1)
	dropped := func(module, confidence string) string {
		return "1\n" + strings.Replace(strings.Replace(fakeBase, `"notes": []`, `"notes": [{"kind": "module-not-loaded", "path": "`+module+`", "message": "m"}]`, 1),
			`"findings": [`, `"findings": [
 {"code": "DS1001", "language": "go", "confidence": "`+confidence+`", "fixability": "deletable",
  "symbol": {"ref": "go://example.com/t/lib#Live", "kind": "function", "name": "Live"}, "position": {"path": "lib/lib.go", "line": 3, "column": 6}},`, 1)
	}
	reordered := "1\n" + strings.Replace(fakeBase, `"notes": [], "type_error_skips": []`, `"type_error_skips": [], "notes": []`, 1)
	for name, c := range map[string]struct {
		responses map[string]string
		want      map[string]string
	}{
		"answering as the properties say": {
			map[string]string{"caller": without(deadFinding), "unread": "1\n" + skip, "consumer": "1\n" + unavailable, "order-b": "1\n" + fakeBase},
			map[string]string{"order configurations": verdictPass, "order languages": verdictInapplicable, checkCaller: verdictPass, checkUnread: verdictPass, checkConsumer: verdictPass},
		},
		"crashing": {
			map[string]string{"caller": "2\n", "unread": "2\n", "consumer": "2\n", "order-b": "2\n"},
			map[string]string{"order configurations": verdictFail, checkCaller: verdictFail, checkUnread: verdictFail, checkConsumer: verdictFail},
		},
		"refusing with a setup failure": {
			map[string]string{"unread": "3\n", "unread.err": "setup failure: unreadable-source: x\n", "consumer": "3\n", "consumer.err": "setup failure: missing-consumer: c\n"},
			map[string]string{checkUnread: verdictPass, checkConsumer: verdictPass},
		},
		"refusing as a product fault": {
			map[string]string{"unread": "3\n", "unread.err": "run failure: product-fault: x\n", "consumer": "3\n", "consumer.err": "run failure: product-fault: x\n"},
			map[string]string{checkUnread: verdictFail, checkConsumer: verdictFail},
		},
		"answering as if nothing were lost": {
			map[string]string{"order-b": reordered},
			map[string]string{"order configurations": verdictFail, checkCaller: verdictFail, checkUnread: verdictFail, checkConsumer: verdictFail},
		},
		"dropping a module": {
			map[string]string{"unread": dropped("examples", "possible")},
			map[string]string{checkUnread: verdictPass},
		},
		"dropping a module and adding a certain finding": {
			map[string]string{"unread": dropped("examples", "certain")},
			map[string]string{checkUnread: verdictFail},
		},
		"a note naming a module directory with no go.mod": {
			map[string]string{"unread": dropped("missing", "possible")},
			map[string]string{checkUnread: verdictFail},
		},
		"dropping a module and adding what it does not build against": {
			map[string]string{"unread": dropped("other", "possible")},
			map[string]string{checkUnread: verdictFail},
		},
		"losing a consumer and adding what it does not name": {
			map[string]string{"consumer": "1\n" + strings.Replace(unavailable, `"findings": [`, `"findings": [
 {"code": "DS1001", "language": "go", "confidence": "probable", "fixability": "deletable",
  "symbol": {"ref": "go://example.com/t/lib#Live", "kind": "function", "name": "Live"}, "position": {"path": "lib/lib.go", "line": 3, "column": 6}},`, 1)},
			map[string]string{checkConsumer: verdictFail},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := seedMetamorphic(t, c.responses)
			results, err := m.checkTarget(context.Background(), "corpus/fx/go")
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]metamorphicResult{}
			for _, r := range results {
				got[r.check] = r
			}
			for check, want := range c.want {
				if r, ok := got[check]; !ok || r.verdict != want {
					t.Errorf("%s: %+v, want %s", check, r, want)
				}
			}
		})
	}
}

// The unread check breaks a package that alone calls a live declaration, and
// a caller is written for a reported variable as for a function.
func TestTheWitnessesAreChosenForTheirProperty(t *testing.T) {
	m := seedMetamorphic(t, nil)
	tree, err := readTargetTree(filepath.Join(m.out, "defaults", "corpus", "fx", "go"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := decodeObject([]byte(fakeBase))
	if err != nil {
		t.Fatal(err)
	}
	callers, err := soleCallers(filepath.Join(tree.root, "t"), report, 2)
	if err != nil || len(callers) != 1 || callers[0] != filepath.Join(tree.root, "t") {
		t.Fatalf("sole callers %v, %v, want the main package alone", callers, err)
	}
	write(t, filepath.Join(tree.root, "t", "v.go"), "package main\n\nvar spare = 1\n")
	variable := map[string]any{"findings": []any{map[string]any{
		"language": "go", "fixability": fixabilityDeletable, "symbol": map[string]any{"ref": "go://example.com/t#spare", "kind": "variable", "name": "spare"},
		"position": map[string]any{"path": "v.go"},
	}}}
	if got := callerCandidates(tree, variable, 1); len(got) != 1 {
		t.Fatalf("candidates %v, want the variable", got)
	}
}

// A set whose every target leaves a property inapplicable fails that
// property, and the order check reverses each list on its own.
func TestEveryPropertyNeedsAWitnessAndEachOrderIsItsOwn(t *testing.T) {
	results := []metamorphicResult{{verdict: verdictInapplicable, check: checkCaller}, {verdict: verdictPass, check: checkUnread}}
	if got := witnessesOf(setFleet, "fleet/marotte").missing(results); len(got) != 1 || got[0].check != checkCaller || got[0].target != "fleet/marotte" {
		t.Fatalf("missing %v, want the caller check of marotte", got)
	}
	if got := witnessesOf(setFleet, "fleet/web-terminal-ui"); got.scope != "" {
		t.Fatalf("witnesses %v, want none for a fleet target of another language", got)
	}
	if got := witnessesOf(setCorpus, "corpus/fx/go"); got.scope != "" {
		t.Fatalf("witnesses %v, want none for one fixture", got)
	}
	path := filepath.Join(t.TempDir(), "deadset.json")
	write(t, path, `{"analysis": {"configurations": ["a", "b"], "languages": ["go", "ts"]}}`)
	config, reversed, err := reversedConfig(path, "languages")
	analysis := asObject(config["analysis"])
	if err != nil || !reversed || analysis["languages"].([]any)[0] != "ts" || analysis["configurations"].([]any)[0] != "a" {
		t.Fatalf("config %v, %v, %v, want the languages alone reversed", config, reversed, err)
	}
}

// An oracle false dead blocks: no line of the list holds one.
func TestTheKnownFailureListRefusesAFalseDead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known-failures.tsv")
	write(t, path, "oracle\tfalse-dead\tdefaults\tcorpus/a/go\tc-1\tr\tledger row z\n")
	if _, err := readKnown(path, toolOracle); err == nil || !strings.Contains(err.Error(), "false dead") {
		t.Fatalf("err %v, want the false dead refused", err)
	}
}

// A failure must be listed, and a listed failure of a checked target must
// happen as listed; an entry of a target the run did not check is no
// problem of it.
func TestTheKnownFailureListMatchesExactly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known-failures.tsv")
	write(t, path, "# reason last\n"+
		"metamorphic\tfail\tconsumer\tcorpus/a/go\tconsumer c unread: no report\tledger row x\n"+
		"metamorphic\tfail\tcaller\tcorpus/b/go\ta caller of r: its finding stays\tledger row y\n"+
		"oracle\tunjudged\tdefaults\tcorpus/a/go\tc-1\tr\tledger row z\n")
	listed := "fail\tconsumer\tcorpus/a/go\tconsumer c unread: no report"
	for name, c := range map[string]struct {
		failures, checked []string
		want              int
	}{
		"listed":            {[]string{listed}, []string{"corpus/a/go"}, 0},
		"other unchecked":   {[]string{listed}, []string{"corpus/a/go", "corpus/c/go"}, 0},
		"stale":             {nil, []string{"corpus/a/go"}, 1},
		"changed":           {[]string{listed + " at certain"}, []string{"corpus/a/go"}, 2},
		"unlisted":          {[]string{listed, "fail\torder languages\tcorpus/c/go\tanother report"}, []string{"corpus/a/go", "corpus/c/go"}, 1},
		"listed, checked b": {[]string{listed}, []string{"corpus/a/go", "corpus/b/go"}, 1},
	} {
		problems, err := reconcileKnown(path, toolMetamorphic, c.failures, c.checked)
		if err != nil || len(problems) != c.want {
			t.Errorf("%s: problems %v, %v, want %d", name, problems, err, c.want)
		}
	}
	if problems, err := reconcileKnown(path, toolOracle, nil, []string{"corpus/a/go"}); err != nil || len(problems) != 1 || !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, "stale") }) {
		t.Errorf("oracle: problems %v, %v, want the stale entry", problems, err)
	}
	for _, tool := range []string{toolOracle, toolMetamorphic} {
		if _, err := readKnown("known-failures.tsv", tool); err != nil {
			t.Errorf("the committed list: %v", err)
		}
	}
	write(t, path, "metamorphic\tfail\tcaller\tcorpus/b/go\tno reason\n")
	if _, err := reconcileKnown(path, toolMetamorphic, nil, nil); err == nil {
		t.Error("a line without a reason column read, want it refused")
	}
}
