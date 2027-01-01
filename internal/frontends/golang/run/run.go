// Package run is one analysis of a target as a list of typed stages: a request
// loads ([Load]), prepares the exemptions under one mode ([Loaded.Prepare]), sweeps
// under the suppression records ([Prepared.Sweep]), computes the findings
// ([Swept.Findings]) and assembles the report ([Findings.Report]). Each stage holds
// the one before it, so a later stage is reached only through the earlier ones and
// what an earlier stage computed is computed once.
package run

import (
	"context"
	"fmt"
	"slices"

	"github.com/cplieger/deadset/v2/internal/exhaust"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/config"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/failure"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/findings"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/matrix"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Request is what a verb asks one analysis for, with the flags already resolved.
type Request struct {
	// RunDir is the absolute directory the run was invoked from, which every path
	// a report names is relative to.
	RunDir string

	// Scope is the resolved scope ([scope.Resolve]), and ScopeNamed whether a scope
	// document the invocation named gave it.
	Scope      scope.Document
	Config     config.Config
	ScopeNamed bool

	// Evidence asks for what each exemption rests on ([graph.Evidence]).
	Evidence bool
}

// Loaded is the load stage: the scope, the matrix the target builds, one load and
// one set of passes per configuration, merged into the one inventory every later
// stage answers over.
type Loaded struct {
	req *Request

	// Topology is what every configuration loaded, read once.
	Topology *load.Topology

	Merged *matrix.Merged
	Refs   map[inventory.SymbolID]string

	// Root is the target root every position is rendered against, and Identity
	// the name the scope gives the target, empty where it gives none.
	Root     string
	Identity string

	// Configurations is the matrix the run analyzed, in the order every
	// configuration index names, and loads each one's load.
	Configurations []load.Configuration
	loads          *loads

	// Declared is the consumers the scope declared.
	Declared       []scope.Module
	TestFileRules  []inventory.TestFileRule
	TypeErrorSkips []roots.TypeErrorSkip

	// Unbuilt is every derived configuration the target does not build, which the
	// load dropped from the matrix and a verb names.
	Unbuilt []load.Unbuilt

	mark uint64 // the point the run started from ([exhaust.Mark])
}

// refused is err, or the run failure unreadable-source where the machine refused
// the run a resource after mark ([exhaust.Since]), whatever the stage answered
// from what it could read.
func refused(mark uint64, err error) error {
	if cause := exhaust.Since(mark); cause != nil {
		return failure.Wrap(vocab.RunUnreadableSource, cause)
	}
	return err
}

// Load runs the load stage. A configuration that does not load fails the run with
// nothing computed from the others, because a union missing a configuration
// reports dead what only that configuration uses. A configured string is
// unmatched only where no configuration matched it.
func Load(ctx context.Context, req *Request) (*Loaded, error) {
	mark := exhaust.Mark()
	l, loadErr := loadStage(ctx, req)
	if err := refused(mark, loadErr); err != nil {
		return nil, err
	}
	l.mark = mark
	return l, nil
}

func loadStage(ctx context.Context, req *Request) (*Loaded, error) {
	document := req.Scope
	if !req.ScopeNamed {
		document.Consumers = nameable(req.RunDir, document.Consumers)
	}
	top, err := load.Discover(ctx, document)
	if err != nil {
		return nil, err
	}
	configurations, derived, err := matrixOf(&req.Config, top)
	if err != nil {
		return nil, err
	}
	l := &Loaded{
		req:      req,
		Topology: top,
		Root:     top.Root,
		Identity: document.Target.ID,
		Declared: document.Consumers,
	}
	loader := load.NewMatrix(top)
	library := req.Config.Target.Kind == report.TargetKindLibrary
	l.loads = newLoads(ctx, loader, top.Root, library)
	var elsewhere roots.Elsewhere
	l.Configurations, l.Unbuilt, err = loader.All(ctx, configurations, func(r *load.Result) error {
		one, enumerated := configuredOf(r, top.Root, library)
		if enumerated != nil {
			return enumerated
		}
		elsewhere.Add(r)
		l.loads.add(one)
		return nil
	})
	if err != nil {
		return nil, err
	}
	l.loads.settle()
	var checked []map[load.PackageID]bool
	if derived {
		checked = elsewhere.Of()
	}
	passes, tests, err := l.enumerate(checked)
	if err != nil {
		return nil, err
	}
	merged, err := matrix.Merge(passes, tests)
	if err != nil {
		return nil, err
	}
	l.Merged = &merged
	l.Refs = make(map[inventory.SymbolID]string, len(merged.Symbols))
	for i := range merged.Symbols {
		l.Refs[merged.Symbols[i].ID] = merged.Symbols[i].Ref
	}
	return l, nil
}

// Identifiers is the identifier of every configuration the run analyzed, in matrix
// order.
func (l *Loaded) Identifiers() []string {
	ids := make([]string, len(l.Configurations))
	for i := range l.Configurations {
		ids[i] = l.Configurations[i].ID
	}
	return ids
}

// enumerate runs the passes over every loaded configuration, and returns them with
// the matrix's test classes the reference pass read. A derived matrix checks a file
// against the configurations that compile it elsewhere, which elsewhere holds per
// configuration and a declared matrix leaves nil.
func (l *Loaded) enumerate(elsewhere []map[load.PackageID]bool) ([]matrix.Configured, roots.TestClasses, error) {
	options := roots.RootOptions{
		PublishedAPI: l.req.Config.Target.Kind == report.TargetKindLibrary,
	}
	passes := make([]matrix.Configured, l.loads.Len())
	classes := make([]roots.TestClasses, l.loads.Len())
	for i := range passes {
		one, err := l.loads.At(i)
		if err != nil {
			return nil, roots.TestClasses{}, err
		}
		options := options
		if elsewhere != nil {
			options.CheckedElsewhere = elsewhere[i]
		}
		passes[i], classes[i] = rootsOf(one, options)
		l.TypeErrorSkips = append(l.TypeErrorSkips, roots.TypeErrorSkips(one.Result, one.Resolve, l.Root, options.CheckedElsewhere)...)
	}
	tests := roots.MatrixTests(classes)
	for i := range passes {
		one, err := l.loads.At(i)
		if err != nil {
			return nil, roots.TestClasses{}, err
		}
		references, rules, err := facts.References(one.Result, one.Resolve, one.Symbols, tests)
		if err != nil {
			return nil, roots.TestClasses{}, err
		}
		passes[i].References = references
		l.TestFileRules = greatestPerRule(l.TestFileRules, rules)
	}
	return passes, tests, nil
}

// rootsOf runs the passes over one loaded configuration that come before the
// matrix's test classes: the roots, and the configuration's own test classes, which
// read the roots.
func rootsOf(one *findings.Configured, options roots.RootOptions) (matrix.Configured, roots.TestClasses) {
	found := roots.Roots(one.Result, one.Resolve, one.Symbols, options)
	return matrix.Configured{Symbols: one.Symbols, Roots: found, Interfaces: one.Facts.Interfaces()},
		roots.ClassifyTestSupport(one.Result, one.Symbols, found, options.PublishedAPI)
}

// greatestPerRule folds one configuration's test-file rules into the run's. Every
// configuration classifies the same files by the same rule, so the greater count is
// the one the whole run classified.
func greatestPerRule(held, next []inventory.TestFileRule) []inventory.TestFileRule {
	for _, rule := range next {
		at := slices.IndexFunc(held, func(r inventory.TestFileRule) bool { return r.Rule == rule.Rule })
		switch {
		case at < 0:
			held = append(held, rule)
		case rule.Matched > held[at].Matched:
			held[at].Matched = rule.Matched
		}
	}
	return held
}

// matrixOf is the matrix the configuration lists, or the one the target tree
// implies where it lists none, reporting which; a derived matrix is never
// complete, which only the configuration asserts.
func matrixOf(cfg *config.Config, top *load.Topology) ([]load.Configuration, bool, error) {
	if platforms := cfg.Analysis.Platforms; len(platforms) > 0 {
		configurations := make([]load.Configuration, len(platforms))
		for i, p := range platforms {
			configurations[i] = load.Configuration{ID: p.ID, OS: p.OS, Arch: p.Arch, Tags: p.Tags, Origin: load.Declared}
		}
		return configurations, false, nil
	}
	configurations, err := matrix.Derive(top)
	return configurations, true, err
}

// nameable is the consumers a workspace lists that a report can name, the ones
// under the run directory runDir. The others are workspace readers, which the
// topology counts whatever named the scope.
func nameable(runDir string, consumers []scope.Module) []scope.Module {
	return slices.DeleteFunc(slices.Clone(consumers), func(consumer scope.Module) bool {
		_, err := relativeTo(runDir, consumer.Path)
		return err != nil
	})
}

// relativeTo is one path relative to the directory the run was invoked from,
// runDir, with forward slashes, so two runs over one tree on two machines write the
// same bytes; a path outside that directory has no spelling a report carries.
func relativeTo(runDir, path string) (string, error) {
	relative, inside := scope.RootOf(runDir).PlaceEntry(path)
	if !inside {
		return "", failure.Wrap(vocab.RunUnreportablePath, fmt.Errorf("a report names %s relative to the directory the run was invoked from, and %s does not contain it",
			path, runDir))
	}
	return findings.ReportedPath(relative), nil
}
