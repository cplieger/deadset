package source

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/deadset/v2/internal/facts"
	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// interruptGrace is how long an analyzer has to exit after a cancelled run
// interrupts it, before it is killed.
const interruptGrace = 10 * time.Second

// reportCodes are the exit codes an analyzer returns over a schema-valid
// report: clean, findings and pending over a complete one, and partial over
// one whose analysis a failed type-checker question stopped. Every other code
// ends the analyzer's run with no report a reader may use.
var reportCodes = []int{vocab.ExitClean, vocab.ExitFindings, vocab.ExitPending, vocab.ExitPartial}

// The refusals a read makes, each carried by an [*Error].
var (
	// ErrExited reports an analyzer whose exit code is not a verdict about a
	// complete report, so whatever the report path holds is not read.
	ErrExited = errors.New("the exit code carries no report")

	// ErrNoReport reports an analyzer that exited with a verdict and wrote no
	// report.
	ErrNoReport = errors.New("the analyzer wrote no report")

	// ErrReportExists reports a file already at the report path, which no read
	// could tell from a report the analyzer wrote; the analyzer is not run.
	ErrReportExists = errors.New("a file is at the report path before the analyzer ran")

	// ErrNoFacts reports an analyzer asked for a facts document that wrote
	// its report and none.
	ErrNoFacts = errors.New("the analyzer wrote no facts document")

	// ErrPartial reports a report whose checker_failures disagree with the
	// exit code or with their own total: an analyzer exits partial exactly
	// when its report names a stop, so a partial run never merges as clean.
	ErrPartial = errors.New("the report's checker failures disagree with the exit code")

	// ErrLanguages reports a report that does not claim every language the
	// run handed its analyzer.
	ErrLanguages = errors.New("the report does not claim every language the run hands the analyzer")
)

// ErrRelativeCommand reports a command that is a path but not an absolute one,
// which is neither of the two forms a command takes.
var ErrRelativeCommand = errors.New("a command is a name looked up on PATH or an absolute path")

// CommandError is a provider entry whose command resolves to no executable
// file.
type CommandError struct {
	// Err is why: an [*exec.Error] from the lookup, or [ErrRelativeCommand].
	Err error

	Name  string // the entry's analyzer name
	Index int    // the entry's place in the provider list
}

func (e *CommandError) Error() string {
	return fmt.Sprintf("analyzer %s, provider entry %s[%d]: %v", e.Name, vocab.KeyProvidersAnalyzers, e.Index, e.Err)
}

func (e *CommandError) Unwrap() error { return e.Err }

// Error is an analysis that left no report the run may read.
type Error struct {
	// Err is what went wrong: [ErrExited], [ErrNoReport], [ErrReportExists],
	// a report the report schema refuses or one naming another analyzer, the
	// cause of a cancelled run, or the error the analyzer could not be run or
	// read with.
	Err error

	Analyzer string // the provider entry
	Report   string // the report path

	// Exit is the analyzer's exit code, or -1 when it did not run or did not
	// exit on its own.
	Exit int
}

func (e *Error) Error() string {
	return fmt.Sprintf("analyzer %s, report %s: %v", e.Analyzer, e.Report, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

var _ Source = (*Process)(nil)

// Process is an analyzer run as a separate process.
type Process struct {
	name      string
	command   string
	dir       string
	digest    string
	languages []vocab.Language
}

// Open is the analyzer the planned source's entry names, run in dir. The
// entry's command is resolved here, once: a command holding a separator is a
// path, taken as it is when it is absolute, and any other is a name looked up
// on PATH, and the executable it names is digested, so the analysis runs, and
// merged_from names, one file whatever PATH becomes. A command that resolves to
// no executable, or one that cannot be read, is a [*CommandError], the run
// failure missing-analyzer.
func Open(planned *plan.Source, dir string) (*Process, error) {
	command := planned.Entry.Command
	refuse := func(err error) (*Process, error) {
		return nil, failure.Wrap(vocab.RunMissingAnalyzer, &CommandError{Err: err, Name: planned.Entry.Name, Index: planned.Index})
	}
	if strings.ContainsRune(command, '/') || strings.ContainsRune(command, filepath.Separator) {
		if !filepath.IsAbs(command) {
			return refuse(fmt.Errorf("%w: %q is a relative path", ErrRelativeCommand, command))
		}
	}
	executable, err := exec.LookPath(command)
	if err != nil {
		return refuse(err)
	}
	digest, err := artifactDigest(executable)
	if err != nil {
		return refuse(err)
	}
	return &Process{name: planned.Entry.Name, command: executable, dir: dir, digest: digest, languages: planned.Languages}, nil
}

// Name is the provider entry's name.
func (p *Process) Name() string { return p.name }

// Produce runs the analyze verb with the three paths the analyzer CLI
// contract passes and reads the report it wrote, held to [Process.check]. A
// report path already taken is the run failure unwritten-output, and a command
// that does not start missing-analyzer.
func (p *Process) Produce(ctx context.Context, files Files) Outcome {
	out := Outcome{Analyzer: p.name, Languages: p.languages, Digest: p.digest, Exit: -1}
	refuse := func(err error) Outcome {
		out.Err = &Error{Err: err, Analyzer: p.name, Report: files.Report, Exit: out.Exit}
		return out
	}
	classed := func(class string, err error) Outcome {
		refuse(err)
		out.Err = failure.Wrap(class, out.Err)
		return out
	}
	if _, err := os.Lstat(files.Report); !errors.Is(err, fs.ErrNotExist) {
		return classed(vocab.RunUnwrittenOutput, cmp.Or(err, ErrReportExists))
	}

	args := []string{"analyze", "--scope=" + files.Scope, "--config=" + files.Config, "--report=" + files.Report}
	if files.Facts != "" {
		args = append(args, "--facts="+files.Facts)
	}
	var printed bytes.Buffer
	cmd := command(ctx, p.command, p.dir, args...)
	cmd.Stdout = &printed
	cmd.Stderr = &printed
	exit, err := wait(ctx, cmd)
	out.Exit, out.Printed = exit, printed.Bytes()
	switch {
	case err != nil && cmd.Process == nil:
		return classed(vocab.RunMissingAnalyzer, err)
	case err != nil:
		return refuse(err)
	case exit == vocab.ExitUsage:
		return refuse(fmt.Errorf("exited %d, a usage or configuration error of the analyzer: %w", exit, ErrExited))
	case !slices.Contains(reportCodes, exit):
		return refuse(fmt.Errorf("exited %d: %w", exit, ErrExited))
	}

	data, err := os.ReadFile(files.Report)
	if errors.Is(err, fs.ErrNotExist) {
		return refuse(fmt.Errorf("exited %d: %w", exit, ErrNoReport))
	}
	if err != nil {
		return refuse(err)
	}
	read, err := report.Decode(data)
	if err != nil {
		return refuse(err)
	}
	if err = p.check(read); err != nil {
		return refuse(err)
	}
	if err = agrees(exit, read); err != nil {
		return refuse(err)
	}
	if files.Facts != "" {
		if out.Facts, err = readFacts(files.Facts, exit); err != nil {
			return refuse(err)
		}
	}
	out.Report = read
	return out
}

// check refuses a report that names another analyzer than the provider entry,
// leaves a language the run handed it unclaimed, or names merged_from.
func (p *Process) check(read *report.Report) error {
	if read.Analyzer.Name != p.name {
		return fmt.Errorf("the report names the analyzer %q, not its provider entry %q", read.Analyzer.Name, p.name)
	}
	for _, language := range p.languages {
		if !slices.Contains(read.Analyzer.Languages, language) {
			return fmt.Errorf("%w: it claims %v, and the run hands it %s", ErrLanguages, read.Analyzer.Languages, language)
		}
	}
	if read.MergedFrom != nil {
		return errors.New("the report names merged_from, and a report an analyzer writes omits merged_from")
	}
	return nil
}

// agrees refuses a report whose stop records disagree with the exit code,
// both ways, or with their total.
func agrees(exit int, read *report.Report) error {
	stopped := len(read.CheckerFailures)
	switch {
	case (stopped > 0) != (exit == vocab.ExitPartial):
		return fmt.Errorf("%w: it exited %d and names %d", ErrPartial, exit, stopped)
	case read.Totals.CheckerFailures != stopped:
		return fmt.Errorf("%w: totals.checker_failures is %d and checker_failures holds %d", ErrPartial, read.Totals.CheckerFailures, stopped)
	}
	return nil
}

// readFacts reads the facts document an analyzer wrote, absent being
// [ErrNoFacts].
func readFacts(path string, exit int) (*facts.Document, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("exited %d: %w", exit, ErrNoFacts)
	}
	if err != nil {
		return nil, err
	}
	return facts.Decode(data)
}

// command is the executable at path run with args in dir. A cancelled ctx
// interrupts it and, when it has not exited within interruptGrace, kills it.
func command(ctx context.Context, path, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = interruptGrace
	return cmd
}

// wait runs cmd and returns its exit code, or -1 where it did not exit on its
// own. A cancelled ctx fails the run with the cancellation's cause whatever
// the analyzer returned; the code is kept so an analyzer that answered the
// interrupt with exit code 3 is relayed.
func wait(ctx context.Context, cmd *exec.Cmd) (int, error) {
	err := cmd.Run()
	state := cmd.ProcessState
	code := -1
	if state != nil && state.Exited() {
		code = state.ExitCode()
	}
	switch {
	case ctx.Err() != nil:
		return code, context.Cause(ctx)
	case code == -1:
		return -1, err
	}
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		return state.ExitCode(), err
	}
	return state.ExitCode(), nil
}

// artifactDigest is the digest of the analyzer artifact at path, spelled as a
// merged report's merged_from names it.
func artifactDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("digest the analyzer %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("digest the analyzer %s: %w", path, err)
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}
