// Package golang is the Go front end as the host runs it, in process: it
// reads the Go of the target the host hands it and writes the graph.
package golang

import (
	"context"
	"path/filepath"

	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/config"
	gorun "github.com/cplieger/deadset/v2/internal/frontends/golang/run"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/graph"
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
func (*FrontEnd) Analyze(ctx context.Context, in *frontend.Input, out graph.Sink) error {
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
	_, err = found.Emit(out)
	return err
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
