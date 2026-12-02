// Package run is the order of one analysis by the orchestrator: check the
// shared documents, plan, open every source, lay out the run directory, admit
// every source, produce every report, produce again those whose scope a plan
// without the languages left out changes, merge them, shape the merged report
// and write it with every rendering that is a file beside it. Each stage's
// decision belongs to the package that makes it; this one holds only their
// order and what one stage hands the next.
package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/cplieger/deadset-spec/v8/render"
	"github.com/cplieger/deadset-spec/v8/report"
	"github.com/cplieger/deadset-spec/v8/vocab"
	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/documents"
	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/merge"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/policy"
	"github.com/cplieger/deadset/v2/internal/rundir"
	"github.com/cplieger/deadset/v2/internal/scope"
	"github.com/cplieger/deadset/v2/internal/source"
)

// Product is the analyzer name a merged report names this program by.
const Product = "deadset"

// renderings is where each format other than json, whose rendering is the
// merged report itself, is written: on standard output, an empty suffix, or
// as the file beside the merged report its suffix names. A document a crash
// cut short on a stream is not one a reader can tell from a complete one, and
// an upload step names a file, so every document is a file.
var renderings = map[vocab.Format]string{
	vocab.FormatText:     "",
	vocab.FormatGitHub:   "",
	vocab.FormatSARIF:    ".sarif",
	vocab.FormatTemplate: ".tmpl",
}

// Streamed reports whether a format is rendered on standard output.
func Streamed(format vocab.Format) bool {
	suffix, rendered := renderings[format]
	return rendered && suffix == ""
}

// Request is one analysis.
type Request struct {
	// Diagnostics receives what a source's handshake prints on its standard
	// error.
	Diagnostics io.Writer

	Resolved *config.Resolved

	// Scope is the declared scope, whose target is the target root.
	Scope *scope.Document

	// Render is what every rendering of the run reads beside the report.
	Render *render.Options

	// Started is called with the run directory's path once it exists.
	Started func(dir string)

	// Print shows what every source printed, once every source has exited
	// and before the merge, so a run whose Print fails merges no report; its
	// error is joined to the sources' refusals.
	Print func(outcomes []source.Outcome) error

	// Open makes the source of one planned source, run in dir; nil opens the
	// analyzer process its provider entry names.
	Open func(planned *plan.Source, dir string, diagnostics io.Writer) (source.Source, error)

	// Root is the target root, which every position of a report is relative
	// to and which a rendering reads source lines below.
	Root string

	// RunDir is the run directory to create, or empty for one under the
	// temporary directory.
	RunDir string

	// Version is this program's version, which the merged report names.
	Version string
}

// rendering is one rendering written beside the merged report.
type rendering struct {
	Format vocab.Format
	Path   string
}

// Result is what a run left once its run directory existed: the merged report
// and the renderings written beside it.
type Result struct {
	Merged  *report.Report
	Written []rendering

	// Failing is the subject of every finding that fails the run, those the
	// maximum finding count left out of Merged included, in kinds.json's order.
	Failing []vocab.Subject
}

// Analyze runs one analysis. An error is a run that produced no merged report,
// or a rendering that could not be written beside it; the result is returned
// with it once the run directory exists.
func Analyze(ctx context.Context, req *Request) (*Result, error) {
	if err := documents.Check(ctx, req.Root); err != nil {
		return nil, err
	}
	in, census, planned, err := start(req.Resolved, req.Scope)
	if err != nil {
		return nil, err
	}
	sources, err := open(req, planned)
	if err != nil {
		return nil, err
	}
	dir, err := runDirectory(req.RunDir)
	if err != nil {
		return nil, err
	}
	if req.Started != nil {
		req.Started(dir.Path())
	}
	result := &Result{}
	handed, err := prepare(ctx, dir, req.Resolved, planned, sources)
	if err != nil {
		return result, err
	}
	accepted := vocab.SchemaVersions()
	var refused []error
	for i := range sources {
		if refusal := sources[i].Admit(ctx, handed[i].entry, accepted); refusal != nil {
			refused = append(refused, refusal)
		}
	}
	if len(refused) > 0 {
		return result, errors.Join(refused...)
	}
	outcomes, err := source.Run(ctx, sources, files(handed), planned.Detected)
	last := planned
	if err == nil {
		last, err = narrow(ctx, &narrowing{in: in, tree: census, planned: planned, dir: dir, resolved: req.Resolved, sources: sources}, outcomes)
	}
	if req.Print != nil {
		err = errors.Join(err, req.Print(outcomes))
	}
	if err != nil {
		return result, err
	}
	if result.Merged, err = merged(outcomes, last, accepted, req.Version, req.Resolved.Config.MinConfidence, req.Resolved.Config.RootsPatterns); err != nil {
		return result, err
	}
	result.Failing = policy.Apply(result.Merged, &policy.Options{
		Severity:    req.Resolved.Severity,
		BySize:      req.Resolved.Config.Reporters.BySize,
		FailOn:      req.Resolved.Config.Reporters.FailOn,
		MaxFindings: req.Resolved.Config.Reporters.MaxFindings,
	})
	if refused := dir.WriteMerged(ctx, result.Merged); refused != nil {
		return result, refused
	}
	result.Written, err = writeFiles(ctx, dir, req, result.Merged)
	return result, err
}

// Plan is the plan [Analyze] makes over resolved and declared before it opens
// any source; an error is the refusal or failure that ends that run there.
func Plan(resolved *config.Resolved, declared *scope.Document) (*plan.Plan, error) {
	_, _, planned, err := start(resolved, declared)
	return planned, err
}

// start is the first plan with its input and the census it read, which a
// plan without the languages left out reads again.
func start(resolved *config.Resolved, declared *scope.Document) (plan.Input, *plan.Census, *plan.Plan, error) {
	in := plan.Input{Scope: declared, Languages: resolved.Config.Languages, Providers: resolved.Config.Providers}
	census := plan.NewCensus(plan.Disk{})
	planned, err := plan.Make(&in, census)
	return in, census, planned, err
}

// runDirectory creates the run directory path names, or one of its own when
// it names none.
func runDirectory(path string) (*rundir.Dir, error) {
	if path == "" {
		return rundir.CreateTemp()
	}
	return rundir.Create(path)
}

// open makes every planned source, before anything is written, so a command
// that resolves to nothing leaves no run directory behind. An in-process
// reader is this program's own.
func open(req *Request, planned *plan.Plan) ([]source.Source, error) {
	opener := req.Open
	if opener == nil {
		opener = func(planned *plan.Source, dir string, diagnostics io.Writer) (source.Source, error) {
			return source.Open(planned, dir, diagnostics)
		}
	}
	sources := make([]source.Source, len(planned.Sources))
	var failures []error
	for i := range planned.Sources {
		if planned.Sources[i].InProcess {
			sources[i] = reader(req, planned)
			continue
		}
		var err error
		if sources[i], err = opener(&planned.Sources[i], planned.Dir, req.Diagnostics); err != nil {
			failures = append(failures, err)
		}
	}
	return sources, errors.Join(failures...)
}

// reader is the schema reader of the planned target, in the plan's view
// [readerView] states.
func reader(req *Request, planned *plan.Plan) source.Source {
	root, identity, analyzed := readerView(planned)
	return source.NewInProcess(planned.Scope.Target.Path, root, identity, req.Version, analyzed)
}

// readerView is what the schema reader reads of a plan: its target, named as
// an analyzer run in the plan's directory names it, and the languages the
// plan's analyzers read.
func readerView(planned *plan.Plan) (root, identity string, analyzed []vocab.Language) {
	target := planned.Scope.Target
	root, err := filepath.Rel(planned.Dir, target.Path)
	if err != nil {
		root = target.Path
	}
	for i := range planned.Sources {
		if !planned.Sources[i].InProcess {
			analyzed = append(analyzed, planned.Sources[i].Languages...)
		}
	}
	return filepath.ToSlash(root), target.ID, analyzed
}

// handedFiles is one source's files in the run directory.
type handedFiles struct {
	entry rundir.Entry
	files source.Files
}

// files is the files of every handed source, in order.
func files(handed []handedFiles) []source.Files {
	paths := make([]source.Files, len(handed))
	for i := range handed {
		paths[i] = handed[i].files
	}
	return paths
}

// prepare writes the run's scope document and, per source, its configuration
// and any scope document of its own.
func prepare(ctx context.Context, dir *rundir.Dir, resolved *config.Resolved, planned *plan.Plan, sources []source.Source) ([]handedFiles, error) {
	whole, err := planned.Scope.Encode()
	if err != nil {
		return nil, err
	}
	if err := dir.WriteScope(ctx, whole); err != nil {
		return nil, err
	}
	handed := make([]handedFiles, len(sources))
	for i := range sources {
		entry, err := dir.Entry(sources[i].Name())
		if err != nil {
			return nil, err
		}
		if handed[i], err = hand(ctx, dir, entry, resolved, &planned.Sources[i]); err != nil {
			return nil, err
		}
	}
	return handed, nil
}

// hand writes one source's configuration, the split of resolved for its
// languages, or for an in-process reader every key its language reads, and
// its own scope document where it has one.
func hand(ctx context.Context, dir *rundir.Dir, entry rundir.Entry, resolved *config.Resolved, planned *plan.Source) (handedFiles, error) {
	var split []byte
	var err error
	if planned.InProcess {
		split, err = resolved.Read(planned.Languages[0])
	} else {
		split, err = resolved.Split(planned.Languages...)
	}
	if err != nil {
		return handedFiles{}, err
	}
	if err := entry.WriteConfig(ctx, split); err != nil {
		return handedFiles{}, err
	}
	scopePath := dir.Scope()
	if planned.Scope != nil {
		encoded, err := planned.Scope.Encode()
		if err != nil {
			return handedFiles{}, err
		}
		if err := entry.WriteScope(ctx, encoded); err != nil {
			return handedFiles{}, err
		}
		scopePath = entry.Scope()
	}
	files := source.Files{Scope: scopePath, Config: entry.Config(), Report: entry.Report()}
	if planned.Facts || planned.InProcess {
		files.Facts = entry.Facts()
	}
	return handedFiles{entry: entry, files: files}, nil
}

// narrowing is what [narrow] reads of a run whose sources have produced.
type narrowing struct {
	tree     plan.Tree
	planned  *plan.Plan
	dir      *rundir.Dir
	resolved *config.Resolved
	in       plan.Input
	sources  []source.Source
}

// narrow plans the run again without the languages the outcomes leave out,
// over the census the first plan read, names on each outcome that leaves a
// language out the consumers [plan.Plan.Dropped] leaves out with it, and
// produces again, in the run directory's [rundir.Dir.Rerun], every kept source
// whose scope document that plan changes, and the schema reader where the
// languages analyzed change, replacing its outcome, so no language left out
// names a module a kept analyzer reads or counts as analyzed. It returns the
// last plan the run made.
func narrow(ctx context.Context, n *narrowing, outcomes []source.Outcome) (*plan.Plan, error) {
	for i := range outcomes {
		n.in.Omitted = append(n.in.Omitted, outcomes[i].LeftOut...)
	}
	if len(n.in.Omitted) == 0 {
		return n.planned, nil
	}
	narrowed, err := plan.Make(&n.in, n.tree)
	if err != nil {
		return nil, err
	}
	dropWith(outcomes, narrowed)
	again := *narrowed
	again.Sources = nil
	var sources []source.Source
	var at []int
	for i := range n.planned.Sources {
		if outcomes[i].Omitted {
			continue
		}
		kept, entry, changed, refused := n.replanned(i, narrowed)
		if refused != nil {
			return nil, refused
		}
		if changed {
			again.Sources = append(again.Sources, *entry)
			sources, at = append(sources, kept), append(at, i)
		}
	}
	if len(sources) == 0 {
		return narrowed, nil
	}
	dir, err := n.dir.Rerun()
	if err != nil {
		return nil, err
	}
	handed, err := prepare(ctx, dir, n.resolved, &again, sources)
	if err != nil {
		return nil, err
	}
	// Not detected: each of these found a program before, so a no-program
	// now is a failure and leaves out nothing more.
	reran, err := source.Run(ctx, sources, files(handed), false)
	for j, i := range at {
		outcomes[i] = reran[j]
	}
	return narrowed, err
}

// replanned is the kept source i over the narrowed plan, its entry there,
// and whether it runs again: its scope document changed or, for the schema
// reader, the languages analyzed did.
func (n *narrowing) replanned(i int, narrowed *plan.Plan) (kept source.Source, entry *plan.Source, changed bool, err error) {
	// Both plans read one census and a kept source's languages are all kept,
	// so the narrowed plan routes its entry.
	k := slices.IndexFunc(narrowed.Sources, func(s plan.Source) bool { return s.Index == n.planned.Sources[i].Index })
	entry = &narrowed.Sources[k]
	if changed, err = rescoped(n.planned, &n.planned.Sources[i], narrowed, entry); err != nil {
		return nil, nil, false, err
	}
	kept = n.sources[i]
	if read, ok := kept.(*source.InProcess); ok {
		_, _, before := readerView(n.planned)
		root, identity, after := readerView(narrowed)
		changed = changed || !slices.Equal(before, after)
		kept = read.Replan(root, identity, after)
	}
	return kept, entry, changed, nil
}

// dropWith names on every outcome the consumers p dropped with a language it
// left out.
func dropWith(outcomes []source.Outcome, p *plan.Plan) {
	for i := range outcomes {
		outcomes[i].Dropped = p.DroppedWith(outcomes[i].LeftOut)
	}
}

// rescoped reports whether the scope document the source was handed under
// before differs from the one it is handed under after.
func rescoped(before *plan.Plan, was *plan.Source, after *plan.Plan, is *plan.Source) (bool, error) {
	old, err := handedScope(before, was).Encode()
	if err != nil {
		return false, err
	}
	now, err := handedScope(after, is).Encode()
	if err != nil {
		return false, err
	}
	return !bytes.Equal(old, now), nil
}

// handedScope is the scope document the planned source reads.
func handedScope(p *plan.Plan, s *plan.Source) *scope.Document {
	if s.Scope != nil {
		return s.Scope
	}
	return &p.Scope
}

// merged is the merge of every outcome not omitted, or, where every outcome
// is, the report merged from none over last's target, under the run's minimum
// confidence and with the narrowing findings of every language patterns roots
// withheld. Facts are merged only where last keeps the schema reader, so a
// run that left the schema language out merges as one that never had it.
func merged(outcomes []source.Outcome, last *plan.Plan, accepted []string, version string, minimum vocab.Class, patterns []string) (*report.Report, error) {
	read := slices.ContainsFunc(last.Sources, func(s plan.Source) bool { return s.InProcess })
	inputs := make([]merge.Input, 0, len(outcomes))
	for i := range outcomes {
		if !outcomes[i].Omitted {
			in := merge.Input{Report: outcomes[i].Report, Digest: outcomes[i].Digest}
			if read {
				in.Facts = outcomes[i].Facts
			}
			inputs = append(inputs, in)
		}
	}
	conformance, err := merge.Conformance()
	if err != nil {
		return nil, err
	}
	var languages []vocab.Language
	for i := range inputs {
		languages = append(languages, inputs[i].Report.Analyzer.Languages...)
	}
	caller := &merge.Caller{
		SchemaVersion:   vocab.SchemaVersion,
		ContractVersion: vocab.ContractVersion,
		Name:            Product,
		Version:         version,
		MinConfidence:   minimum,
		Conformance:     conformance,
		RootedLanguages: merge.RootedLanguages(languages, patterns),
	}
	if len(inputs) > 0 {
		return merge.Merge(inputs, accepted, caller)
	}
	// The root is relative to the directory every analyzer runs in, as an
	// analyzer's report names it.
	root, err := filepath.Rel(last.Dir, last.Scope.Target.Path)
	if err != nil {
		return nil, err
	}
	return merge.None(accepted, caller, report.Target{Root: filepath.ToSlash(root), Identity: last.Scope.Target.ID}), nil
}

// writeFiles writes every rendering the formats name that is a file beside
// the merged report, in their order. The SARIF rendering hashes the source
// lines its results name, which it reads below the target root.
func writeFiles(ctx context.Context, dir *rundir.Dir, req *Request, r *report.Report) ([]rendering, error) {
	root, err := os.OpenRoot(req.Root)
	if err != nil {
		return nil, failure.Wrap(vocab.RunUnwrittenOutput, fmt.Errorf("render beside the merged report: %w", err))
	}
	defer func() { _ = root.Close() }()
	opts := *req.Render
	opts.Read = func(path string) ([]byte, error) { return root.ReadFile(filepath.FromSlash(path)) }
	var written []rendering
	for _, format := range req.Resolved.Config.Reporters.Formats {
		suffix := renderings[format]
		if suffix == "" {
			continue
		}
		var document bytes.Buffer
		if err := render.Render(&document, format, r, &opts); err != nil {
			return written, failure.Wrap(vocab.RunUnwrittenOutput, fmt.Errorf("render %s beside the merged report: %w", format, err))
		}
		if err := dir.WriteRendering(ctx, suffix, document.Bytes()); err != nil {
			return written, err
		}
		written = append(written, rendering{Format: format, Path: dir.Rendering(suffix)})
	}
	return written, nil
}
