package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	schema "github.com/cplieger/deadset/v2/internal/frontends/proto"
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

// goAndProto runs the Go and proto front ends, in this process.
func goAndProto(io.Writer) (*frontend.Registry, error) {
	return frontend.NewRegistry(golang.New(), schema.New())
}

// A proto field is explained across the boundary, by the Go declaration
// generated for it.
func TestExplainFollowsThePathIntoAnotherLanguage(t *testing.T) {
	t.Parallel()
	target, configPath, module := fixture(t, "proto-field-read-by-getter", "go")
	got := explainWith(t, &command{frontEnds: goAndProto}, target, "--central="+configPath, "--languages=go,proto", "proto://v1#PingRequest.number")
	if got.code != vocab.ExitClean {
		t.Fatalf("exit %d; stderr %s", got.code, got.stderr)
	}
	want := "answer: live\ndeclaration: proto field at proto/v1/service.proto:8:3\n" +
		"  configurations: proto\n  holds: reached at caller\n" +
		"  step: reached at caller by schema, crossing declares, from v1.PingRequest.number\n" +
		"  step: reached at caller by binding, crossing binds, from go://" + module + "/gen/v1#PingRequest.Number\n" +
		"  step: reached at caller by reference, from go://" + module + "#main\n" +
		"  seed: reached at caller by main\n"
	if !strings.Contains(got.stdout, want) {
		t.Errorf("stdout = %q, want the proto field held through its Go binding:\n%s", got.stdout, want)
	}
}
