package run

import (
	"errors"
	"fmt"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/findings"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Self is what the analyzer states about itself in every document it writes.
type Self struct {
	Analyzer report.Analyzer
}

// Report assembles the report the Contract declares. An envelope the Contract cannot
// carry fails the run, because a document no reader admits says less than an error
// does.
func (f *Findings) Report(self *Self) (*report.Report, error) {
	target, err := f.target()
	if err != nil {
		return nil, err
	}
	loaded, err := f.consumersReported()
	if err != nil {
		return nil, err
	}
	notes, err := f.notes()
	if err != nil {
		return nil, err
	}
	notes = append(notes, f.unreadNotes()...)
	for i := range notes {
		notes[i].Path = findings.ReportedPath(notes[i].Path)
	}
	reported := make([]report.Finding, len(f.Result.Findings))
	for i := range f.Result.Findings {
		reported[i] = f.Result.Findings[i].Document()
	}
	evaluations := make([]report.EdgeEvaluation, len(f.Result.Evaluations))
	for i := range f.Result.Evaluations {
		evaluations[i] = f.Result.Evaluations[i].Document()
	}
	var excluded []string
	for i := range f.loads.outlines {
		for _, path := range f.loads.outlines[i].excludedByCgo {
			excluded = append(excluded, findings.ReportedPath(path))
		}
	}
	rules := make([]report.TestFileRule, len(f.TestFileRules))
	for i, rule := range f.TestFileRules {
		rules[i] = report.TestFileRule{Rule: rule.Rule, Matched: rule.Matched}
	}
	skips := make([]report.TypeErrorSkip, len(f.TypeErrorSkips))
	for i, skip := range f.TypeErrorSkips {
		skips[i] = report.TypeErrorSkip{Path: findings.ReportedPath(skip.Path), Line: skip.Line, Message: skip.Message}
	}
	return report.Build(&report.Input{
		Members:                f.Result.Members,
		Analyzer:               self.Analyzer,
		Target:                 target,
		Configurations:         configurationsReported(f.Configurations),
		ConfigurationsNotBuilt: configurationsNotBuilt(f.Unbuilt),
		Loaded:                 loaded,
		Findings:               reported,
		StaleSuppressions:      f.Result.Stale,
		EdgeEvaluations:        evaluations,
		DeclaredGaps:           []report.DeclaredGap{},
		ExcludedByCgo:          excluded,
		TestFileRules:          rules,
		TypeErrorSkips:         skips,
		Notes:                  notes,
		SuppressionsInEffect:   f.Result.InEffect,
		ReasonsRecorded:        f.Result.Reasons,
		Withheld:               findings.WithheldOf(f.Result.Withheld),
	})
}

// target is what a report says was analyzed: the declared kind, the target's
// directory as a reader resolves it, and the name the target publishes itself under.
func (l *Loaded) target() (report.Target, error) {
	root, err := relativeTo(l.req.RunDir, l.Root)
	if err != nil {
		return report.Target{}, err
	}
	identity, err := l.identity()
	if err != nil {
		return report.Target{}, err
	}
	return report.Target{Kind: l.req.Config.Target.Kind, Root: root, Identity: identity}, nil
}

// identity is the path of the module rooted at the target root, else the name the
// scope gives the target, else the path of the first unit in directory order.
func (l *Loaded) identity() (string, error) {
	var units []load.Unit
	if l.loads.Len() > 0 {
		units = l.loads.outlines[0].units
	}
	for i := range units {
		if scope.Same(units[i].Dir, l.Root) && units[i].Path != "" {
			return units[i].Path, nil
		}
	}
	if l.Identity != "" {
		return l.Identity, nil
	}
	for i := range units {
		if units[i].Path != "" {
			return units[i].Path, nil
		}
	}
	return "", errors.New("the loaded target names no module path, which a report identifies it by")
}

// consumersReported is every consumer the load answered, at the directory the scope
// named it. A declared consumer that fails to load ends the run, so none is
// unavailable.
func (l *Loaded) consumersReported() ([]report.LoadedConsumer, error) {
	var held []string
	if l.loads.Len() > 0 {
		held = l.loads.outlines[0].consumers
	}
	named := make([]report.LoadedConsumer, len(held))
	for i := range held {
		if i >= len(l.Declared) {
			return nil, fmt.Errorf("the load answered %d consumers and the scope declared %d", len(held), len(l.Declared))
		}
		path, err := relativeTo(l.req.RunDir, l.Declared[i].Path)
		if err != nil {
			return nil, err
		}
		named[i] = report.LoadedConsumer{ID: held[i], Path: path}
	}
	return named, nil
}

// configurationsReported is the build matrix as a report names it.
func configurationsReported(configurations []load.Configuration) []report.Configuration {
	named := make([]report.Configuration, len(configurations))
	for i, c := range configurations {
		named[i] = report.Configuration{ID: c.ID, Platform: &report.Platform{OS: c.OS, Arch: c.Arch, Tags: append([]string{}, c.Tags...)}}
	}
	return named
}

// configurationsNotBuilt is every dropped configuration with the first line of the
// error that dropped it: the rest lists each diagnostic at the absolute path the
// toolchain reported, which is a host detail.
func configurationsNotBuilt(unbuilt []load.Unbuilt) []report.ConfigurationNotBuilt {
	named := make([]report.ConfigurationNotBuilt, len(unbuilt))
	for i := range unbuilt {
		c := &unbuilt[i].Configuration
		named[i] = report.ConfigurationNotBuilt{
			ID:       c.ID,
			Platform: &report.Platform{OS: c.OS, Arch: c.Arch, Tags: append([]string{}, c.Tags...)},
			Error:    firstLine(unbuilt[i].Err.Error()),
		}
	}
	return named
}

// firstLine is the text up to the first line break.
func firstLine(message string) string {
	line, _, _ := strings.Cut(message, "\n")
	return line
}

// reportItems is what the Go front end states of the run's report beside its
// graph (contract/grammar/graph.md "Report"): the target, the configurations
// built and dropped, the consumers loaded, the files cgo excluded, the
// test-file rules, the type-error skips and the notes.
func (f *Findings) reportItems() ([]graph.ReportItem, error) {
	target, err := f.target()
	if err != nil {
		return nil, err
	}
	loaded, err := f.consumersFromRoot()
	if err != nil {
		return nil, err
	}
	notes, err := f.notes()
	if err != nil {
		return nil, err
	}
	notes = append(notes, f.unreadNotes()...)
	unsupported, err := f.unsupportedNotes()
	if err != nil {
		return nil, err
	}
	notes = append(notes, unsupported...)
	items := []graph.ReportItem{{Target: &graph.ReportTarget{Kind: target.Kind, Identity: target.Identity}}}
	for _, c := range configurationsReported(f.Configurations) {
		items = append(items, graph.ReportItem{Configuration: &c})
	}
	for _, c := range configurationsNotBuilt(f.Unbuilt) {
		items = append(items, graph.ReportItem{NotBuilt: &c})
	}
	for i := range loaded {
		loaded[i].Role = "consumer"
		items = append(items, graph.ReportItem{Loaded: &loaded[i]})
	}
	for i := range f.loads.outlines {
		for _, path := range f.loads.outlines[i].excludedByCgo {
			reported := findings.ReportedPath(path)
			items = append(items, graph.ReportItem{ExcludedByCgo: &reported})
		}
	}
	for _, rule := range f.TestFileRules {
		items = append(items, graph.ReportItem{TestFileRule: &report.TestFileRule{Rule: rule.Rule, Matched: rule.Matched}})
	}
	for _, skip := range f.TypeErrorSkips {
		items = append(items, graph.ReportItem{TypeErrorSkip: &report.TypeErrorSkip{Path: findings.ReportedPath(skip.Path), Line: skip.Line, Message: skip.Message}})
	}
	for i := range notes {
		notes[i].Path = findings.ReportedPath(notes[i].Path)
		items = append(items, graph.ReportItem{Note: &notes[i]})
	}
	return items, nil
}

// bindingUnsupportedMessage is merge.md's text of a binding-unsupported note.
const bindingUnsupportedMessage = "the generator of this file is outside every supported version or option set, so no declaration of it binds"

// unsupportedNotes is one binding-unsupported note per generated file any
// configuration compiles whose generator row's cell is unsupported, once per
// path. The host keeps them only where a schema language is analyzed.
func (l *Loaded) unsupportedNotes() ([]report.Note, error) {
	unsupported := map[string]bool{}
	rows := vocab.GeneratorRows()
	for i := range rows {
		unsupported[rows[i].ID] = rows[i].Cell == "unsupported"
	}
	var out []report.Note
	seen := map[string]bool{}
	for i := range l.loads.Len() {
		one, err := l.loads.At(i)
		if err != nil {
			return nil, err
		}
		generated := one.Facts.Generated()
		for j := range generated {
			if g := &generated[j]; unsupported[g.Generator] && !seen[g.Path] {
				seen[g.Path] = true
				out = append(out, report.Note{Kind: report.NoteKindBindingUnsupported, Path: g.Path, Message: bindingUnsupportedMessage})
			}
		}
	}
	return out, nil
}

// consumersFromRoot is every consumer the load answered, at its directory
// relative to the target root, as every path of the graph is, which climbs
// out of it with `..` where the consumer sits beside the target.
func (l *Loaded) consumersFromRoot() ([]report.LoadedConsumer, error) {
	var held []string
	if l.loads.Len() > 0 {
		held = l.loads.outlines[0].consumers
	}
	named := make([]report.LoadedConsumer, len(held))
	root := scope.RootOf(l.Root)
	for i := range held {
		if i >= len(l.Declared) {
			return nil, fmt.Errorf("the load answered %d consumers and the scope declared %d", len(held), len(l.Declared))
		}
		named[i] = report.LoadedConsumer{ID: held[i], Path: root.Rel(l.Declared[i].Path)}
	}
	return named, nil
}
