package findings

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/config"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/exempt"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/liveness"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
	"golang.org/x/tools/txtar"
)

func TestMain(m *testing.M) {
	if err := testsupport.WaitOnTheToolchain(); err != nil {
		fmt.Fprintf(os.Stderr, "set the test parallelism: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// The build configuration every fixture of this package is loaded for, stated
// rather than read, so a fixture's expected configuration identifiers are the same
// on every machine.
const (
	fixtureOS   = "linux"
	fixtureArch = "amd64"
)

// detectors are the exemption classes a findings pass runs behind, which is every
// class the analyzer computes: a kind reports what the exemptions did not hold
// back, so a fixture measured without them would report symbols a run never sees.
var detectors = map[vocab.Exemption]exempt.Detector{
	vocab.InterfaceSatisfaction: exempt.InterfaceSatisfactionDetector,
	vocab.EncodingReflection:    exempt.EncodingReflectionDetector,
	vocab.FormatVerbContract:    exempt.FormatVerbContractDetector,
	vocab.ErrorsDuckTyping:      exempt.ErrorsDuckTypingDetector,
	vocab.EnumGroup:             exempt.EnumGroupDetector,
	vocab.GeneratedFile:         exempt.GeneratedFileDetector,
	vocab.LinknameCgoAsmPlugin:  exempt.LinknameCgoAsmPluginDetector,
	vocab.TemplateField:         exempt.TemplateFieldDetector,
	vocab.ReflectiveLookup:      exempt.ReflectiveLookupDetector,
}

// fixtureConfiguration is the one build configuration a fixture is analyzed under
// unless a test names more.
func fixtureConfiguration() load.Configuration {
	return load.Configuration{ID: fixtureOS + "-" + fixtureArch, OS: fixtureOS, Arch: fixtureArch}
}

// applicationConfig is the resolved configuration of a target whose every caller is
// in the graph.
func applicationConfig() config.Config {
	resolved := defaultConfig()
	resolved.Target.Kind = report.TargetKindApplication
	return resolved
}

// libraryConfig is the resolved configuration of a target whose published API has
// callers outside the graph, with every finding reported whatever its class, so a
// test reads what each kind decides rather than what the minimum withholds.
func libraryConfig() config.Config {
	resolved := defaultConfig()
	resolved.Target.Kind = report.TargetKindLibrary
	resolved.Analysis.MinConfidence = vocab.Possible
	return resolved
}

// extract writes one txtar archive of testdata into a directory of its own and
// returns the directory, which is the target root the load resolves.
func extract(t *testing.T, archive string) string {
	t.Helper()

	parsed, err := txtar.ParseFile(filepath.Join("testdata", archive))
	if err != nil {
		t.Fatalf("Setup: parse testdata/%s: %v", archive, err)
	}
	dir := sandbox.Dir(t)
	for _, f := range parsed.Files {
		path := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := sandbox.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("Setup: create %s: %v", filepath.Dir(path), err)
		}
		if err := sandbox.WriteFile(path, f.Data, 0o600); err != nil {
			t.Fatalf("Setup: write %s: %v", path, err)
		}
	}
	return dir
}

// loadScope resolves one scope through the production load, so the Need bits the
// passes depend on have one owner.
func loadScope(t *testing.T, doc scope.Document, c load.Configuration) *load.Result {
	t.Helper()

	result, err := load.NewMatrix(testsupport.Topology(t.Context(), t, doc)).Load(t.Context(), &c)
	if err != nil {
		t.Fatalf("Setup: load.Load(%s, %s): %v", doc.Target.Path, c.ID, err)
	}
	return &result
}

// consumerIDs is the module path of every consumer one load resolved, in the order
// the scope declared them.
func consumerIDs(result *load.Result) []string {
	ids := make([]string, 0, len(result.Consumers))
	for _, one := range result.Consumers {
		ids = append(ids, one.ID)
	}
	return ids
}

// generatedPaths is every generated file of the load, keyed by the target-relative
// path the inventory spells its positions with. It asks the same owner the
// exemption class asks, so a fixture and a run agree on which files are generated.
func generatedPaths(t *testing.T, per []Configured) map[string]bool {
	t.Helper()

	paths := make(map[string]bool)
	for _, one := range per {
		for _, g := range one.Facts.Generated() {
			paths[g.Path] = true
		}
	}
	return paths
}

// identifiers is the identifier of every configuration of a matrix, in order.
func identifiers(configurations []load.Configuration) []string {
	ids := make([]string, len(configurations))
	for i, c := range configurations {
		ids[i] = c.ID
	}
	return ids
}

// packageEmitters is a copy of [Emitters] a test may change. The once rule is
// measured over it: one position carries one finding, so the kinds agree on
// precedence or a pass over any fixture fails.
func packageEmitters() map[vocab.Code]Emitter { return maps.Clone(Emitters) }

// fixtures is every one-module archive under testdata, which is every fixture of every
// kind of this package but the archives of testdata/sections, which hold a consumer.
func fixtures(t *testing.T) []string {
	t.Helper()

	entries, err := filepath.Glob(filepath.Join("testdata", "*.txtar"))
	if err != nil {
		t.Fatalf("Setup: list testdata: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("Setup: testdata holds no archive, so a measurement over every fixture measures nothing")
	}
	archives := make([]string, len(entries))
	for i, entry := range entries {
		archives[i] = filepath.Base(entry)
	}
	return archives
}

// setup is the resolved configuration a fixture is analyzed under.
type setup int

const (
	asApplication setup = iota
	asLibrary
)

// resolved is the configuration one setup names.
func (s setup) resolved() config.Config {
	if s == asLibrary {
		return libraryConfig()
	}
	return applicationConfig()
}

// table names an emitter table a pass over a fixture computes the findings of.
type table int

const (
	everyKind table = iota
	intraFunctionKinds
)

// emitters is the table one name stands for.
func (tb table) emitters() map[vocab.Code]Emitter {
	if tb == intraFunctionKinds {
		return intraFuncEmitters()
	}
	return packageEmitters()
}

// analysisKey is one fixture analysis: the archive, the setup and the table.
type analysisKey struct {
	archive string
	setup   setup
	table   table
}

// analyses holds every fixture analysis the package's tests built.
var analyses testsupport.Memo[analysisKey, passed]

// analysisOf is what one table's pass answers over one archive under one
// setup, analyzed once for every test that reads it.
func analysisOf(t *testing.T, archive string, s setup, tb table) passed {
	t.Helper()

	key := analysisKey{archive: archive, setup: s, table: tb}
	return testsupport.Detached(t, analyses.Of(t, key, func(t *testing.T) passed {
		return computed(t, inputOf(t, archive, s.resolved(), Consumers{}), tb.emitters())
	}))
}

// computed runs the part and artifact emitters of one table over in, as
// [Facts] runs them, and fails the test where the pass refuses a finding,
// because a refusal is a defect in an emitter rather than an answer.
func computed(t *testing.T, in *Input, emitters map[vocab.Code]Emitter) passed {
	t.Helper()

	found, err := computeOf(in, emitters)
	if err != nil {
		t.Fatalf("Facts() = error %v, want the findings of the pass", err)
	}
	return found
}

// computeOf is the findings the emitters of one table return over in, in
// the vocabulary's order, with the pass's error.
func computeOf(in *Input, emitters map[vocab.Code]Emitter) (passed, error) {
	a, err := newPass(in)
	if err != nil {
		return passed{}, err
	}
	found, err := a.phase(vocabularyKinds(), emitters)
	return passed{Findings: found}, err
}

// passed is what one table's emitters found over a fixture, in the
// vocabulary's order.
type passed struct {
	Findings []Finding
}

// inputOf extracts one archive and builds what every kind reads from it, over the
// production path: one load per configuration, the three passes, the exemption
// classes and the merge.
func inputOf(t *testing.T, archive string, resolved config.Config, consumers Consumers,
	configurations ...load.Configuration,
) *Input {
	t.Helper()

	dir := extract(t, archive)
	doc, err := scope.ForDir(dir)
	if err != nil {
		t.Fatalf("Setup: scope.ForDir(%s): %v", dir, err)
	}
	return inputOfScope(t, doc, resolved, consumers, configurations...)
}

// inputOfScope is inputOf over one resolved scope. The consumer set is the
// load's own where the scope declared consumers, as the composition root
// reads it; a scope that declares none leaves the caller's value standing.
func inputOfScope(t *testing.T, doc scope.Document, resolved config.Config, consumers Consumers,
	configurations ...load.Configuration,
) *Input {
	t.Helper()

	if len(configurations) == 0 {
		configurations = []load.Configuration{fixtureConfiguration()}
	}
	options := exempt.Options{
		TemplateDelimiters: exempt.Delimiters{
			Left:  resolved.Analysis.TemplateDelimiters.Left,
			Right: resolved.Analysis.TemplateDelimiters.Right,
		},
		TemplateDirs:     resolved.Analysis.TemplateDirs,
		IncludeGenerated: resolved.Analysis.IncludeGenerated,
	}
	mode := facts.Mode{Production: true}
	rootOptions := roots.RootOptions{
		Patterns:     resolved.Roots.Patterns,
		PublishedAPI: resolved.Target.Kind == report.TargetKindLibrary,
	}
	per := make([]Configured, len(configurations))
	passes := make([]liveness.Configured, len(configurations))
	classes := make([]roots.TestClasses, len(configurations))
	var loadedConsumers []string
	for i, c := range configurations {
		result := loadScope(t, doc, c)
		loadedConsumers = consumerIDs(result)
		inv, err := inventory.Of(result, doc.Target.Path, os.ReadFile)
		if err != nil {
			t.Fatalf("Setup: inventory.Of(%s): %v", c.ID, err)
		}
		resolver, err := resolve.New(result, inv)
		if err != nil {
			t.Fatalf("Setup: resolve.New(%s): %v", c.ID, err)
		}
		index, err := facts.NewIndex(result, resolver)
		if err != nil {
			t.Fatalf("Setup: facts.NewIndex(%s): %v", c.ID, err)
		}
		rooted, _ := roots.Roots(result, resolver, inv.Symbols, rootOptions)
		classes[i] = roots.ClassifyTestSupport(result, inv.Symbols, rooted, rootOptions.PublishedAPI)
		per[i] = Configured{Result: result, Resolve: resolver, Facts: index, Symbols: inv.Symbols}
		passes[i] = liveness.Configured{Symbols: inv.Symbols, Roots: rooted, Interfaces: index.Interfaces()}
	}
	tests := roots.MatrixTests(classes)
	for i := range per {
		references, _, err := facts.References(per[i].Result, per[i].Resolve, per[i].Symbols, tests)
		if err != nil {
			t.Fatalf("Setup: facts.References(%s): %v", configurations[i].ID, err)
		}
		passes[i].References = references
	}
	merged, err := liveness.Merge(passes, tests)
	if err != nil {
		t.Fatalf("Setup: liveness.Merge(%s): %v", doc.Target.Path, err)
	}
	var exemptions, testEvidence []exempt.Exemption
	arriving := make(map[inventory.SymbolID]bool)
	locals := make(map[inventory.Offset]string)
	for i := range per {
		program, err := exempt.NewProgram(&exempt.Loaded{
			Result: per[i].Result, Resolve: per[i].Resolve, Facts: per[i].Facts, Symbols: per[i].Symbols,
			Root: doc.Target.Path, Read: os.ReadFile, ReadDir: os.ReadDir, Stat: os.Stat,
			References: merged.References, Options: options, Mode: mode,
		})
		if err != nil {
			t.Fatalf("Setup: exempt.NewProgram(%s): %v", configurations[i].ID, err)
		}
		held, err := exempt.Compute(program, detectors)
		if err != nil {
			t.Fatalf("Setup: exempt.Compute(%s): %v", configurations[i].ID, err)
		}
		exemptions = append(exemptions, held.Held...)
		testEvidence = append(testEvidence, held.TestEvidence...)
		for _, id := range held.Arriving {
			arriving[id] = true
		}
		for j := range held.Locals {
			locals[held.Locals[j].Declared] = held.Locals[j].Class
		}
	}
	if len(loadedConsumers) > 0 {
		consumers = Consumers{Declared: loadedConsumers, Loaded: loadedConsumers, Complete: resolved.Consumers.Complete}
	}
	refs := make(map[inventory.SymbolID]string, len(merged.Symbols))
	for i := range merged.Symbols {
		refs[merged.Symbols[i].ID] = merged.Symbols[i].Ref
	}
	generated := generatedPaths(t, per)
	return &Input{
		Config:       &resolved,
		Root:         doc.Target.Path,
		Merged:       &merged,
		Refs:         refs,
		Exempt:       merged.Uncalled.Withdrawn(exemptions),
		TestEvidence: merged.Uncalled.Withdrawn(testEvidence),
		Generated:    func(path string) bool { return generated[path] },
		Matrix:       identifiers(configurations),
		Per:          configs(per),
		Consumers:    consumers,
		Mode:         mode,

		Arriving:       arriving,
		RetainedLocals: locals,
	}
}

// findingOf is the finding one code reports about the symbol one name spells.
func findingOf(t *testing.T, findings []Finding, code vocab.Code, name string) Finding {
	t.Helper()

	for i := range findings {
		if findings[i].Code == code && findings[i].Symbol.Name == name {
			return findings[i]
		}
	}
	t.Fatalf("the pass reports no %s finding about %s: it reports %v", code, name, summary(findings))
	return Finding{}
}

// summary is one line per finding, for a failure message that has to say what the
// pass did report.
func summary(findings []Finding) []string {
	lines := make([]string, len(findings))
	for i := range findings {
		lines[i] = string(findings[i].Code) + " " + findings[i].Symbol.Name
	}
	return lines
}

// defaultConfig is the configuration every default states, of an application:
// what a repository configuration naming the target kind alone resolves to.
func defaultConfig() config.Config {
	resolved, err := config.Resolve(&config.Inputs{Repository: config.Document{
		Path: "deadset.json", Data: []byte(`{"target": {"kind": "application"}}`),
	}})
	if err != nil {
		panic(err)
	}
	return resolved.Config
}

// configs is a run's configurations held in memory, as [Loads] reads them.
type configs []Configured

func (c configs) Len() int { return len(c) }

func (c configs) At(config int) (*Configured, error) { return &c[config], nil }

// fataler is what a helper needs of the test that calls it to stop it.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// mustPass is [newPass] over in, stopping the test where it fails.
func mustPass(t fataler, in *Input) *pass {
	t.Helper()
	a, err := newPass(in)
	if err != nil {
		t.Fatalf("newPass: %v", err)
	}
	return a
}
