package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/memory"
	"github.com/cplieger/deadset/v2/internal/frontends/js"
	"github.com/cplieger/deadset/v2/internal/host/render"
	"github.com/cplieger/deadset/v2/internal/host/run"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/scope"
	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

// The options a refusal names more than once.
const (
	scopeOption    = "scope"
	templateOption = "template"
	sarifOption    = "sarif"
)

// analyzeFlags is what one analyze command line asked for.
type analyzeFlags struct {
	*command
	set                                         *flag.FlagSet
	target, scopePath, central, template, sarif string
	exitCode, baselineWrite                     onOff
}

// onOff is the value of a switch option.
type onOff bool

func (o *onOff) String() string {
	if *o {
		return "on"
	}
	return "off"
}

func (o *onOff) Set(value string) error {
	switch value {
	case "on", "off":
		*o = value == "on"
		return nil
	}
	return fmt.Errorf("%q is not a value: the values are on and off", value)
}

// bindAnalyze binds the analyze verb, which analyzes the target with the
// front end of every language in scope and returns the verdict of the
// report.
func (c *command) bindAnalyze(set *flag.FlagSet) runner {
	a := &analyzeFlags{command: c, set: set, exitCode: true}
	set.StringVar(&a.target, "target", ".", "")
	set.StringVar(&a.scopePath, scopeOption, "", "")
	set.StringVar(&a.central, "central", "", "")
	set.StringVar(&a.template, templateOption, "", "")
	set.StringVar(&a.sarif, sarifOption, "", "")
	set.Var(&a.baselineWrite, "baseline-write", "")
	set.Var(&a.exitCode, "exit-code", "")
	return a.analyze
}

// analyze reads what the command line names, runs the analysis under the
// memory governor, writes the renderings, then names on stderr what the run
// left out, the summary and the verdict, and returns the verdict's exit code.
func (a *analyzeFlags) analyze(ctx context.Context, stdout, stderr io.Writer) (int, error) {
	resolved, root, err := resolveConfiguration(ctx, a.set, a.target, a.central)
	if err != nil {
		return 0, err
	}
	reporters := &resolved.Config.Reporters
	template, err := a.readTemplate(ctx, reporters.Formats)
	if err != nil {
		return 0, err
	}
	if sarifErr := a.checkSARIF(reporters.Formats); sarifErr != nil {
		return 0, sarifErr
	}
	result, err := a.run(ctx, stderr, &run.Request{Resolved: resolved, Root: root, BaselineWrite: bool(a.baselineWrite)}, a.scopePath)
	if err != nil {
		return 0, err
	}
	opts := &render.Options{Template: template, BySize: reporters.BySize}
	if err := a.write(stdout, root, result.Report, opts, reporters.Formats); err != nil {
		return 0, failure.Wrap(vocab.RunUnwrittenOutput, err)
	}
	if err := printSummary(stderr, result, reporters.FailOn); err != nil {
		return 0, failure.Wrap(vocab.RunUnwrittenOutput, err)
	}
	return a.verdict(stderr, result.Report, reporters.FailOn), nil
}

// run runs the analysis req asks for, over the scope document at scopePath
// and the command's front ends, under the memory governor, and names on
// stderr what it left out.
func (c *command) run(ctx context.Context, stderr io.Writer, req *run.Request, scopePath string) (*run.Result, error) {
	declared, err := readScope(ctx, scopePath, req.Root)
	if err != nil {
		return nil, err
	}
	open := c.frontEnds
	if open == nil {
		open = defaultFrontEnds
	}
	registry, err := open(stderr)
	if err != nil {
		return nil, err
	}
	req.Scope, req.FrontEnds, req.Version = declared, registry, version()
	governed, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stop := memory.Start(governed, cancel, memory.Platform())
	result, err := run.Analyze(governed, req)
	stop()
	if result != nil {
		printOmitted(stderr, result.Omitted)
	}
	if err != nil {
		return nil, routed(err)
	}
	printNotBuilt(stderr, result.Report.ConfigurationsNotBuilt)
	printUnmapped(stderr, result.Report.Notes)
	return result, nil
}

// defaultFrontEnds is the front end of every language: Go in this
// process, and the JavaScript worker, which must be the build of this host;
// what a worker prints goes to stderr.
func defaultFrontEnds(stderr io.Writer) (*frontend.Registry, error) {
	identity := "devel+unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		identity = buildIdentity(info)
	}
	worker := js.New(identity)
	worker.Printed = stderr
	return frontend.NewRegistry(golang.New(), worker)
}

// checkSARIF refuses a sarif format with no path to write it to, and a path
// for a format the run does not render.
func (a *analyzeFlags) checkSARIF(formats []vocab.Format) error {
	asked := slices.Contains(formats, vocab.FormatSARIF)
	switch {
	case asked && a.sarif == "":
		return &usageError{err: errors.New("the sarif format is written to the path this option names, and none was named"), option: sarifOption}
	case !asked && a.sarif != "":
		return &usageError{err: errors.New("the path names where the sarif format is written, and the formats do not name sarif"), option: sarifOption}
	}
	return nil
}

// write writes every rendering the formats name, in their order: the SARIF
// one to the path --sarif names, each other one on stdout. The SARIF
// rendering hashes the source lines its results name, read below the target
// root.
func (a *analyzeFlags) write(stdout io.Writer, root string, r *report.Report, opts *render.Options, formats []vocab.Format) error {
	tree, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = tree.Close() }()
	opts.Read = func(path string) ([]byte, error) {
		return filesafe.ReadBoundedInRoot(context.Background(), tree, filepath.FromSlash(path), vocab.SourceMaxBytes)
	}
	var out bytes.Buffer
	for _, format := range formats {
		if format != vocab.FormatSARIF {
			if renderErr := render.Render(&out, format, r, opts); renderErr != nil {
				return renderErr
			}
			continue
		}
		var document bytes.Buffer
		if renderErr := render.Render(&document, format, r, opts); renderErr != nil {
			return renderErr
		}
		if writeErr := os.WriteFile(a.sarif, document.Bytes(), 0o600); writeErr != nil {
			return fmt.Errorf("--%s: %w", sarifOption, writeErr)
		}
	}
	_, err = stdout.Write(out.Bytes())
	return err
}

// printOmitted names each language the run left out because its front end
// found no program of it, and the consumers it left out with it.
func printOmitted(stderr io.Writer, omitted []run.Omission) {
	for i := range omitted {
		o := &omitted[i]
		fmt.Fprintf(stderr, "%s: the %s front end found no program (%s), so the run leaves %q out of scope%s\n",
			run.Product, o.Language, o.Failure, string(o.Language), with(o.Dropped))
	}
}

// printNotBuilt names each configuration that does not build: what only it compiles is
// in no answer of the run.
func printNotBuilt(stderr io.Writer, unbuilt []report.ConfigurationNotBuilt) {
	for i := range unbuilt {
		c := &unbuilt[i]
		fmt.Fprintf(stderr, "%s: the configuration %s does not build, so code that only it compiles is not checked: %s\n", run.Product, c.ID, c.Error)
	}
}

// printUnmapped names one entry of each package whose manifest names a file the run
// finds no source of, since it then calls no file of the package unused with certainty.
func printUnmapped(stderr io.Writer, notes []report.Note) {
	seen := map[string]bool{}
	for i := range notes {
		n := &notes[i]
		if n.Kind != report.NoteKindUnmappedEntry || seen[n.Path] {
			continue
		}
		seen[n.Path] = true
		fmt.Fprintf(stderr, "%s: files of the package %s are possible findings at most: %s\n", run.Product, n.Path, n.Message)
	}
}

func with(dropped []string) string {
	switch len(dropped) {
	case 0:
		return ""
	case 1:
		return ", and with it the consumer " + dropped[0]
	}
	return ", and with it the consumers " + strings.Join(dropped, ", ")
}

// printSummary writes the summary, then the remediation when a finding
// fails the run.
func printSummary(stderr io.Writer, result *run.Result, failOn vocab.Severity) error {
	var out strings.Builder
	if err := render.Summary(&out, result.Report); err != nil {
		return err
	}
	if render.Failing(&result.Report.Totals.BySeverity, failOn) {
		out.WriteString(remediation(result.Failing))
	}
	_, err := io.WriteString(stderr, out.String())
	return err
}

// routed is err, a refusal of the scope document's option where it holds a
// consumer no analyzer claims.
func routed(err error) error {
	if _, unclaimed := errors.AsType[*plan.UnclaimedError](err); unclaimed {
		return &usageError{err: err, option: scopeOption}
	}
	return err
}

// readTemplate reads and parses the template --template names, before any
// front end runs. The template format with no template, and a template that
// is no regular file, is larger than a document may be, cannot be read or
// does not parse, are command lines the run refuses.
func (a *analyzeFlags) readTemplate(ctx context.Context, formats []vocab.Format) (*render.Template, error) {
	if a.template == "" {
		if slices.Contains(formats, vocab.FormatTemplate) {
			return nil, &usageError{err: errors.New("the template format renders the template this option names, and none was named"), option: templateOption}
		}
		return nil, nil
	}
	absolute, err := filepath.Abs(a.template)
	if err != nil {
		return nil, &usageError{err: err, option: templateOption}
	}
	text, err := filesafe.ReadBounded(ctx, absolute, vocab.DocumentMaxBytes)
	if errors.Is(err, filesafe.ErrFileTooLarge) {
		err = fmt.Errorf("%s: the template is larger than the %d bytes one may hold", a.template, vocab.DocumentMaxBytes)
	}
	if err != nil {
		return nil, &usageError{err: err, option: templateOption}
	}
	parsed, err := render.ParseTemplate(string(text))
	if err != nil {
		return nil, &usageError{err: err, option: templateOption}
	}
	return parsed, nil
}

// readScope reads the scope document at scopePath, the value of --scope, whose
// target must be the target root; with no document the scope is the target
// alone. A document that cannot be read or that the scope schema refuses is a
// command line the run refuses.
func readScope(ctx context.Context, scopePath, root string) (*scope.Document, error) {
	if scopePath == "" {
		return &scope.Document{Target: scope.Module{Path: root}}, nil
	}
	declared, err := scope.Read(ctx, scopePath)
	switch {
	case err != nil:
		return nil, &usageError{err: err, option: scopeOption}
	case !sameDirectory(declared.Target.Path, root):
		return nil, &usageError{
			err:    fmt.Errorf("the document names the target %s, and the target of the run is %s", declared.Target.Path, root),
			option: scopeOption,
		}
	}
	return declared, nil
}

// sameDirectory reports whether two paths name one existing directory.
func sameDirectory(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil || !first.IsDir() {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

// remediation is what a run that a finding failed prints after its summary:
// a line per subject of a failing finding, in the order given, offering the
// subject's remedy and each suppression that can name it.
func remediation(failing []vocab.Subject) string {
	var out strings.Builder
	for _, subject := range failing {
		row, _ := subject.Remedy()
		fmt.Fprintf(&out, "remediation: for each failing finding about %s: %s; ", row.Names, row.Remedy)
		if len(row.Suppressions) == 0 {
			fmt.Fprintf(&out, "no suppression can name %s\n", row.Names)
			continue
		}
		places := make([]string, len(row.Suppressions))
		for i, mechanism := range row.Suppressions {
			places[i] = suppressions[suppress.Mechanism(mechanism)]
		}
		fmt.Fprintf(&out, "or record an adjudication with its reason in %s\n", list(places))
	}
	return out.String()
}

// suppressions is the place a record of each mechanism is written, as the
// remediation names it.
var suppressions = map[suppress.Mechanism]string{
	suppress.Inline:   "an inline directive",
	suppress.Ignore:   "a " + suppress.IgnoreFileName + " entry",
	suppress.Baseline: "a " + suppress.BaselineFileName + " row",
}

func list(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}

// verdict names on stderr what the merged report holds that a reader acts on
// whatever the exit code says, and returns the code the exit-code table gives
// it, or the clean code where the exit code is configured off.
func (a *analyzeFlags) verdict(stderr io.Writer, r *report.Report, failOn vocab.Severity) int {
	if n := r.Totals.StaleSuppressions; n > 0 {
		fmt.Fprintf(stderr, "%s: %s\n", run.Product, counted(n, "stale suppression", "stale suppressions"))
	}
	answer := render.Verdict(&r.Totals, failOn)
	if a.exitCode || answer == vocab.ExitClean {
		return answer
	}
	fmt.Fprintf(stderr, "%s: the exit code is configured off: the verdict of this run is %d\n", run.Product, answer)
	return vocab.ExitClean
}

// counted renders a count with the noun for it.
func counted(n int, one, many string) string {
	if n == 1 {
		return strconv.Itoa(n) + " " + one
	}
	return strconv.Itoa(n) + " " + many
}
