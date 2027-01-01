package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/vocab"
	"golang.org/x/mod/modfile"
)

// explainWith runs explain over target with c's front ends.
func explainWith(t *testing.T, c *command, target string, args ...string) analyzeRun {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := c.dispatch(append([]string{"explain", "--target=" + target}, args...), &stdout, &stderr)
	return analyzeRun{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

// A live declaration is explained by the path from its seed, and a dead one
// by the finding that reports it.
func TestExplainGivesThePathOfALiveDeclarationAndTheFindingOfADeadOne(t *testing.T) {
	t.Parallel()
	dir := programAt(t, nil)
	live := explainWith(t, &command{frontEnds: goOnly}, dir, "go://example.com/app#used")
	if live.code != vocab.ExitClean {
		t.Fatalf("exit %d; stderr %s", live.code, live.stderr)
	}
	for _, want := range []string{
		"symbol: go://example.com/app#used\nanswer: live\n",
		"declaration: go function at main.go:5:6\n",
		"  holds: reached at caller\n  step: reached at caller by reference, from go://example.com/app#main\n  seed: reached at caller by main\n",
		"findings: none\n",
	} {
		if !strings.Contains(live.stdout, want) {
			t.Errorf("stdout = %q, want %q", live.stdout, want)
		}
	}
	dead := explainWith(t, &command{frontEnds: goOnly}, dir, "go://example.com/app#spare")
	if dead.code != vocab.ExitClean || !strings.Contains(dead.stdout, "answer: dead\n") ||
		!strings.Contains(dead.stdout, "  holds: nothing\n") || !strings.Contains(dead.stdout, "finding: DS1002 unused-unexported at main.go:7:6, certain\n") {
		t.Errorf("exit %d, stdout %q", dead.code, dead.stdout)
	}
}

// A finding a dial keeps out of the report is named with the dial.
func TestExplainNamesWhatWithholdsAFinding(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{"deadset.json": `{"target": {"kind": "application"}, "severity": {"DS1002": "allow"}}`})
	got := explainWith(t, &command{frontEnds: goOnly}, dir, "go://example.com/app#spare")
	if got.code != vocab.ExitClean || !strings.Contains(got.stdout, "withheld: DS1002, certain, by severity allow\n") {
		t.Errorf("exit %d, stdout %q, stderr %s", got.code, got.stdout, got.stderr)
	}
}

// What an exemption rests on is named with its place, a test file's evidence apart.
func TestExplainNamesTheEvidenceOfAnExemption(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{
		"row.go":      "package main\n\nimport \"encoding/json\"\n\ntype row struct{ ID, Note int }\n\nfunc init() { _, _ = json.Marshal(row{ID: 1, Note: 2}) }\n\ntype shown struct{ Name string }\n",
		"row_test.go": "package main\n\nimport (\n\t\"encoding/json\"\n\t\"testing\"\n)\n\nfunc TestShown(t *testing.T) { _, _ = json.Marshal(shown{Name: \"a\"}) }\n",
	})
	for ref, want := range map[string]string{
		"row.ID":     "kept: field at row.go:5:18, encoding-reflection, passed to encoding/json.Marshal at row.go:7:35\n",
		"shown.Name": "tested: field at row.go:9:20, encoding-reflection, passed to encoding/json.Marshal at row_test.go:8:52\n",
	} {
		got := explainWith(t, &command{frontEnds: goOnly}, dir, "go://example.com/app#"+ref)
		if got.code != vocab.ExitClean || !strings.Contains(got.stdout, want) {
			t.Errorf("exit %d, stdout %q, want %q", got.code, got.stdout, want)
		}
	}
}

// An exemption whose holder is dead keeps nothing, so no evidence is named for it.
func TestExplainNamesNoEvidenceOfADeadHolder(t *testing.T) {
	t.Parallel()
	body := "() int {\n\tconst (\n\t\tfirst = iota\n\t\tsecond = iota\n\t)\n\treturn second\n}\n"
	dir := programAt(t, map[string]string{
		"group.go": "package main\n\nfunc init() { _ = lives() }\n\nfunc lives" + body + "\nfunc dead" + body,
	})
	for ref, named := range map[string]bool{"lives": true, "dead": false} {
		got := explainWith(t, &command{frontEnds: goOnly}, dir, "go://example.com/app#"+ref)
		if got.code != vocab.ExitClean || strings.Contains(got.stdout, "kept: constant at group.go:") != named {
			t.Errorf("%s: exit %d, stdout %q, want evidence of its constant: %t", ref, got.code, got.stdout, named)
		}
	}
}

// A ref no declaration carries is refused with the refs that contain it, and
// explain takes exactly one argument.
func TestExplainRefusesARefNoDeclarationCarries(t *testing.T) {
	t.Parallel()
	dir := programAt(t, nil)
	got := explainWith(t, &command{frontEnds: goOnly}, dir, "SPAR")
	if got.code != vocab.ExitUsage || got.stdout != "" ||
		!strings.Contains(got.stderr, `"SPAR" is the public ref of no declaration of the run; the refs that contain it:`+"\n  go://example.com/app#spare\n") ||
		!strings.Contains(got.stderr, "usage: deadset explain") {
		t.Errorf("exit %d, stdout %q, stderr %q", got.code, got.stdout, got.stderr)
	}
	for _, args := range [][]string{nil, {"a", "b"}} {
		got := explainWith(t, &command{frontEnds: goOnly}, dir, args...)
		if got.code != vocab.ExitUsage || !strings.Contains(got.stderr, "explain takes SYMBOL, got ") {
			t.Errorf("%q: exit %d, stderr %q", args, got.code, got.stderr)
		}
	}
}

// fixture renders one corpus fixture's rendering of language and returns
// the target root, the configuration document and the module path.
func fixture(t *testing.T, name, language string) (target, configPath, module string) {
	t.Helper()
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: corpus.Load: %v", err)
	}
	at := slices.IndexFunc(fixtures, func(f corpus.Fixture) bool { return f.Name == name })
	if at < 0 {
		t.Fatalf("Setup: no fixture %s", name)
	}
	dir := t.TempDir()
	if _, err := corpus.Render(&fixtures[at], language, dir); err != nil {
		t.Fatalf("Setup: corpus.Render: %v", err)
	}
	target = filepath.Join(dir, "rendering", corpus.TargetDir)
	data, err := os.ReadFile(filepath.Join(target, "go.mod"))
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return target, filepath.Join(dir, "deadset.json"), modfile.ModulePath(data)
}

// A fixture's witness is explained by the root class its expectation names,
// through the caller only one platform's file declares.
func TestExplainGivesAWitnessItsReason(t *testing.T) {
	t.Parallel()
	target, configPath, module := fixture(t, "windows-caller-keeps-a-shared-callee", "go")
	got := explainWith(t, &command{frontEnds: goOnly}, target, "--central="+configPath, "go://"+module+"#flush")
	if got.code != vocab.ExitClean {
		t.Fatalf("exit %d; stderr %s", got.code, got.stderr)
	}
	for _, want := range []string{
		"answer: live\n",
		"  configurations: linux-amd64 windows-amd64\n",
		"  step: reached at caller by reference, from go://" + module + "#run\n",
		"  seed: reached at caller by main\n",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout = %q, want %q", got.stdout, want)
		}
	}
}

// A side of a declared edge whose other side was not read is explained by the
// edge.
func TestExplainNamesTheDeclaredEdge(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{
		"main.go":            "package main\n\nfunc main() {}\n\nfunc wire() {}\n",
		"deadset-edges.json": `{"edges": {"wire/client": {"provides": "go://example.com/app#wire", "used_by": "ts://@example/app/client.ts#wire"}}}`,
	})
	got := explainWith(t, &command{}, dir, "go://example.com/app#wire")
	if want := "seed: used at exemption by wire/client, crossing edge-side\n"; got.code != vocab.ExitClean || !strings.Contains(got.stdout, want) {
		t.Errorf("exit %d, stdout %q, stderr %q, want the edge named: %q", got.code, got.stdout, got.stderr, want)
	}
}
