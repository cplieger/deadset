// Package golang is the Go front end as the host runs it, in process: it
// reads the Go of the target the host hands it and writes the graph.
package golang

import (
	"context"
	"errors"
	"path/filepath"

	hostfailure "github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/config"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/edges"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/exempt"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/failure"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/liveness"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/memory"
	gorun "github.com/cplieger/deadset/v2/internal/frontends/golang/run"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// repositoryDocument is the label the configuration document the host hands
// over carries, the repository configuration's name at the target root.
const repositoryDocument = "deadset.json"

// FrontEnd is the Go front end.
type FrontEnd struct{}

// New is the Go front end.
func New() *FrontEnd { return &FrontEnd{} }

// Language is Go.
func (*FrontEnd) Language() vocab.Language { return vocab.Go }

// Analyze reads the Go of in's target under its scope and configuration
// documents, in production mode, and writes the run's graph to out, ending
// with the coverage and End. An empty scope document is the target alone.
// An input it refuses is a [*frontend.RefusedError], a run the memory
// governor cancelled a memory-exhausted failure, and any other error but a
// cancellation a [*hostfailure.Error].
func (fe *FrontEnd) Analyze(ctx context.Context, in *frontend.Input, out graph.Sink) error {
	return classed(ctx, fe.analyze(ctx, in, out))
}

// classed is err in the host's terms: a refused input, the memory governor's
// or a signal's cancellation, or the failures this front end names.
func classed(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		cause := context.Cause(ctx)
		if exhausted, ok := errors.AsType[*memory.ExhaustedError](cause); ok {
			return hostfailure.New(vocab.RunMemoryExhausted, exhausted.Error()+"; run on a machine with more memory, or narrow the scope")
		}
		return err
	case refused(err):
		return &frontend.RefusedError{Language: vocab.Go, Err: err}
	}
	if e, ok := errors.AsType[*failure.Error](err); ok {
		failures := make([]hostfailure.Failure, len(e.Failures))
		for i, f := range e.Failures {
			failures[i] = hostfailure.Failure{Class: f.Class, Detail: f.Detail}
		}
		return hostfailure.Carried(failures, err)
	}
	return hostfailure.Wrap(vocab.RunProductFault, err)
}

// refused reports an input the Go front end refuses: a configuration its
// decode refuses, a template directory it cannot read, a matrix no run can
// analyze, or a malformed ignore file, baseline or edges document.
func refused(err error) bool {
	if _, refusal := errors.AsType[*config.Error](err); refusal {
		return true
	}
	return errors.Is(err, exempt.ErrTemplateDir) || errors.Is(err, load.ErrNoConfiguration) || errors.Is(err, liveness.ErrMatrix) ||
		errors.Is(err, suppress.ErrMalformed) || errors.Is(err, edges.ErrMalformed)
}

func (*FrontEnd) analyze(ctx context.Context, in *frontend.Input, out graph.Sink) error {
	req, err := request(in)
	if err != nil {
		return err
	}
	loaded, err := gorun.Load(ctx, req)
	if err != nil {
		return err
	}
	prepared, err := loaded.Prepare(ctx, true)
	if err != nil {
		return err
	}
	swept, err := prepared.Sweep()
	if err != nil {
		return err
	}
	found, err := swept.Findings(ctx)
	if err != nil {
		return err
	}
	return found.Emit(out)
}

// request is the run the Input asks for: the scope document read from the
// target root, and the configuration document resolved under the repository
// configuration's name there.
func request(in *frontend.Input) (*gorun.Request, error) {
	root, err := filepath.Abs(in.Root)
	if err != nil {
		return nil, err
	}
	doc, err := scope.ForDir(root)
	if len(in.Scope) > 0 {
		doc, err = scope.Parse(in.Scope, "scope", root)
	}
	if err != nil {
		return nil, err
	}
	label := filepath.Join(root, repositoryDocument)
	resolved, err := config.Resolve(&config.Inputs{Repository: config.Document{Path: label, Data: in.Config}})
	if err != nil {
		return nil, err
	}
	return &gorun.Request{Config: resolved.Config, Provenance: resolved.Provenance, Scope: doc, ScopeNamed: len(in.Scope) > 0, RunDir: root}, nil
}
