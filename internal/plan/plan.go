// Package plan decides what one run of the orchestrator does, from the
// configuration, the declared scope and what a census of the tree finds: the
// languages in scope, the name each module is handed under and which consumers
// the front end of each language loads. [Make] reads the
// filesystem only through a [Tree], so a plan is a value a test states.
package plan

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/scope"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// unnamed is the name of a target several languages or none load that no
// identity source names, as languages.json states.
const unnamed = "."

// Tree is what planning reads of the filesystem.
type Tree interface {
	// Languages is every language a census puts in scope for the directory
	// dir, in languages.json's order.
	Languages(dir string) ([]vocab.Language, error)

	// Name is the name source declares for the module at dir, and false where
	// no such file names one.
	Name(dir string, source vocab.IdentitySource) (string, bool, error)
}

// Input is what a run is asked to plan.
type Input struct {
	// Scope is the declared scope: the target root and the consumers the
	// invocation's scope document names, every path absolute.
	Scope *scope.Document

	// Languages is analysis.languages: the languages in scope, or none when
	// a census of the target decides them.
	Languages []string

	// Omitted is the languages the census found that the run leaves out,
	// because their analyzers found no program of them.
	Omitted []vocab.Language
}

// Plan is one run's decisions.
type Plan struct {
	// Dir is the directory every analyzer runs in, the deepest one holding
	// every path the scope names, because a report names its target root and
	// its loaded consumers relative to the directory its analyzer runs in.
	Dir string

	// Scope is the run's scope document: the declared one with every module
	// named as [Make] names it.
	Scope scope.Document

	// Languages is every language in scope, in languages.json's order.
	Languages []vocab.Language

	// Dropped is every declared consumer the run leaves out with the
	// languages [Input.Omitted] names, in the scope document's order.
	Dropped []Dropped

	// Detected reports whether a census of the target put Languages in
	// scope, analysis.languages naming none.
	Detected bool

	// held is the languages each consumer of Scope holds, in its order.
	held [][]vocab.Language
}

// Dropped is a declared consumer the run leaves out, and every language it
// holds.
type Dropped struct {
	Path      string
	Languages []vocab.Language
}

// UnclaimedError is a declared consumer that holds no language in scope, which
// the run refuses as the invocation that declared it.
type UnclaimedError struct {
	Path      string
	Languages []vocab.Language
}

func (e *UnclaimedError) Error() string {
	held := make([]string, len(e.Languages))
	for i, language := range e.Languages {
		held[i] = string(language)
	}
	return fmt.Sprintf("the consumer %s holds %s, and none of it is a language of the run", e.Path, strings.Join(held, ", "))
}

// Make plans the run in asks for, from what tree holds. A target in which the
// census finds no language, and a declared consumer that is absent, is no
// directory or holds no language, is a setup [*failure.Error]. A consumer is
// [Plan.Dropped] when every language it holds is left out, or when in.Omitted
// is not empty and it holds no language of the plan; each kept consumer that
// holds no language of the plan is an [*UnclaimedError].
func Make(in *Input, tree Tree) (*Plan, error) {
	languages, err := inScope(in, tree)
	if err != nil {
		return nil, err
	}
	p := &Plan{
		Dir: in.Scope.Root(), Languages: languages, Detected: len(in.Languages) == 0,
		Scope: scope.Document{Workspace: in.Scope.Workspace},
	}
	p.Scope.Target, err = named(in.Scope.Target, languages, true, tree)
	if err != nil {
		return nil, err
	}
	if err := p.consumers(in, tree); err != nil {
		return nil, err
	}
	return p, nil
}

// ScopeOf is the scope document the front end of language is handed: the
// run's, naming only the consumers that hold language.
func (p *Plan) ScopeOf(language vocab.Language) *scope.Document {
	own := p.Scope
	own.Consumers = nil
	for i, languages := range p.held {
		if slices.Contains(languages, language) {
			own.Consumers = append(own.Consumers, p.Scope.Consumers[i])
		}
	}
	return &own
}

// consumers names in p's scope document every declared consumer the run does
// not drop. It drops a consumer when every language it holds is left out, or
// when the run left a language out and the consumer holds none of p's
// languages, and refuses, once per path, each other one that holds none.
func (p *Plan) consumers(in *Input, tree Tree) error {
	var refusals []error
	refused := map[string]bool{}
	for _, consumer := range in.Scope.Consumers {
		holds, err := consumerLanguages(consumer.Path, tree)
		if err != nil {
			return err
		}
		kept := func(l vocab.Language) bool {
			return !slices.Contains(in.Omitted, l) && (len(in.Omitted) == 0 || slices.Contains(p.Languages, l))
		}
		if !slices.ContainsFunc(holds, kept) {
			p.Dropped = append(p.Dropped, Dropped{Path: consumer.Path, Languages: holds})
			continue
		}
		loaded := slices.DeleteFunc(slices.Clone(holds), func(l vocab.Language) bool { return !slices.Contains(p.Languages, l) })
		if len(loaded) == 0 {
			if !refused[consumer.Path] {
				refused[consumer.Path] = true
				refusals = append(refusals, &UnclaimedError{Path: consumer.Path, Languages: holds})
			}
			continue
		}
		module, err := named(consumer, loaded, false, tree)
		if err != nil {
			return err
		}
		p.Scope.Consumers = append(p.Scope.Consumers, module)
		p.held = append(p.held, loaded)
	}
	return errors.Join(refusals...)
}

// inScope is the configured language set, or the census of the target
// without the languages the run left out, none where it left out every one.
func inScope(in *Input, tree Tree) ([]vocab.Language, error) {
	if len(in.Languages) > 0 {
		var configured []vocab.Language
		rows := vocab.LanguageRows()
		for i := range rows {
			if slices.Contains(in.Languages, string(rows[i].Language)) {
				configured = append(configured, rows[i].Language)
			}
		}
		return configured, nil
	}
	found, err := tree.Languages(in.Scope.Target.Path)
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(slices.Clone(found), func(l vocab.Language) bool { return slices.Contains(in.Omitted, l) })
	if len(found) == 0 && len(in.Omitted) == 0 {
		return nil, noProgram(in.Scope.Target.Path)
	}
	return found, nil
}

// DroppedWith is the path of every dropped consumer holding one of
// languages, in [Plan.Dropped]'s order: the consumers a line naming those
// languages left out names with them.
func (p *Plan) DroppedWith(languages []vocab.Language) []string {
	var paths []string
	for _, d := range p.Dropped {
		if slices.ContainsFunc(languages, func(l vocab.Language) bool { return slices.Contains(d.Languages, l) }) {
			paths = append(paths, d.Path)
		}
	}
	return paths
}

func noProgram(root string) *failure.Error {
	return failure.Wrap(vocab.SetupNoProgram, fmt.Errorf("no file under %s puts a language in scope, so it holds no program", root))
}

// consumerLanguages is every language a census finds in the consumer at
// path, which must be a directory holding one.
func consumerLanguages(path string, tree Tree) ([]vocab.Language, error) {
	languages, err := tree.Languages(path)
	switch {
	case err != nil:
		return nil, failure.New(vocab.SetupMissingConsumer, fmt.Sprintf(
			"the declared consumer %s cannot be read, and no finding is computed without it: %v; check it out at that path", path, err,
		))
	case len(languages) == 0:
		return nil, failure.New(vocab.SetupMissingConsumer, fmt.Sprintf(
			"the declared consumer %s holds no language in scope, and no finding is computed without it; check it out at that path", path,
		))
	}
	return languages, nil
}

// named is module with the name it is handed under: the declared one, else
// the one the identity source of the first row of a language it is loaded in
// names, else, for a target several languages or none load, [unnamed].
func named(module scope.Module, languages []vocab.Language, target bool, tree Tree) (scope.Module, error) {
	if module.ID != "" {
		return module, nil
	}
	rows := vocab.LanguageRows()
	for i := range rows {
		if !slices.Contains(languages, rows[i].Language) || rows[i].IdentitySource.File == "" {
			continue
		}
		name, found, err := tree.Name(module.Path, rows[i].IdentitySource)
		if err != nil {
			return scope.Module{}, err
		}
		if found {
			module.ID = name
			return module, nil
		}
	}
	if target && len(languages) != 1 {
		module.ID = unnamed
	}
	return module, nil
}
