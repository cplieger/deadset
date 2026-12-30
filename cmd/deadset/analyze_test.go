package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// program is a Go program with one dead function, spare.
const program = "package main\n\nfunc main() { used() }\n\nfunc used() {}\n\nfunc spare() {}\n"

// programAt writes the program, its module file and files beside it, and
// returns its directory.
func programAt(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	all := map[string]string{"go.mod": "module example.com/app\n\ngo 1.24\n", "main.go": program, "deadset.json": `{"target": {"kind": "application"}}`}
	maps.Copy(all, files)
	for name, body := range all {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	return dir
}

// analyzeRun is what one analyze command line printed and exited with.
type analyzeRun struct {
	stdout, stderr string
	code           int
}

// goOnly runs the Go front end alone, in this process.
func goOnly(io.Writer) (*frontend.Registry, error) { return frontend.NewRegistry(golang.New()) }

// analyzeWith runs analyze over target with c's front ends.
func analyzeWith(t *testing.T, c *command, target string, extra ...string) analyzeRun {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args := append([]string{"analyze", "--target=" + target}, extra...)
	code := c.dispatch(args, &stdout, &stderr)
	return analyzeRun{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

// decoded is the report a run wrote on stdout.
func decoded(t *testing.T, got analyzeRun) *report.Report {
	t.Helper()
	r, err := report.Decode([]byte(got.stdout))
	if err != nil {
		t.Fatalf("Decode(stdout) = %v, want a report the schemas admit; stderr %s", err, got.stderr)
	}
	return r
}

// A run over a Go module writes the report on stdout, the summary on stderr,
// and fails on its one finding.
func TestAnalyzeWritesTheReportOnStdoutAndFailsOnAFinding(t *testing.T) {
	t.Parallel()
	got := analyzeWith(t, &command{frontEnds: goOnly}, programAt(t, nil), "--formats=json")
	if got.code != vocab.ExitFindings {
		t.Fatalf("exit %d, want %d; stderr %s", got.code, vocab.ExitFindings, got.stderr)
	}
	r := decoded(t, got)
	if len(r.Findings) != 1 || r.Findings[0].Symbol.Ref != "go://example.com/app#spare" || r.Analyzer.Name != "deadset" {
		t.Errorf("report findings %+v, analyzer %+v", r.Findings, r.Analyzer)
	}
	if !strings.Contains(got.stderr, "summary: 1 finding") || !strings.Contains(got.stderr, "remediation: for each failing finding about a declaration") {
		t.Errorf("stderr = %q, want the summary and the remediation", got.stderr)
	}
}

// The exit code configured off exits clean and names the verdict.
func TestAnalyzeWithTheExitCodeOffExitsCleanAndNamesTheVerdict(t *testing.T) {
	t.Parallel()
	got := analyzeWith(t, &command{frontEnds: goOnly}, programAt(t, nil), "--formats=text", "--exit-code=off")
	if got.code != vocab.ExitClean || !strings.Contains(got.stderr, "the verdict of this run is 1") {
		t.Errorf("exit %d, stderr %q", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "DS1002") {
		t.Errorf("stdout = %q, want the text rendering of the finding", got.stdout)
	}
}

// The SARIF rendering is written to the path --sarif names, and the sarif
// format without one is refused before any front end runs.
func TestAnalyzeWritesSARIFToItsPath(t *testing.T) {
	t.Parallel()
	dir := programAt(t, nil)
	sarif := filepath.Join(t.TempDir(), "out.sarif")
	got := analyzeWith(t, &command{frontEnds: goOnly}, dir, "--formats=text,sarif", "--sarif="+sarif)
	if got.code != vocab.ExitFindings {
		t.Fatalf("exit %d; stderr %s", got.code, got.stderr)
	}
	if body, err := os.ReadFile(sarif); err != nil || !strings.Contains(string(body), `"ruleId": "DS1002"`) {
		t.Errorf("sarif = %.200s, %v", body, err)
	}
	refused := analyzeWith(t, &command{frontEnds: goOnly}, dir, "--formats=sarif")
	if refused.code != vocab.ExitUsage || !strings.Contains(refused.stderr, "--sarif:") {
		t.Errorf("no path: exit %d, stderr %q", refused.code, refused.stderr)
	}
	stray := analyzeWith(t, &command{frontEnds: goOnly}, dir, "--formats=text", "--sarif="+sarif)
	if stray.code != vocab.ExitUsage {
		t.Errorf("a path without the format: exit %d, stderr %q", stray.code, stray.stderr)
	}
}

// The template --template names is read only from a regular file within a
// document's bound, before any front end runs: a template over the bound and
// a named pipe with no writer are refused as command lines, never waited on.
func TestAnalyzeRefusesATemplateThatIsNoBoundedRegularFile(t *testing.T) {
	t.Parallel()
	dir := programAt(t, nil)
	over := filepath.Join(t.TempDir(), "over.tmpl")
	if err := os.WriteFile(over, bytes.Repeat([]byte(" "), vocab.DocumentMaxBytes+1), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	pipe := filepath.Join(t.TempDir(), "pipe.tmpl")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	for _, template := range []string{over, pipe} {
		got := analyzeWith(t, &command{frontEnds: goOnly}, dir, "--formats=template", "--template="+template)
		if got.code != vocab.ExitUsage || !strings.Contains(got.stderr, "--template:") {
			t.Errorf("--template=%s: exit %d, stderr %q, want a refused command line", filepath.Base(template), got.code, got.stderr)
		}
	}
}

// --baseline-write=on records the run's findings, and the next run reads
// them back clean.
func TestAnalyzeWritesTheBaselineAndTheNextRunIsClean(t *testing.T) {
	t.Parallel()
	dir := programAt(t, nil)
	if got := analyzeWith(t, &command{frontEnds: goOnly}, dir, "--formats=json", "--baseline-write=on"); got.code != vocab.ExitFindings {
		t.Fatalf("the writing run: exit %d, stderr %s", got.code, got.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "deadset-baseline.json")); err != nil {
		t.Fatalf("no baseline written: %v", err)
	}
	if got := analyzeWith(t, &command{frontEnds: goOnly}, dir, "--formats=json"); got.code != vocab.ExitClean {
		t.Errorf("the next run: exit %d, stderr %s", got.code, got.stderr)
	}
}

// failing is a front end that ends with err.
type failing struct {
	err      error
	language vocab.Language
}

func (f *failing) Language() vocab.Language { return f.language }

func (f *failing) Analyze(ctx context.Context, _ *frontend.Input, _ graph.Sink) error {
	if f.err == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	return f.err
}

func frontEnds(fes ...frontend.FrontEnd) func(io.Writer) (*frontend.Registry, error) {
	return func(io.Writer) (*frontend.Registry, error) { return frontend.NewRegistry(fes...) }
}

// A front end's failure ends the run with its class line and exit 3; an
// input it refuses ends it with the usage code and no usage text.
func TestAnalyzeEndsOnAFrontEndFailureWithItsClass(t *testing.T) {
	t.Parallel()
	dir := programAt(t, nil)
	broken := &failing{language: vocab.Go, err: failure.New(vocab.SetupUnreadableConfiguration, "go.mod: the toolchain refuses it")}
	got := analyzeWith(t, &command{frontEnds: frontEnds(broken)}, dir)
	if got.code != vocab.ExitFailure || !strings.HasPrefix(got.stderr, vocab.SetupFailurePrefix+vocab.SetupUnreadableConfiguration+": go.mod") {
		t.Errorf("failure: exit %d, stderr %q", got.code, got.stderr)
	}
	refusing := &failing{language: vocab.Go, err: &frontend.RefusedError{Language: vocab.Go, Err: errors.New("the matrix names no configuration")}}
	got = analyzeWith(t, &command{frontEnds: frontEnds(refusing)}, dir)
	if got.code != vocab.ExitUsage || strings.Contains(got.stderr, "usage:") || !strings.Contains(got.stderr, "the matrix names no configuration") {
		t.Errorf("refusal: exit %d, stderr %q", got.code, got.stderr)
	}
}

// A detected language whose front end finds no program is left out, named on
// stderr, and the run reports the rest.
func TestAnalyzeLeavesOutADetectedLanguageItsFrontEndFindsNoProgramOf(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{"web/app.mjs": "export const unused = 1;\n"})
	empty := &failing{language: vocab.TS, err: failure.New(vocab.SetupNoProgram, "no JavaScript program under the target")}
	got := analyzeWith(t, &command{frontEnds: frontEnds(golang.New(), empty)}, dir, "--formats=json")
	if got.code != vocab.ExitFindings || !strings.Contains(got.stderr, `the ts front end found no program (no JavaScript program under the target), so the run leaves "ts" out of scope`) {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	if r := decoded(t, got); len(r.Analyzer.Languages) != 1 || r.Analyzer.Languages[0] != vocab.Go {
		t.Errorf("languages = %v, want go alone", r.Analyzer.Languages)
	}
}

// A configuration that does not build is named on stderr with its error, since what only
// it compiles is in no answer, and the run reports the rest.
func TestAnalyzeNamesAConfigurationThatDoesNotBuild(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{"legacy.go": "//go:build legacy\n\npackage main\n\nimport \"example.com/nowhere/missing\"\n\nvar _ = missing.Label\n"})
	got := analyzeWith(t, &command{frontEnds: frontEnds(golang.New())}, dir, "--formats=text")
	const named = "deadset: the configuration linux-amd64-legacy does not build, so code that only it compiles is not checked: "
	if got.code != vocab.ExitFindings || !strings.Contains(got.stderr, named) {
		t.Errorf("exit %d, stderr %q, want it to hold %q", got.code, got.stderr, named)
	}
}

// One entry without a source is named on stderr for each package, and no other note is.
func TestPrintUnmappedNamesOneEntryOfEachPackage(t *testing.T) {
	t.Parallel()
	var stderr strings.Builder
	printUnmapped(&stderr, []report.Note{
		{Kind: report.NoteKindComputedLoad, Path: "src", Message: "a load"},
		{Kind: report.NoteKindUnmappedEntry, Path: ".", Message: "main has no source"},
		{Kind: report.NoteKindUnmappedEntry, Path: ".", Message: "types has no source"},
		{Kind: report.NoteKindUnmappedEntry, Path: "packages/a", Message: "bin has no source"},
	})
	const want = "deadset: files of the package . are possible findings at most: main has no source\n" +
		"deadset: files of the package packages/a are possible findings at most: bin has no source\n"
	if got := stderr.String(); got != want {
		t.Errorf("printUnmapped wrote %q, want %q", got, want)
	}
}

// No front end registered for a language in scope is missing-frontend.
func TestAnalyzeWithNoFrontEndForALanguageIsMissingFrontend(t *testing.T) {
	t.Parallel()
	got := analyzeWith(t, &command{frontEnds: frontEnds()}, programAt(t, nil))
	if got.code != vocab.ExitFailure || !strings.Contains(got.stderr, vocab.RunMissingFrontend) {
		t.Errorf("exit %d, stderr %q", got.code, got.stderr)
	}
}

// deaf is a front end that goes on until the test ends, whatever its context says.
type deaf struct{ release <-chan struct{} }

func (*deaf) Language() vocab.Language { return vocab.Go }

func (d *deaf) Analyze(context.Context, *frontend.Input, graph.Sink) error {
	<-d.release
	return nil
}

// A run told to stop ends soon after, also in a part of the analysis that never asks
// whether to go on.
func TestARunToldToStopEndsWhereTheAnalysisGoesOn(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errors.New("terminated"))
	var stdout, stderr bytes.Buffer
	c := &command{frontEnds: frontEnds(&deaf{release: release}), grace: time.Millisecond}
	code := c.dispatchContext(ctx, []string{"analyze", "--target=" + programAt(t, nil)}, &stdout, &stderr)
	if code != vocab.ExitFailure || !strings.Contains(stderr.String(), vocab.RunInterruptedRun) || !strings.Contains(stderr.String(), "terminated") {
		t.Errorf("exit %d, stderr %q, want the failure %s with its cause", code, stderr.String(), vocab.RunInterruptedRun)
	}
}

// An interrupted run fails with interrupted-run.
func TestAnInterruptedRunFailsWithInterruptedRun(t *testing.T) {
	t.Parallel()
	blocking := &failing{language: vocab.Go}
	var stdout, stderr bytes.Buffer
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(errors.New("interrupt"))
	code := (&command{frontEnds: frontEnds(blocking)}).dispatchContext(ctx, []string{"analyze", "--target=" + programAt(t, nil)}, &stdout, &stderr)
	if code != vocab.ExitFailure || !strings.Contains(stderr.String(), vocab.RunInterruptedRun) {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

// A malformed ignore file is refused with the usage code.
func TestAnalyzeRefusesAMalformedIgnoreFile(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{"deadset-ignore.json": `{"ignore": 1}`})
	got := analyzeWith(t, &command{frontEnds: goOnly}, dir)
	if got.code != vocab.ExitUsage {
		t.Errorf("exit %d, stderr %q", got.code, got.stderr)
	}
}

func TestRemediationFollowsTheSubjectsOfFailingFindings(t *testing.T) {
	t.Parallel()

	const file = "remediation: for each failing finding about a file: delete the file, name it as a root, or build it in a configuration of the build matrix; no suppression can name a file\n"
	const declaration = "remediation: for each failing finding about a declaration: delete the symbol, or wire it up so the program uses it; " +
		"or record an adjudication with its reason in an inline directive, a deadset-ignore.json entry or a deadset-baseline.json row\n"
	if got := remediation([]vocab.Subject{vocab.SubjectDeclaration, vocab.SubjectFile}); got != declaration+file {
		t.Errorf("remediation(declaration, file) = %q, want %q", got, declaration+file)
	}
}

// A schema file beside a Go module puts no language in scope and changes no
// finding about the Go code.
func TestAnalyzeReadsGoBesideAProtoFile(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{
		"main.go":        "package main\n\nvar last int\n\nfunc main() { last = 1 }\n",
		"api/v1/a.proto": "syntax = \"proto3\";\npackage api.v1;\n\nmessage Lone { int32 n = 1; }\n",
	})
	got := analyzeWith(t, &command{}, dir, "--formats=json")
	if got.code != vocab.ExitFindings {
		t.Fatalf("exit %d, want %d; stderr %s", got.code, vocab.ExitFindings, got.stderr)
	}
	report := decoded(t, got)
	if len(report.Findings) != 1 || string(report.Findings[0].Code)+" "+report.Findings[0].Symbol.Ref != "DS1301 go://example.com/app#last" {
		t.Errorf("findings %+v, want the Go variable nothing reads and no other", report.Findings)
	}
}

// Code of the project that does not compile, and a module file that names no
// module, end the run as failures of the project, each with its own fix.
func TestAnalyzeNamesBrokenSourceAsTheProjects(t *testing.T) {
	t.Parallel()
	const uses = "module example.com/use\n\ngo 1.24\n\nrequire example.com/app v0.0.0\n\nreplace example.com/app => ../app\n"
	for _, c := range []struct {
		name     string
		target   map[string]string
		consumer map[string]string
		want     string
	}{
		{name: "a file of the target that does not parse", target: map[string]string{"bad.go": "package main\n\nfunc broken( {}\n"}, want: "setup failure: source-not-compiled: load "},
		{name: "a target module without a name", target: map[string]string{"go.mod": "go 1.24\n"}, want: "setup failure: unreadable-configuration: "},
		{name: "a workspace member without a name", target: map[string]string{"go.work": "go 1.24\n\nuse (\n\t.\n\t./b\n)\n", "b/go.mod": "go 1.24\n", "b/b.go": "package b\n"}, want: "setup failure: unreadable-configuration: "},
		{name: "a consumer module that does not parse", consumer: map[string]string{"go.mod": "module example.com/use\n\nrequire (\n", "main.go": "package main\n\nfunc main() {}\n"}, want: "setup failure: unreadable-configuration: "},
		{name: "a consumer that does not type-check", consumer: map[string]string{"go.mod": uses, "main.go": "package main\n\nfunc main() { var n int = \"s\"; _ = n }\n"}, want: "setup failure: source-not-compiled: load "},
		{name: "a consumer module without a name", consumer: map[string]string{"go.mod": "go 1.24\n", "main.go": "package main\n\nfunc main() {}\n"}, want: "setup failure: unreadable-configuration: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			target, extra := programAt(t, c.target), []string{}
			if c.consumer != nil {
				consumer := programAt(t, c.consumer)
				scope := filepath.Join(t.TempDir(), "scope.json")
				writeFile(t, scope, []byte(`{"target": {"path": "`+target+`"}, "consumers": [{"path": "`+consumer+`"}]}`))
				extra = append(extra, "--scope="+scope)
			}
			got := analyzeWith(t, &command{frontEnds: goOnly}, target, append(extra, "--languages=go")...)
			if got.code != vocab.ExitFailure || !strings.HasPrefix(got.stderr, c.want) || strings.Contains(got.stderr, "reinstall") {
				t.Errorf("exit %d, stderr %q, want %d and %q", got.code, got.stderr, vocab.ExitFailure, c.want)
			}
		})
	}
}

// A variable a dead function reads is not called never read, whatever keeps
// the function that writes it.
func TestAnalyzeSaysWhoReadsAWriteOnlyVariable(t *testing.T) {
	t.Parallel()
	const source = "package main\n\nfunc main() {}\n\nvar miss int\n\n//deadset:ignore DS1002 -- kept\nfunc bump() { miss++ }\n\nfunc read() int { return miss }\n"
	const test = "package main\n\nimport \"testing\"\n\nfunc TestMiss(t *testing.T) { t.Log(miss) }\n"
	for _, c := range []struct {
		files map[string]string
		want  string
	}{
		{files: map[string]string{"main.go": source}, want: "variable miss is written once and read only from declarations nothing references"},
		{files: map[string]string{"main.go": source, "main_test.go": test}, want: "variable miss is written once and read only from test files and declarations nothing references"},
	} {
		got := analyzeWith(t, &command{frontEnds: goOnly}, programAt(t, c.files), "--languages=go", "--min-confidence=possible")
		if !strings.Contains(got.stdout, c.want) {
			t.Errorf("stdout %q, want %q", got.stdout, c.want)
		}
	}
}

// A declared edge whose side no declaration carries is reported with the name
// that is wrong.
func TestAnalyzeNamesTheMissingSideOfAnEdge(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{"deadset-edges.json": `{"edges": {"pair": {"provides": "go://example.com/app#used", "used_by": "go://example.com/app#gone"}, "both": {"provides": "go://example.com/app#a", "used_by": "go://example.com/app#b"}}}`})
	got := analyzeWith(t, &command{frontEnds: goOnly}, dir, "--languages=go")
	for _, want := range []string{
		"edge both: its sides name go://example.com/app#a and go://example.com/app#b, which no declaration has",
		"edge pair: its used_by side names go://example.com/app#gone, which no declaration has",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout %q, want %q", got.stdout, want)
		}
	}
}
