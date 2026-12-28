package corpus

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// HostEnvironment is the platform every fixture's expectations name as the
// host's, set for a Command run after the caller's environment and before Env
// as the go command reads its default target, so a Go analyzer derives the same
// host configuration on every machine (runner.load).
var HostEnvironment = []string{"GOOS=linux", "GOARCH=amd64"}

// Analyzer is the product a run answers the corpus or the command-line
// cases through. Host answers each analysis of a fixture's rendering; Command
// is the program and any leading arguments a case's command line runs, a verb
// and its options following.
type Analyzer struct {
	Host     func(ctx context.Context, in *Invocation) *Answered
	Language string
	Env      []string
	Command  []string
	// Worker reports that the product's JavaScript worker is installed where
	// the run finds it; a command-line case that starts the worker is skipped
	// without one.
	Worker bool
}

// Options narrow and shape one run.
type Options struct {
	// Scratch is the directory each fixture's scratch copy is made in; the
	// system's temporary directory when empty.
	Scratch string
	// Fixtures names the fixtures to answer; every selected one when empty.
	Fixtures []string
	// Jobs is how many fixtures run at once; one when below one.
	Jobs int
}

// The file names the run writes and reads in a fixture's scratch directory.
const (
	nodeModules   = "node_modules"
	renderingDir  = "rendering"
	runnerReason  = "Written by the conformance run to check that the finding it names is suppressed."
	ignoreSummary = "The adjudications the conformance run writes for its suppression phase."
)

// errFixture is a fixture the runner could not complete, recorded as its failure.
var errFixture = errors.New("fixture")

func fixtureError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errFixture, fmt.Sprintf(format, args...))
}

// Run answers every fixture of the corpus in fsys that lists the analyzer's
// language through the analyzer's command line, in two phases, and returns the
// results. An error means the run itself could not proceed; a fixture the runner
// could not complete is a failed row.
func Run(ctx context.Context, fsys fs.FS, analyzer *Analyzer, options Options) (*Results, error) {
	doc, err := ReadDocument(fsys)
	if err != nil {
		return nil, err
	}
	selected, err := selectFixtures(fsys, doc, analyzer.Language, options.Fixtures)
	if err != nil {
		return nil, err
	}
	r := &runner{analyzer: *analyzer, options: options, rows: map[string]bool{}}
	for _, kind := range doc.SubjectShapes.Row {
		r.rows[kind] = true
	}
	rows := make([]FixtureResult, len(selected))
	work := make(chan int)
	var wg sync.WaitGroup
	for range max(options.Jobs, 1) {
		wg.Go(func() {
			for i := range work {
				rows[i] = r.answerFixture(ctx, selected[i])
			}
		})
	}
	for i := range selected {
		work <- i
	}
	close(work)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	results := &Results{Language: analyzer.Language, Fixtures: rows}
	results.tally()
	return results, nil
}

// selectFixtures loads every fixture whose expectation file lists the language,
// or of those only the ones named.
func selectFixtures(fsys fs.FS, doc *Document, language string, named []string) ([]*Fixture, error) {
	names, err := fixtureNames(fsys)
	if err != nil {
		return nil, err
	}
	var selected []*Fixture
	for _, name := range names {
		if len(named) > 0 && !slices.Contains(named, name) {
			continue
		}
		fixture, err := loadFixture(fsys, doc, name)
		if err != nil {
			return nil, fmt.Errorf("fixture %s: %w", name, err)
		}
		if slices.Contains(fixture.Expect.Languages, language) {
			selected = append(selected, fixture)
		}
	}
	return selected, nil
}

// invoke runs one command line of the analyzer in dir and returns its standard output,
// its standard error and its exit code; err is a failure to run it at all. A
// non-empty interrupt is a path: once a file is there, the run is sent an
// interrupt.
func invoke(ctx context.Context, analyzer *Analyzer, dir, interrupt string, args ...string) (stdout []byte, stderr string, code int, err error) {
	argv := append(slices.Clone(analyzer.Command[1:]), args...)
	cmd := exec.CommandContext(ctx, analyzer.Command[0], argv...) //nolint:gosec // the analyzer under test, named by its caller
	cmd.Dir = dir
	// Environ, with Dir set, names dir in PWD: a run reads its directory as the case
	// spells it, not as the inherited PWD would leave it, resolved past every link.
	cmd.Env = append(append(cmd.Environ(), HostEnvironment...), analyzer.Env...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Start(); err != nil {
		return nil, "", 0, fmt.Errorf("run %s: %w", analyzer.Command[0], err)
	}
	stop := make(chan struct{})
	if interrupt != "" {
		go interruptOnce(func() { _ = cmd.Process.Signal(os.Interrupt) }, interrupt, stop) // a run that already ended is not interrupted
	}
	runErr := cmd.Wait()
	close(stop)
	if exit, exited := errors.AsType[*exec.ExitError](runErr); exited {
		return out.Bytes(), errOut.String(), exit.ExitCode(), nil
	}
	if runErr != nil {
		return nil, "", 0, fmt.Errorf("run %s: %w", analyzer.Command[0], runErr)
	}
	return out.Bytes(), errOut.String(), 0, nil
}

// interruptOnce calls interrupt once a file is at marker, unless stop closes
// first.
func interruptOnce(interrupt func(), marker string, stop <-chan struct{}) {
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			if _, err := os.Stat(marker); err == nil {
				interrupt()
				return
			}
		}
	}
}

// classLines counts the lines of stderr a group prefix of failure_classes opens.
func classLines(stderr string) int {
	n := 0
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, vocab.SetupFailurePrefix) || strings.HasPrefix(line, vocab.RunFailurePrefix) {
			n++
		}
	}
	return n
}

type runner struct {
	rows     map[string]bool
	analyzer Analyzer
	options  Options
}

// scratch is one fixture's run: where it is copied and the documents both
// analyses read.
type scratch struct {
	dir       string
	rendering string
	scope     bool
}

func (r *runner) answerFixture(ctx context.Context, fixture *Fixture) FixtureResult {
	row, err := r.answer(ctx, fixture)
	if err != nil {
		row = FixtureResult{
			Fixture: fixture.Name, Result: Fail, Expectations: []ExpectationResult{}, Unexpected: []Unexpected{},
			Message: strings.TrimPrefix(err.Error(), errFixture.Error()+": "),
		}
	}
	if fixture.Expect.Pending != "" {
		row.Result = Pending
	}
	return row
}

func (r *runner) answer(ctx context.Context, fixture *Fixture) (FixtureResult, error) {
	expect := &fixture.Expect
	rendering := fixture.Renderings[r.analyzer.Language]
	dir, err := os.MkdirTemp(r.options.Scratch, "deadset-corpus-")
	if err != nil {
		return FixtureResult{}, err
	}
	defer os.RemoveAll(dir)
	sites, err := resolve(expect, &rendering.Manifest)
	if err != nil {
		return FixtureResult{}, fixtureError("%v", err)
	}
	at := &scratch{dir: dir, rendering: filepath.Join(dir, renderingDir), scope: len(expect.Consumers) > 0}
	before, err := at.prepare(expect, rendering, r.analyzer.Language)
	if err != nil {
		return FixtureResult{}, err
	}
	if expect.SetupFailure != nil {
		return r.setupFixture(ctx, at, fixture.Name, expect.SetupFailure)
	}
	first, err := r.analyze(ctx, at, "first")
	if err != nil {
		return FixtureResult{}, err
	}
	rows := slices.SortedFunc(slices.Values(expect.Expect), func(a, b Row) int { return strings.Compare(a.Symbol, b.Symbol) })
	held := make([]ExpectationResult, len(rows))
	for i := range rows {
		actual, message := answerOf(expect, &rows[i], sites, &rendering.Manifest, first)
		held[i] = ExpectationResult{Symbol: rows[i].Symbol, Result: Fail, Actual: actual, Message: message}
	}
	written, err := r.suppressionPhase(ctx, at, expect, sites, first, rows, held)
	if err != nil {
		return FixtureResult{}, err
	}
	if written != "" {
		before[path.Join(TargetDir, suppress.IgnoreFileName)] = written
	}
	after, err := digests(at.rendering)
	if err != nil {
		return FixtureResult{}, err
	}
	if !maps.Equal(after, before) {
		return FixtureResult{}, fixtureError("the analyses changed a file of the rendering")
	}
	for i := range rows {
		decide(&held[i])
	}
	return r.fixtureResult(fixture, sites, first, held), nil
}

// prepare writes the rendering, the configuration document and the scope
// document of one fixture, and returns the digests of the rendering's files.
func (at *scratch) prepare(expect *Expectation, rendering *Rendering, language string) (map[string]string, error) {
	before, err := writeRendering(at.rendering, rendering)
	if err != nil {
		return nil, err
	}
	config, err := configOf(expect, &rendering.Manifest, language)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(at.dir, "deadset.json"), config, 0o600); err != nil {
		return nil, err
	}
	if at.scope {
		if err := os.WriteFile(filepath.Join(at.dir, "scope.json"), scopeOf(expect, at.rendering), 0o600); err != nil {
			return nil, err
		}
	}
	return before, nil
}

// Render writes one fixture's rendering for the language into dir as a run
// answers it, with its configuration and scope documents, and returns the
// options a run passes every verb, whose relative paths are read from dir.
//
//deadset:ignore DS1102 -- the explain test of cmd/deadset runs the program over a fixture through it
func Render(fixture *Fixture, language, dir string) ([]string, error) {
	rendering, ok := fixture.Renderings[language]
	if !ok {
		return nil, fmt.Errorf("fixture %s has no %s rendering", fixture.Name, language)
	}
	at := &scratch{dir: dir, rendering: filepath.Join(dir, renderingDir), scope: len(fixture.Expect.Consumers) > 0}
	if _, err := at.prepare(&fixture.Expect, rendering, language); err != nil {
		return nil, err
	}
	return at.options(), nil
}

// fixtureResult is the fixture's row from its decided expectations and the
// fixture-level members its first report answers.
func (r *runner) fixtureResult(fixture *Fixture, sites map[string]lineSite, first *analysis, held []ExpectationResult) FixtureResult {
	rendering := fixture.Renderings[r.analyzer.Language]
	expect, manifest := &fixture.Expect, &rendering.Manifest
	unexpected := unexpectedOf(first.report, expect, sites)
	var messages []string
	for _, message := range []string{
		notBuiltDifference(manifest, first.report),
		skipDifferences(expect, manifest, first.report),
		noteDifferences(expect, first.report),
		conventionDifferences(expect, first.report),
		inEffectDifference(expect, first.report),
	} {
		if message != "" {
			messages = append(messages, message)
		}
	}
	result := Pass
	if len(unexpected) > 0 || len(messages) > 0 || slices.ContainsFunc(held, func(row ExpectationResult) bool { return row.Result == Fail }) {
		result = Fail
	}
	return FixtureResult{Fixture: fixture.Name, Result: result, Expectations: held, Unexpected: unexpected, Message: strings.Join(messages, "; ")}
}

// writeRendering writes the rendering's files below dir, an installed tree under
// the name node_modules, and returns each file's digest by its rendered path.
// Every write goes through a root opened on dir, so no file name leaves it.
func writeRendering(dir string, rendering *Rendering) (map[string]string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, name := range rendering.Sorted() {
		if err := writeInRoot(root, installedAs(name), rendering.Files[name], 0o600); err != nil {
			return nil, err
		}
	}
	return digests(dir)
}

// writeInRoot writes data to name, a slash path below root, making its
// parent directories.
func writeInRoot(root *os.Root, name string, data []byte, mode os.FileMode) error {
	if err := root.MkdirAll(path.Dir(name), 0o750); err != nil {
		return err
	}
	return root.WriteFile(name, data, mode)
}

// installedAs is a rendering path with an installed directory at the rendering
// root or in the target named node_modules, as the corpus layout states.
func installedAs(name string) string {
	for _, prefix := range installedPrefixes {
		if rest, below := strings.CutPrefix(name, prefix); below {
			return strings.TrimSuffix(prefix, InstalledDir+"/") + nodeModules + "/" + rest
		}
	}
	return name
}

// digests is the SHA-256 of every file below dir, by its slash path from dir.
func digests(dir string) (map[string]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	tree := root.FS()
	held := map[string]string{}
	err = fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		data, readErr := fs.ReadFile(tree, p)
		if readErr != nil {
			return readErr
		}
		held[p] = fmt.Sprintf("%x", sha256.Sum256(data))
		return nil
	})
	return held, err
}

// disabledExemptions writes the classes the fixture switches off into the
// document's exemptions.disabled, where it names any.
func disabledExemptions(expect *Expectation, doc map[string]any) {
	if len(expect.DisabledExemptions) == 0 {
		return
	}
	disabled := make([]string, 0, len(expect.DisabledExemptions))
	for _, one := range expect.DisabledExemptions {
		disabled = append(disabled, one.Class)
	}
	doc["exemptions"] = map[string]any{"disabled": disabled}
}

// configOf is the configuration document the fixture is answered under: its
// target kind and every key its members name, each other key left at its
// default.
func configOf(expect *Expectation, manifest *Manifest, language string) ([]byte, error) {
	doc := map[string]any{"target": map[string]any{"kind": expect.TargetKind}}
	analysis := map[string]any{}
	section := map[string]any{}
	if expect.MinConfidence != "" {
		analysis["min_confidence"] = expect.MinConfidence
	}
	if expect.GeneratedFiles != "" {
		analysis["generated_files"] = expect.GeneratedFiles
	}
	if expect.ConsumerTests != "" {
		analysis["consumer_tests"] = expect.ConsumerTests
	}
	if err := closedWorld(expect, manifest, language, doc, analysis, section); err != nil {
		return nil, err
	}
	if len(analysis) > 0 {
		doc["analysis"] = analysis
	}
	if len(expect.Severity) > 0 {
		doc["severity"] = expect.Severity
	}
	disabledExemptions(expect, doc)
	if len(expect.ConfiguredRoots) > 0 {
		patterns := make([]string, 0, len(expect.ConfiguredRoots))
		for _, name := range slices.Sorted(maps.Keys(expect.ConfiguredRoots)) {
			patterns = append(patterns, expect.ConfiguredRoots[name])
		}
		doc["roots"] = map[string]any{"patterns": patterns}
	}
	configuredDeclarations(expect, section)
	if len(expect.EntryFiles) > 0 {
		section["entry_files"] = expect.EntryFiles
	}
	if len(expect.ImportPaths) > 0 {
		section["import_paths"] = expect.ImportPaths
	}
	if len(expect.DisabledConventions) > 0 {
		section["disabled_conventions"] = expect.DisabledConventions
	}
	if len(section) > 0 {
		doc[language] = section
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// closedWorld sets the keys each fact of the closed_world member names: the
// consumers complete, the matrix complete over the manifest's configurations,
// and the language's roots_complete where its section has the key.
func closedWorld(expect *Expectation, manifest *Manifest, language string, doc, analysis, section map[string]any) error {
	for _, fact := range expect.ClosedWorld {
		switch fact {
		case worldConsumers:
			doc["consumers"] = map[string]any{"complete": true}
		case worldMatrix:
			configurations, err := declaredMatrix(manifest.Configurations)
			if err != nil {
				return err
			}
			analysis["matrix"] = map[string]any{"complete": true}
			analysis["configurations"] = configurations
		case worldRoots:
			if hasRootsComplete(language) {
				section["roots_complete"] = true
			}
		default:
			return fixtureError("the expectation file declares the closed-world fact %q", fact)
		}
	}
	return nil
}

// configuredDeclarations writes each configured declaration under its key in
// ascending order of logical name, an entry of a lifecycle contract's list as
// one contract of its own holding that entry and its members.
func configuredDeclarations(expect *Expectation, section map[string]any) {
	for _, name := range slices.Sorted(maps.Keys(expect.ConfiguredDeclarations)) {
		declared := expect.ConfiguredDeclarations[name]
		_, key, _ := strings.Cut(declared.Key, ".")
		var entry any = declared.Entry
		if contract, list, lifecycle := strings.Cut(key, "."); lifecycle {
			key = contract
			entry = map[string]any{list: []map[string]string{declared.Entry}, "members": slices.Concat([]string{}, declared.Members)}
		}
		held, _ := section[key].([]any)
		section[key] = append(held, entry)
	}
}

// hasRootsComplete reports whether the configuration gives the language a
// roots_complete key, the key a closed-world roots fact sets.
func hasRootsComplete(language string) bool {
	_, declared := vocab.ConfigKeyOf(vocab.Key(language + ".roots_complete"))
	return declared
}

// declaredMatrix is the platform configurations a manifest's identifiers name:
// the operating system, the architecture and any tags joined by hyphens.
func declaredMatrix(identifiers []string) ([]map[string]any, error) {
	declared := make([]map[string]any, 0, len(identifiers))
	for _, id := range identifiers {
		parts := strings.Split(id, "-")
		if len(parts) < 2 {
			return nil, fixtureError("the manifest declares the configuration %q, and an identifier names an operating system and an architecture", id)
		}
		entry := map[string]any{"id": id, "os": parts[0], "arch": parts[1]}
		if len(parts) > 2 {
			entry["tags"] = parts[2:]
		}
		declared = append(declared, entry)
	}
	return declared, nil
}

// scopeOf is the scope document naming each consumer of the fixture beside the
// target, by absolute path, so the rendering holds no file the runner added.
func scopeOf(expect *Expectation, rendering string) []byte {
	type entry struct {
		Path string `json:"path"`
		Role string `json:"role"`
	}
	doc := struct {
		Target    entry   `json:"target"`
		Consumers []entry `json:"consumers"`
	}{Target: entry{Path: filepath.Join(rendering, TargetDir), Role: "target"}}
	for _, name := range expect.Consumers {
		doc.Consumers = append(doc.Consumers, entry{Path: filepath.Join(rendering, name), Role: "consumer"})
	}
	data, _ := json.Marshal(doc) //nolint:errchkjson // strings only
	return append(data, '\n')
}

// options is the options naming the scratch copy's target, configuration
// and scope documents, relative paths read from its directory, as a reader in
// process takes them.
func (at *scratch) options() []string {
	args := []string{"--target=" + path.Join(renderingDir, TargetDir), "--config=" + filepath.Join(at.dir, "deadset.json")}
	if at.scope {
		args = append(args, "--scope="+filepath.Join(at.dir, "scope.json"))
	}
	return args
}

// invocation is one in-process analysis of the scratch copy in the
// runner's language.
func (r *runner) invocation(at *scratch) *Invocation {
	in := &Invocation{Target: filepath.Join(at.rendering, TargetDir), Config: filepath.Join(at.dir, "deadset.json"), Language: vocab.Language(r.analyzer.Language)}
	if at.scope {
		in.Scope = filepath.Join(at.dir, "scope.json")
	}
	return in
}

// analysis is what one analysis of the rendering answered: its report, and
// the exemption classes that hold each declaration, by its site.
type analysis struct {
	report   *wireReport
	retained map[lineSite][]string
}

// analyze runs one analysis and decodes its report, held to the report
// schema.
func (r *runner) analyze(ctx context.Context, at *scratch, phase string) (*analysis, error) {
	answered := r.analyzer.Host(ctx, r.invocation(at))
	if answered.Code != vocab.ExitClean && answered.Code != vocab.ExitFindings {
		return nil, fixtureError("the %s analysis exited %d: %s", phase, answered.Code, strings.TrimSpace(answered.Stderr))
	}
	held := &analysis{report: &wireReport{}, retained: answered.Retained}
	if invalid := validateReport(answered.Report); invalid != nil {
		return nil, fixtureError("the %s report does not meet the report schema: %v", phase, invalid)
	}
	if undecoded := json.Unmarshal(answered.Report, held.report); undecoded != nil {
		return nil, fixtureError("the %s report: %v", phase, undecoded)
	}
	return held, nil
}

// setupFixture answers a fixture whose run must end with a setup failure.
func (r *runner) setupFixture(ctx context.Context, at *scratch, name string, want *SetupFailure) (FixtureResult, error) {
	answered := r.analyzer.Host(ctx, r.invocation(at))
	findings := 0
	var written wireReport
	if answered.Report != nil && json.Unmarshal(answered.Report, &written) == nil {
		findings = len(written.Findings)
	}
	row := FixtureResult{Fixture: name, Result: Pass, Expectations: []ExpectationResult{}, Unexpected: []Unexpected{}}
	if message := setupFailureDifference(want, answered.Code, answered.Stderr, findings); message != "" {
		row.Result, row.Message = Fail, message
	}
	return row, nil
}

// setupFailureDifference is why one run's end does not answer the fixture's
// setup failure, or "".
func setupFailureDifference(want *SetupFailure, code int, stderr string, findings int) string {
	prefix := vocab.SetupFailurePrefix + want.Class + ": "
	named := false
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, prefix) && !slices.ContainsFunc(want.Names, func(name string) bool { return !strings.Contains(line, name) }) {
			named = true
		}
	}
	var held []string
	if code != vocab.ExitFailure {
		held = append(held, fmt.Sprintf("want exit %d, got %d", vocab.ExitFailure, code))
	}
	if findings > 0 {
		held = append(held, fmt.Sprintf("want no finding, got %d", findings))
	}
	if n := classLines(stderr); n != 1 {
		held = append(held, fmt.Sprintf("want exactly one class line, got %d", n))
	}
	if !named {
		quoted, _ := json.Marshal(strings.TrimSpace(stderr)) //nolint:errchkjson // a string
		prefixed, _ := json.Marshal(prefix)                  //nolint:errchkjson // a string
		held = append(held, fmt.Sprintf("want a line starting %s naming %s, got %s", prefixed, strings.Join(want.Names, ", "), quoted))
	}
	return strings.Join(held, "; ")
}

// decide sets one row's outcome: a pass when the answer matches and the
// suppression phase held, and a fail when either does not.
func decide(held *ExpectationResult) {
	if held.Message == "" && held.Suppression != nil && (!held.Suppression.Suppressed || held.Suppression.Stale) {
		held.Message = fmt.Sprintf("the report phase agrees and the suppression phase does not: suppressed is %t and stale is %t",
			held.Suppression.Suppressed, held.Suppression.Stale)
	}
	held.Result = Pass
	if held.Message != "" {
		held.Result = Fail
	}
}
