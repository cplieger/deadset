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
	"sync"
	"time"

	spec "github.com/cplieger/deadset-spec/v8"
	"github.com/cplieger/deadset-spec/v8/document"
	"github.com/cplieger/deadset-spec/v8/facts"
	"github.com/cplieger/deadset-spec/v8/report"
	"github.com/cplieger/deadset-spec/v8/vocab"
	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/rundir"
)

// interruptGrace is how long an analyzer has to exit after a cancelled run
// interrupts it, before it is killed.
const interruptGrace = 10 * time.Second

// reportCodes are the exit codes an analyzer returns over a complete report:
// clean, findings and pending. Every other code ends the analyzer's run with
// no report a reader may use.
var reportCodes = []int{vocab.ExitClean, vocab.ExitFindings, vocab.ExitPending}

var describeSchema = sync.OnceValues(func() (*document.Schema, error) {
	return document.Compile(spec.Contract, "contract/describe.schema.json")
})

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
)

// The refusals a handshake makes, each carried by a [*HandshakeError].
var (
	// ErrDescribeExited reports a describe verb that exited with a code other
	// than 0, so what it printed is not read.
	ErrDescribeExited = errors.New("describe did not describe the analyzer")

	// ErrDescription reports a describe document the describe schema refuses.
	ErrDescription = errors.New("describe printed no document the describe schema admits")

	// ErrNoConformancePass reports an analyzer whose describe document records
	// no conformance record, or a result other than pass.
	ErrNoConformancePass = errors.New("the analyzer records no conformance pass")

	// ErrSchemaVersion reports an analyzer that reads no report schema version
	// the run accepts.
	ErrSchemaVersion = errors.New("the analyzer reads no schema version the run accepts")

	// ErrDescribedName reports an analyzer that describes itself under a name
	// other than its provider entry's.
	ErrDescribedName = errors.New("the analyzer describes itself under another name than its provider entry's")

	// ErrDescribedLanguages reports an analyzer that does not describe itself
	// as claiming every language the run hands it.
	ErrDescribedLanguages = errors.New("the analyzer does not claim every language the run hands it")

	// ErrFactsVersion reports an analyzer asked for facts whose describe
	// document names no facts version the Contract lists.
	ErrFactsVersion = errors.New("the analyzer writes no facts version the run reads")

	// ErrReportLanguages reports an analyzer whose report names in
	// analyzer.languages a language the run did not hand it.
	ErrReportLanguages = errors.New("the report names a language the run did not hand the analyzer")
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

// HandshakeError is a handshake that admitted no analyzer.
type HandshakeError struct {
	// Err is what went wrong: one of the refusals this package declares for a
	// handshake, the cause of a cancelled run, or the error the analyzer could
	// not be run with or what it printed could not be kept with.
	Err error

	Analyzer string // the provider entry
	Command  string // the executable the provider entry's command resolved to
}

func (e *HandshakeError) Error() string {
	return fmt.Sprintf("analyzer %s, command %s: %v", e.Analyzer, e.Command, e.Err)
}

func (e *HandshakeError) Unwrap() error { return e.Err }

var _ Source = (*Process)(nil)

// Process is an analyzer run as a separate process.
type Process struct {
	diagnostics io.Writer
	name        string
	command     string
	dir         string
	digest      string
	languages   []vocab.Language
	facts       bool
}

// Open is the analyzer the planned source's entry names, run in dir. The
// entry's command is resolved here, once: a command holding a separator is a
// path, taken as it is when it is absolute, and any other is a name looked up
// on PATH, so the handshake and the analysis run one path whatever PATH
// becomes. A command that resolves to no executable is a [*CommandError], the
// run failure missing-analyzer. The describe verb's standard error goes to
// diagnostics, [failure.Quoted].
func Open(planned *plan.Source, dir string, diagnostics io.Writer) (*Process, error) {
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
	return &Process{diagnostics: diagnostics, name: planned.Entry.Name, command: executable, dir: dir, languages: planned.Languages, facts: planned.Facts}, nil
}

// Name is the provider entry's name.
func (p *Process) Name() string { return p.name }

// description is the describe document's members the handshake reads.
type description struct {
	Conformance            *report.Conformance `json:"conformance"`
	Name                   string              `json:"name"`
	FactsVersionWritten    string              `json:"facts_version_written"`
	SchemaVersionsAccepted []string            `json:"schema_versions_accepted"`
	Languages              []vocab.Language    `json:"languages"`
}

// Admit digests the analyzer's executable, runs its describe verb, keeps what
// it printed at kept's describe file, a command that never started keeping
// nothing, and reads the document. It admits the analyzer when the document
// is one the describe schema admits, names the provider entry's name, claims
// every language the run hands it, records a conformance pass and reads one
// of the accepted report schema versions; otherwise it returns a
// [*HandshakeError], the run failure missing-analyzer for a command that
// cannot be read or started and unadmitted-analyzer for any other.
func (p *Process) Admit(ctx context.Context, kept rundir.Entry, accepted []string) error {
	refuse := func(class string, err error) error {
		return failure.Wrap(class, &HandshakeError{Err: err, Analyzer: p.name, Command: p.command})
	}
	digest, err := artifactDigest(p.command)
	if err != nil {
		return refuse(vocab.RunMissingAnalyzer, err)
	}
	p.digest = digest

	var printed, diagnosed bytes.Buffer
	cmd := command(ctx, p.command, p.dir, "describe")
	cmd.Stdout = &printed
	cmd.Stderr = &diagnosed
	exit, runErr := wait(ctx, cmd)
	if cmd.Process == nil {
		return refuse(vocab.RunMissingAnalyzer, runErr)
	}
	if p.diagnostics != nil {
		if _, writeErr := p.diagnostics.Write(failure.Quoted(p.name, diagnosed.Bytes())); writeErr != nil {
			runErr = cmp.Or(runErr, writeErr)
		}
	}
	// An interrupted describe keeps what it printed, the evidence of its refusal.
	if keepErr := kept.WriteDescribe(context.WithoutCancel(ctx), printed.Bytes()); keepErr != nil {
		return keepErr
	}
	switch {
	case runErr != nil:
		return refuse(vocab.RunUnadmittedAnalyzer, runErr)
	case exit != 0:
		return refuse(vocab.RunUnadmittedAnalyzer, fmt.Errorf("exited %d: %w", exit, ErrDescribeExited))
	}

	compiled, err := describeSchema()
	if err != nil {
		return err
	}
	var described description
	if err := compiled.Unmarshal(printed.Bytes(), &described); err != nil {
		return refuse(vocab.RunUnadmittedAnalyzer, fmt.Errorf("%w: %w", ErrDescription, err))
	}
	if err := p.admit(&described, accepted); err != nil {
		return refuse(vocab.RunUnadmittedAnalyzer, err)
	}
	return nil
}

// admit refuses a description that does not name the entry, leaves a handed
// language unclaimed, records no conformance pass, reads no schema version
// among accepted, or, asked for facts, writes no facts version the Contract
// lists.
func (p *Process) admit(described *description, accepted []string) error {
	if described.Name != p.name {
		return fmt.Errorf("%w: it names itself %q", ErrDescribedName, described.Name)
	}
	if p.facts && !slices.Contains(vocab.FactsVersions(), described.FactsVersionWritten) {
		return fmt.Errorf("%w: it describes facts version %q, and the run reads %s", ErrFactsVersion,
			described.FactsVersionWritten, strings.Join(vocab.FactsVersions(), ", "))
	}
	for _, language := range p.languages {
		if !slices.Contains(described.Languages, language) {
			return fmt.Errorf("%w: it claims %v, and the run hands it %s", ErrDescribedLanguages, described.Languages, language)
		}
	}
	switch conformance := described.Conformance; {
	case conformance == nil:
		return fmt.Errorf("%w: describe states no conformance record", ErrNoConformancePass)
	case conformance.Result != report.ResultPass:
		return fmt.Errorf("%w: its result over corpus version %s is %q",
			ErrNoConformancePass, conformance.CorpusVersion, conformance.Result)
	}
	for _, version := range described.SchemaVersionsAccepted {
		if slices.Contains(accepted, version) {
			return nil
		}
	}
	return fmt.Errorf("%w: it reads schema versions %s, and the run accepts %s", ErrSchemaVersion,
		strings.Join(described.SchemaVersionsAccepted, ", "), strings.Join(accepted, ", "))
}

// Produce runs the analyze verb with the three paths the analyzer CLI
// contract passes and reads the report it wrote, which must name the provider
// entry as its analyzer. A report path already taken is the run failure
// unwritten-output, a command that does not start missing-analyzer, and a
// report naming in analyzer.languages a language the run did not hand the
// analyzer unadmitted-analyzer.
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
	if err = p.written(read); err != nil {
		return refuse(err)
	}
	if err = p.handed(read); err != nil {
		return classed(vocab.RunUnadmittedAnalyzer, err)
	}
	if files.Facts != "" {
		if out.Facts, err = readFacts(files.Facts, exit); err != nil {
			return refuse(err)
		}
	}
	out.Report = read
	return out
}

// written is the refusal of a report the analyzer did not write as its own:
// one naming another analyzer than the provider entry, or naming merged_from.
func (p *Process) written(read *report.Report) error {
	if read.Analyzer.Name != p.name {
		return fmt.Errorf("the report names the analyzer %q, not its provider entry %q", read.Analyzer.Name, p.name)
	}
	if read.MergedFrom != nil {
		return errors.New("the report names merged_from, and a report an analyzer writes omits merged_from")
	}
	return nil
}

// handed is [ErrReportLanguages] for a report naming in analyzer.languages a
// language the run did not hand the analyzer, or nil.
func (p *Process) handed(read *report.Report) error {
	for _, language := range read.Analyzer.Languages {
		if !slices.Contains(p.languages, language) {
			return fmt.Errorf("%w: it names %s, and the run hands it %s", ErrReportLanguages, language, joinLanguages(p.languages))
		}
	}
	return nil
}

// joinLanguages is languages as a refusal lists them.
func joinLanguages(languages []vocab.Language) string {
	names := make([]string, len(languages))
	for i, language := range languages {
		names[i] = string(language)
	}
	return strings.Join(names, ", ")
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
