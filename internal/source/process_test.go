package source_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/source"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// readError is the *source.Error an outcome refused with.
func readError(t *testing.T, out *source.Outcome) *source.Error {
	t.Helper()

	refused, ok := errors.AsType[*source.Error](out.Err)
	if !ok || out.Report != nil {
		t.Fatalf("Produce() = %+v, want no report and a *source.Error", out)
	}
	return refused
}

// Each exit code that is a verdict about a complete report lets the report be
// read, the analyze verb having run with the three paths the analyzer CLI
// contract passes in the source's directory.
func TestProduceReadsTheReportOfEveryVerdict(t *testing.T) {
	t.Parallel()

	written := published(t, goReport)
	want, err := report.Decode(written)
	if err != nil {
		t.Fatalf("Setup: decode %s: %v", goReport, err)
	}
	for _, exit := range []int{0, 1, 4} {
		t.Run(strconv.Itoa(exit), func(t *testing.T) {
			t.Parallel()

			analyzer := fakeAnalyzer(t, exit, written)
			planned := &plan.Source{Entry: config.Provider{Name: "deadset-go", Command: analyzer.command}, Languages: []vocab.Language{vocab.Go}}
			dir := t.TempDir()
			p, err := source.Open(planned, dir)
			if err != nil {
				t.Fatalf("Setup: Open() = %v", err)
			}
			paths := files(t)
			got := p.Produce(t.Context(), paths)
			if got.Err != nil || !reflect.DeepEqual(got.Report, want) || got.Exit != exit || got.Analyzer != "deadset-go" {
				t.Fatalf("Produce(an analyzer exiting %d) = %+v, want its report", exit, got)
			}
			recorded, _ := os.ReadFile(analyzer.args)
			args := strings.Split(strings.TrimSuffix(string(recorded), "\n"), "\n")
			if wantArgs := []string{"analyze", "--scope=" + paths.Scope, "--config=" + paths.Config, "--report=" + paths.Report}; !slices.Equal(args, wantArgs) {
				t.Errorf("Produce() ran the analyzer with %q, want %q", args, wantArgs)
			}
			if ranIn, _ := os.ReadFile(analyzer.dir); strings.TrimSpace(string(ranIn)) != dir {
				t.Errorf("Produce() ran the analyzer in %q, want %s", ranIn, dir)
			}
		})
	}
}

// The exit code is read before the report is opened: an analyzer that
// refused its invocation, failed, or exited with a code the contract does not
// define is refused with its code, and what it left is never decoded. Only
// exit 2 is named the analyzer's usage or configuration error, and what it
// printed is held whole.
func TestProduceReadsNoReportAfterAnExitThatCarriesNone(t *testing.T) {
	t.Parallel()

	written := published(t, goReport)
	for _, exit := range []int{2, 3, 6} {
		t.Run(strconv.Itoa(exit), func(t *testing.T) {
			t.Parallel()

			analyzer := script(t, t.TempDir(), fmt.Sprintf("echo 'to stdout'\necho 'to stderr' >&2\nprintf '%%s' '%s' > \"$report\"\nexit %d\n", written[:len(written)/2], exit))
			got := opened(t, "deadset-go", analyzer.command).Produce(t.Context(), files(t))
			refused := readError(t, &got)
			if !errors.Is(got.Err, source.ErrExited) || refused.Exit != exit || errors.Is(got.Err, report.ErrInvalid) {
				t.Errorf("Produce(an analyzer exiting %d) = %v, want ErrExited with exit %d and no decode", exit, got.Err, exit)
			}
			if named := strings.Contains(got.Err.Error(), "a usage or configuration error of the analyzer"); named != (exit == vocab.ExitUsage) {
				t.Errorf("Produce(an analyzer exiting %d) = %q, want it named a usage or configuration error: %t", exit, got.Err, exit == 2)
			}
			if string(got.Printed) != "to stdout\nto stderr\n" {
				t.Errorf("Produce() held %q as printed, want both streams", got.Printed)
			}
		})
	}
}

// Every read Produce refuses after a verdict, and the one it refuses before
// running anything, each naming the entry and the report path.
func TestProduceRefusesAReportItCannotUse(t *testing.T) {
	t.Parallel()

	written := published(t, goReport)
	mergedFromNone := mergedFromNone(t, written)
	for _, c := range []struct {
		name    string
		written []byte
		before  bool
		want    error
		names   string
	}{
		{name: "absent", want: source.ErrNoReport},
		{name: "truncated", written: written[:len(written)/2], want: report.ErrInvalid},
		{name: "another-analyzer", written: published(t, tsReport), names: `the report names the analyzer "deadset-ts"`},
		{name: "merged", written: mergedFromNone, names: "a report an analyzer writes omits merged_from"},
		{name: "already-at-the-path", written: written, before: true, want: source.ErrReportExists},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			analyzer := fakeAnalyzer(t, 1, c.written)
			paths := files(t)
			if c.before {
				writeFile(t, paths.Report, written)
			}
			got := opened(t, "deadset-go", analyzer.command).Produce(t.Context(), paths)
			refused := readError(t, &got)
			if c.want != nil && !errors.Is(got.Err, c.want) {
				t.Errorf("Produce(%s) = %v, want %v", c.name, got.Err, c.want)
			}
			for _, named := range []string{"deadset-go", paths.Report, c.names} {
				if !strings.Contains(got.Err.Error(), named) {
					t.Errorf("Produce(%s) = %q, want it to name %q", c.name, got.Err, named)
				}
			}
			_, ran := os.Stat(analyzer.args)
			if c.before != errors.Is(ran, fs.ErrNotExist) || (c.before && refused.Exit != -1) {
				t.Errorf("Produce(%s) ran the analyzer: %t, exit %d, want it run only over no earlier report", c.name, ran == nil, refused.Exit)
			}
		})
	}
}

// An analyzer exits partial exactly when its report names a stop, and the stop's total
// is the length of checker_failures: a report and an exit code that disagree either way
// are refused, so a partial run never merges as clean and an ordinary one never as partial.
func TestProduceAdmitsAPartialReportOnlyWithItsExitCode(t *testing.T) {
	t.Parallel()

	ordinary := published(t, goReport)
	stopped := partialOf(t, ordinary, 1)
	for _, c := range []struct {
		name    string
		written []byte
		exit    int
		admit   bool
	}{
		{name: "partial-exit-5", written: stopped, exit: vocab.ExitPartial, admit: true},
		{name: "ordinary-exit-5", written: ordinary, exit: vocab.ExitPartial},
		{name: "partial-exit-0", written: stopped, exit: vocab.ExitClean},
		{name: "partial-exit-1", written: stopped, exit: vocab.ExitFindings},
		{name: "partial-exit-4", written: stopped, exit: vocab.ExitPending},
		{name: "total-disagrees", written: partialOf(t, ordinary, 0), exit: vocab.ExitPartial},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			analyzer := fakeAnalyzer(t, c.exit, c.written)
			got := opened(t, "deadset-go", analyzer.command).Produce(t.Context(), files(t))
			if c.admit {
				if got.Err != nil || got.Exit != vocab.ExitPartial || len(got.Report.CheckerFailures) != 1 {
					t.Errorf("Produce(%s) = %+v, want the partial report admitted with exit 5", c.name, got)
				}
				return
			}
			if !errors.Is(got.Err, source.ErrPartial) || !strings.Contains(got.Err.Error(), "deadset-go") {
				t.Errorf("Produce(%s) = %v, want ErrPartial naming the analyzer", c.name, got.Err)
			}
		})
	}
}

// partialOf is written as a partial report: one stop named, every record gone, every
// count 0 but checker_failures, which is total.
func partialOf(t *testing.T, written []byte, total int) []byte {
	t.Helper()

	var document map[string]any
	if err := json.Unmarshal(written, &document); err != nil {
		t.Fatalf("Setup: decode the report: %v", err)
	}
	for _, member := range []string{"findings", "edge_evaluations", "stale_suppressions"} {
		document[member] = []any{}
	}
	document["checker_failures"] = []any{map[string]any{"configuration": "linux-amd64", "question": "getSymbolAtLocation", "location": "main.go:12"}}
	document["totals"] = map[string]any{
		"findings": 0, "by_severity": map[string]any{"allow": 0, "warn": 0, "deny": 0}, "deletable_lines": 0,
		"suppressions_in_effect": 0, "reasons_recorded": 0, "stale_suppressions": 0, "pending": 0, "omitted": 0,
		"withheld": map[string]any{"certain": 0, "probable": 0, "possible": 0}, "checker_failures": total,
	}
	body, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("Setup: encode the report: %v", err)
	}
	return body
}

// mergedFromNone is written as the report merged from none the report schema
// admits: no language, no kind, no configuration and an empty merged_from.
func mergedFromNone(t *testing.T, written []byte) []byte {
	t.Helper()

	var document map[string]any
	if err := json.Unmarshal(written, &document); err != nil {
		t.Fatalf("Setup: decode the report: %v", err)
	}
	document["analyzer"].(map[string]any)["languages"] = []any{}
	delete(document["target"].(map[string]any), "kind")
	document["configurations"] = []any{}
	document["merged_from"] = []any{}
	body, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("Setup: encode the report: %v", err)
	}
	return body
}

// Cancelling the run interrupts the analyzer rather than killing it, and the
// report and the verdict it answers the interrupt with are not read.
func TestProduceInterruptsTheAnalyzerOfACancelledRun(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	document := filepath.Join(dir, "written.json")
	writeFile(t, document, published(t, goReport))
	started, interrupted := filepath.Join(dir, "started"), filepath.Join(dir, "interrupted")
	analyzer := script(t, dir, strings.Join([]string{
		"document='" + document + "'",
		"interrupted='" + interrupted + "'",
		"sleep 60 & sleeper=$!",
		`trap 'kill "$sleeper"; cp "$document" "$report"; : > "$interrupted"; exit 1' INT`,
		": > '" + started + "'",
		`wait "$sleeper"`,
	}, "\n"))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		defer cancel()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(started); err == nil {
				return
			}
		}
	}()
	got := opened(t, "deadset-go", analyzer.command).Produce(ctx, files(t))
	if refused := readError(t, &got); !errors.Is(got.Err, context.Canceled) || refused.Exit != 1 {
		t.Errorf("Produce(a cancelled run) = %v, exit %d, want context.Canceled with the exit code it answered with, 1", got.Err, refused.Exit)
	}
	if _, err := os.Stat(interrupted); err != nil {
		t.Errorf("after Produce(a cancelled run), Stat(%s) = %v, want the analyzer interrupted", interrupted, err)
	}
}

// A command is resolved once, when the source opens: a bare name on PATH, an
// absolute path as it is, and a relative path or a name nothing resolves is a
// *CommandError naming the entry and its place in the provider list.
func TestOpenResolvesTheCommandOnce(t *testing.T) {
	analyzer := fakeAnalyzer(t, 0, nil)
	t.Setenv("PATH", filepath.Dir(analyzer.command))
	for _, c := range []struct {
		command string
		want    error
	}{
		{command: "analyzer"},
		{command: analyzer.command},
		{command: "bin/analyzer", want: source.ErrRelativeCommand},
		{command: "deadset-no-path-holds", want: exec.ErrNotFound},
	} {
		planned := &plan.Source{Entry: config.Provider{Name: "deadset-go", Command: c.command}, Index: 2}
		p, err := source.Open(planned, t.TempDir())
		if c.want == nil {
			if err != nil || p.Name() != "deadset-go" {
				t.Errorf("Open(%s) = %v, %v, want the source", c.command, p, err)
			}
			continue
		}
		refused, ok := errors.AsType[*source.CommandError](err)
		if p != nil || !ok || !errors.Is(err, c.want) || refused.Index != 2 || !strings.Contains(err.Error(), "providers.analyzers[2]") {
			t.Errorf("Open(%s) = %v, %v, want a *CommandError naming providers.analyzers[2] and %v", c.command, p, err, c.want)
		}
	}
}

// A report that does not claim a language the run handed its analyzer leaves
// no report the run may use, naming the language.
func TestProduceRefusesAReportLeavingAHandedLanguageUnclaimed(t *testing.T) {
	t.Parallel()

	analyzer := fakeAnalyzer(t, 0, published(t, goReport))
	out := opened(t, "deadset-go", analyzer.command, vocab.Go, vocab.TS).Produce(t.Context(), files(t))
	refused := readError(t, &out)
	if !errors.Is(refused, source.ErrLanguages) || !strings.Contains(refused.Error(), "hands it ts") {
		t.Errorf("Produce(a report claiming go alone, handed go and ts) = %v, want ErrLanguages naming ts", refused)
	}
}

// A command that cannot be read when the source opens is refused naming the
// entry, the run failure missing-analyzer.
func TestOpenRefusesACommandItCannotDigest(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	unreadable := filepath.Join(dir, "analyzer")
	writeFile(t, unreadable, []byte("#!/bin/sh\n"))
	if err := os.Chmod(unreadable, 0o100); err != nil {
		t.Fatalf("Setup: chmod %s: %v", unreadable, err)
	}
	if f, err := os.Open(unreadable); err == nil {
		_ = f.Close()
		t.Skip("the user reads a file of mode 0100, as root does")
	}
	planned := &plan.Source{Entry: config.Provider{Name: "deadset-go", Command: unreadable}, Languages: []vocab.Language{vocab.Go}}
	p, err := source.Open(planned, t.TempDir())
	_, ok := errors.AsType[*source.CommandError](err)
	if p != nil || !ok || !errors.Is(err, fs.ErrPermission) || failure.Of(err)[0].Class != vocab.RunMissingAnalyzer {
		t.Errorf("Open(an unreadable command) = %v, %v, want a *CommandError satisfying fs.ErrPermission of class %s", p, err, vocab.RunMissingAnalyzer)
	}
}
