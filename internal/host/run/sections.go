package run

import (
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// sections is the report's input but its findings, stale suppressions and
// counts: the analyzer, the target and every run section the front ends
// stated, each id-keyed one first per id.
func (s *solved) sections() *report.Input {
	in := &report.Input{
		Analyzer: report.Analyzer{Name: Product, Version: s.req.Version, Languages: s.languages()},
		Target:   s.target(),
	}
	keepUnsupported := slices.Contains(s.languages(), vocab.Proto)
	for _, g := range s.graphs {
		for i := range g.reported {
			add(in, &g.reported[i], keepUnsupported)
		}
	}
	in.Configurations = firstPerID(in.Configurations, func(c *report.Configuration) string { return c.ID })
	in.ConfigurationsNotBuilt = firstPerID(in.ConfigurationsNotBuilt, func(c *report.ConfigurationNotBuilt) string { return c.ID })
	in.Loaded = firstPerID(in.Loaded, func(c *report.LoadedConsumer) string { return c.ID })
	in.Unavailable = firstPerID(in.Unavailable, func(c *report.UnavailableConsumer) string { return c.ID })
	return in
}

// add files one run-section entry a front end stated under its section; a
// binding-unsupported note only where keepUnsupported, a schema language
// analyzed.
func add(in *report.Input, item *graph.ReportItem, keepUnsupported bool) {
	switch {
	case item.Configuration != nil:
		in.Configurations = append(in.Configurations, *item.Configuration)
	case item.NotBuilt != nil:
		in.ConfigurationsNotBuilt = append(in.ConfigurationsNotBuilt, *item.NotBuilt)
	case item.Loaded != nil:
		in.Loaded = append(in.Loaded, *item.Loaded)
	case item.Unavailable != nil:
		in.Unavailable = append(in.Unavailable, *item.Unavailable)
	case item.ExcludedByCgo != nil:
		in.ExcludedByCgo = append(in.ExcludedByCgo, *item.ExcludedByCgo)
	case item.TestFileRule != nil:
		in.TestFileRules = append(in.TestFileRules, *item.TestFileRule)
	case item.TypeErrorSkip != nil:
		in.TypeErrorSkips = append(in.TypeErrorSkips, *item.TypeErrorSkip)
	case item.Note != nil && item.Note.Kind == report.NoteKindBindingUnsupported && !keepUnsupported:
		// merge.md: no binding fact is read where no schema language is.
	case item.Note != nil:
		in.Notes = append(in.Notes, *item.Note)
	case item.Question != nil:
		in.UnansweredQuestions = append(in.UnansweredQuestions, *item.Question)
	case item.Convention != nil:
		in.ConventionsApplied = append(in.ConventionsApplied, *item.Convention)
	}
}

// target is the report's target: its root relative to the directory the
// plan names, the identity the first front end states, else the plan's, else
// ".", and the kind every language whose row takes one is given, mixed where
// they differ.
func (s *solved) target() report.Target {
	t := report.Target{Root: s.prefix(), Identity: s.planned.Scope.Target.ID}
	claimed := map[vocab.Language]report.TargetKind{}
	identified := false
	for _, g := range s.graphs {
		for i := range g.reported {
			stated := g.reported[i].Target
			if stated == nil {
				continue
			}
			if !identified {
				t.Identity, identified = stated.Identity, true
			}
			if row, _ := vocab.LanguageRowOf(g.language); row.TakesTargetKind && stated.Kind != "" {
				claimed[g.language] = stated.Kind
			}
		}
	}
	switch kinds := slices.Compact(slices.Sorted(maps.Values(claimed))); len(kinds) {
	case 0:
	case 1:
		t.Kind = kinds[0]
	default:
		t.Kind, t.LanguageKinds = report.TargetKindMixed, claimed
	}
	if t.Identity == "" {
		// languages.json names "." a target no identity source names: one
		// the run loads in no language, or in a schema language alone.
		t.Identity = "."
	}
	return t
}

// loadedConsumers is the id of every consumer a front end loaded, sorted.
func (s *solved) loadedConsumers() []string {
	out := []string{}
	for _, g := range s.graphs {
		for i := range g.reported {
			if loaded := g.reported[i].Loaded; loaded != nil {
				out = append(out, loaded.ID)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// firstPerID is one entry per id, ordered by id: of the entries under one
// id, the one the earlier front end stated.
func firstPerID[T any](entries []T, id func(*T) string) []T {
	kept := make([]T, 0, len(entries))
	seen := make(map[string]bool, len(entries))
	for i := range entries {
		if key := id(&entries[i]); !seen[key] {
			seen[key] = true
			kept = append(kept, entries[i])
		}
	}
	slices.SortStableFunc(kept, func(a, b T) int { return strings.Compare(id(&a), id(&b)) })
	return kept
}

// rebase prefixes every path of r, each relative to the target root, with
// prefix, the target root relative to the directory the report's paths are
// relative to.
func rebase(r *report.Report, prefix string) {
	if prefix == "." || prefix == "" {
		return
	}
	at := func(p *string) {
		if *p != "" {
			*p = path.Join(prefix, *p)
		}
	}
	for i := range r.Findings {
		rebaseFinding(&r.Findings[i], at)
	}
	for i := range r.Components {
		for j := range r.Components[i].Members {
			at(&r.Components[i].Members[j].Position.Path)
		}
	}
	for i := range r.StaleSuppressions {
		at(&r.StaleSuppressions[i].Position.Path)
	}
	for i := range r.Consumers.Loaded {
		at(&r.Consumers.Loaded[i].Path)
	}
	for i := range r.TypeErrorSkips {
		at(&r.TypeErrorSkips[i].Path)
	}
	for i := range r.Notes {
		at(&r.Notes[i].Path)
	}
}

// rebaseFinding is rebase over one finding's positions.
func rebaseFinding(f *report.Finding, at func(*string)) {
	at(&f.Position.Path)
	for j := range f.Details.Implementations {
		at(&f.Details.Implementations[j].Position.Path)
	}
	for j := range f.Details.WritePositions {
		at(&f.Details.WritePositions[j].Path)
	}
	if f.Details.NameLiteral != nil {
		at(&f.Details.NameLiteral.Path)
	}
}
