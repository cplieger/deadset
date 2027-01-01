package run

import (
	"cmp"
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
	for _, g := range s.graphs {
		for i := range g.reported {
			add(in, &g.reported[i])
		}
	}
	in.Configurations = firstPerID(in.Configurations, func(c *report.Configuration) string { return c.ID })
	in.ConfigurationsNotBuilt = firstPerID(in.ConfigurationsNotBuilt, func(c *report.ConfigurationNotBuilt) string { return c.ID })
	in.Loaded = firstPerID(in.Loaded, func(c *report.LoadedConsumer) string { return c.ID })
	in.Unavailable = firstPerID(in.Unavailable, func(c *report.UnavailableConsumer) string { return c.ID })
	return in
}

// evidence is what each exemption of the run rests on, as the front ends stated it, in
// the order of the declarations' places. One whose holder is dead keeps nothing and is
// left out.
func (s *solved) evidence() []graph.Evidence {
	var out []graph.Evidence
	for _, g := range s.graphs {
		for i := range g.reported {
			if one := g.reported[i].Evidence; one != nil && !slices.ContainsFunc(one.While, func(ref string) bool { return !s.res.InUse(graph.Bytes(ref)) }) {
				out = append(out, *one)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b graph.Evidence) int {
		return cmp.Or(strings.Compare(a.At.Path, b.At.Path), cmp.Compare(a.At.Line, b.At.Line), cmp.Compare(a.At.Column, b.At.Column), strings.Compare(a.Ref, b.Ref), strings.Compare(a.Class, b.Class))
	})
	return out
}

// add files one run-section entry a front end stated under its section.
func add(in *report.Input, item *graph.ReportItem) {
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
			if stated.Kind != "" {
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
		// the run loads in no language.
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

// rebase prefixes the path of each loaded consumer, relative to the target
// root as a front end states it, with prefix, the target root relative to the
// directory the scope document's paths are read from, as the report names a
// consumer; every other path of r stays relative to the target root.
func rebase(r *report.Report, prefix string) {
	if prefix == "." || prefix == "" {
		return
	}
	for i := range r.Consumers.Loaded {
		if p := &r.Consumers.Loaded[i].Path; *p != "" {
			*p = path.Join(prefix, *p)
		}
	}
}
