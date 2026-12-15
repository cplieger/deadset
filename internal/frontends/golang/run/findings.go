package run

import (
	"path/filepath"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/deps"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/exempt"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/findings"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
)

// Findings is the facts stage: every kind of [findings.emitters] over the
// facts, as [findings.Facts] states them.
type Findings struct {
	*Swept

	Result findings.Result
}

// input is everything a kind reads.
func (s *Swept) input() (*findings.Input, error) {
	generated := make(map[string]bool)
	for i := range s.loads.Len() {
		one, err := s.loads.At(i)
		if err != nil {
			return nil, err
		}
		all := one.Facts.Generated()
		for i := range all {
			generated[all[i].Path] = true
		}
	}
	modules, err := s.moduleFiles()
	if err != nil {
		return nil, err
	}
	return &findings.Input{
		Config:         &s.req.Config,
		Merged:         s.Merged,
		Refs:           s.Refs,
		Exempt:         s.Exemptions,
		TestEvidence:   s.testEvidence,
		Arriving:       s.arriving,
		RetainedLocals: retainedLocals(s.Locals),
		Generated:      func(path string) bool { return generated[path] },
		TypeErrorSkips: s.TypeErrorSkips,
		Root:           s.Root,
		Modules:        modules,
		Matrix:         s.Identifiers(),
		Per:            s.loads,
		Consumers:      s.consumers(),
		Mode:           s.Mode,
	}, nil
}

// moduleFiles is the module file of every unit the first configuration loaded
// whose file sits at its root, in unit order. Every configuration loads the same
// units, and a file above the target root has no directive a report can position.
func (l *Loaded) moduleFiles() ([]findings.ModuleFile, error) {
	if l.loads.Len() == 0 {
		return nil, nil
	}
	var files []findings.ModuleFile
	for i := range l.Topology.Units {
		unit := &l.Topology.Units[i]
		if !slices.ContainsFunc(l.loads.outlines[0].units, func(u load.Unit) bool { return scope.SameName(u.Dir, unit.Dir) }) {
			continue
		}
		if unit.FileErr != nil {
			return nil, unit.FileErr
		}
		if unit.File == nil || !scope.SameName(filepath.Dir(unit.File.Path), filepath.Clean(unit.Dir)) {
			continue
		}
		files = append(files, findings.ModuleFile{Dir: unit.Dir, Path: unit.Path, File: deps.Directives(unit.File)})
	}
	return files, nil
}

// consumers is the declared and loaded consumers, read from the first configuration's
// load: a declared consumer that fails to load under any configuration fails the run,
// so the two sets are the same modules, kept apart because the unseen evidence
// reads the declared set and the narrowing kinds' closed world the loaded one.
func (l *Loaded) consumers() findings.Consumers {
	var loaded []string
	if l.loads.Len() > 0 {
		loaded = l.loads.outlines[0].consumers
	}
	return findings.Consumers{Declared: loaded, Loaded: loaded, Complete: l.req.Config.Consumers.Complete}
}

// retainedLocals is where each constant a class retains in a function body is
// declared, with the class.
func retainedLocals(locals []exempt.RetainedLocal) map[inventory.Offset]string {
	held := make(map[inventory.Offset]string, len(locals))
	for i := range locals {
		held[locals[i].Declared] = locals[i].Class
	}
	return held
}
