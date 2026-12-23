package source_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/facts"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/source"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// askedForFacts is the process source of command asked for facts, as a run
// with a schema language in scope opens it.
func askedForFacts(t *testing.T, command string) *source.Process {
	t.Helper()

	planned := &plan.Source{Entry: config.Provider{Name: "deadset-go", Command: command}, Languages: []vocab.Language{vocab.Go}, Facts: true}
	p, err := source.Open(planned, t.TempDir())
	if err != nil {
		t.Fatalf("Setup: Open(%s) = %v", command, err)
	}
	return p
}

// An analyzer handed --facts that writes its report and no facts document
// leaves no report the run may use; one that writes a facts document has it
// read.
func TestProduceReadsTheFactsDocumentItAskedFor(t *testing.T) {
	t.Parallel()

	paths := files(t)
	paths.Facts = filepath.Join(t.TempDir(), "facts.json")
	written := filepath.Join(t.TempDir(), "report.json")
	writeFile(t, written, published(t, goReport))
	dir := t.TempDir()
	analyzer := script(t, dir, fmt.Sprintf("cp '%s' \"$report\"\nexit 0\n", written))
	out := askedForFacts(t, analyzer.command).Produce(t.Context(), paths)
	if !errors.Is(out.Err, source.ErrNoFacts) || out.Report != nil {
		t.Fatalf("Produce() = %v, report %v; want ErrNoFacts and no report", out.Err, out.Report != nil)
	}
	if args, _ := os.ReadFile(analyzer.args); !strings.Contains(string(args), "--facts="+paths.Facts+"\n") {
		t.Errorf("Produce() ran the analyzer with %q, want --facts=%s", args, paths.Facts)
	}
}

// A partial report is read with the identities-only facts document its
// analyzer writes, evaluated false and holding nothing; with no facts
// document, or one the facts schema refuses, it leaves no report the run may
// use.
func TestProduceReadsTheFactsDocumentOfAPartialReport(t *testing.T) {
	t.Parallel()

	written := partialOf(t, published(t, goReport), 1)
	for _, c := range []struct {
		want  error
		name  string
		facts string
	}{
		{name: "identities-only", facts: `{"facts_version": "1.0.0", "analyzer": {"name": "deadset-go", "version": "1.0.0"}, "language": "go", "evaluated": false, "generated": [], "bindings": []}`},
		{name: "absent", want: source.ErrNoFacts},
		{name: "refused", facts: `{"evaluated": false}`, want: facts.ErrInvalid},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			stopped := filepath.Join(dir, "partial.json")
			writeFile(t, stopped, written)
			body := fmt.Sprintf("cp '%s' \"$report\"\n", stopped)
			if c.facts != "" {
				document := filepath.Join(dir, "facts-written.json")
				writeFile(t, document, []byte(c.facts))
				body += fmt.Sprintf("for argument in \"$@\"; do case \"$argument\" in --facts=*) cp '%s' \"${argument#--facts=}\" ;; esac; done\n", document)
			}
			paths := files(t)
			paths.Facts = filepath.Join(t.TempDir(), "facts.json")
			out := askedForFacts(t, script(t, dir, body+"exit 5\n").command).Produce(t.Context(), paths)
			if c.want != nil {
				if !errors.Is(out.Err, c.want) || out.Report != nil {
					t.Errorf("Produce(%s) = %v, report %v; want %v and no report", c.name, out.Err, out.Report != nil, c.want)
				}
				return
			}
			if out.Err != nil || out.Exit != vocab.ExitPartial || out.Report == nil || len(out.Report.CheckerFailures) != 1 || out.Facts == nil || out.Facts.Evaluated {
				t.Errorf("Produce(%s) = %+v, want the partial report read with exit 5 and its facts evaluated false", c.name, out)
			}
		})
	}
}
