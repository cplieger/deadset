package frontend

import (
	"context"
	"fmt"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// FrontEnd is one language's front end as the host runs it: it reads its
// language under the run's input and writes the graph to the sink, ending
// with the coverage and End.
type FrontEnd interface {
	Language() vocab.Language
	Analyze(ctx context.Context, in *Input, out graph.Sink) error
}

// Input is what the host hands a front end.
type Input struct {
	// Root is the target root, the directory every path of the graph is
	// relative to and a worker's working directory.
	Root string

	// Scope is the scope document the front end reads, and Config its
	// configuration, each encoded as the host would write it to a file.
	Scope, Config []byte

	// Languages is every language the run analyzes, which decides whether
	// generated code for a language is read.
	Languages []vocab.Language
}

// Registry is every front end the host runs, at most one per language.
type Registry struct {
	byLanguage map[vocab.Language]FrontEnd
}

// NewRegistry is the registry of frontEnds; two front ends for one language
// are a program error.
func NewRegistry(frontEnds ...FrontEnd) (*Registry, error) {
	r := &Registry{byLanguage: make(map[vocab.Language]FrontEnd, len(frontEnds))}
	for _, fe := range frontEnds {
		if _, taken := r.byLanguage[fe.Language()]; taken {
			return nil, fmt.Errorf("two front ends register the language %s", fe.Language())
		}
		r.byLanguage[fe.Language()] = fe
	}
	return r, nil
}

// For is the front end of language, if one is registered.
func (r *Registry) For(language vocab.Language) (FrontEnd, bool) {
	fe, ok := r.byLanguage[language]
	return fe, ok
}

// RefusedError is an input a front end refuses before it reads anything: a
// configuration, matrix or document it cannot use, which the run ends with
// the usage code for.
type RefusedError struct {
	Err      error
	Language vocab.Language
}

func (e *RefusedError) Error() string { return e.Err.Error() }

func (e *RefusedError) Unwrap() error { return e.Err }
