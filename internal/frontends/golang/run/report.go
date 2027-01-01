package run

import (
	"cmp"
	"errors"
	"fmt"
	"go/token"
	"path"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/exempt"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/findings"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/report"
)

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
	if f.req.Evidence {
		items = append(items, f.evidence()...)
	}
	return items, nil
}

// evidence is what each exemption of the run rests on, and what a test file's evidence
// speaks for. A constant of a function body goes by the declaration enclosing it, and
// holds while that is live.
func (f *Findings) evidence() []graph.ReportItem {
	declared := make(map[inventory.SymbolID]*inventory.Symbol, len(f.Merged.Symbols))
	for i := range f.Merged.Symbols {
		declared[f.Merged.Symbols[i].ID] = &f.Merged.Symbols[i]
	}
	var items []graph.ReportItem
	for _, set := range []struct {
		as     graph.EvidenceAs
		found  []exempt.Exemption
		locals []exempt.RetainedLocal
	}{{graph.EvidenceKept, f.Exemptions, f.Locals}, {graph.EvidenceTested, f.testEvidence, f.testLocals}} {
		for i := range set.found {
			e := &set.found[i]
			// One with a confidence holds nothing: it lowers a finding, which is listed.
			if s := declared[e.ID]; s != nil && e.Confidence == "" {
				at := graph.Place{Path: findings.ReportedPath(s.File), Line: cmp.Or(s.Line, s.Pos.Line), Column: max(s.Pos.Column, 1)}
				items = append(items, f.evidenceOf(e, set.as, s.Kind, at, append([]inventory.SymbolID{e.Holder}, e.CoHolders...)...))
			}
		}
		for i := range set.locals {
			l := &set.locals[i]
			items = append(items, f.evidenceOf(&l.Exemption, set.as, inventory.KindConst, placeOf(l.At), l.ID))
		}
	}
	return items
}

// evidenceOf is exemption e of a declaration of a kind at a place, which holds only
// while every declaration of while that the run knows is live.
func (f *Findings) evidenceOf(e *exempt.Exemption, as graph.EvidenceAs, kind inventory.SymbolKind, at graph.Place, while ...inventory.SymbolID) graph.ReportItem {
	one := &graph.Evidence{Ref: f.Refs[e.ID], Kind: kind.String(), Class: e.Class, Detail: e.Detail, At: at, As: as}
	if e.Site.Filename != "" {
		site := placeOf(e.Site)
		site.Path = path.Join(e.Consumer, site.Path)
		one.Site = &site
	}
	for _, holder := range while {
		if ref := f.Refs[holder]; ref != "" {
			one.While = append(one.While, ref)
		}
	}
	return graph.ReportItem{Evidence: one}
}

// placeOf is at as the graph states a place.
func placeOf(at token.Position) graph.Place {
	return graph.Place{Path: findings.ReportedPath(at.Filename), Line: at.Line, Column: at.Column}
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
