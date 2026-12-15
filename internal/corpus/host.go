package corpus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/documents"
	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/host/render"
	"github.com/cplieger/deadset/v2/internal/host/run"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/scope"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Invocation is one analysis of a fixture's rendering: the target root, the
// configuration document the fixture is answered under, and the scope
// document, "" where the fixture names no consumer.
type Invocation struct {
	Target   string
	Config   string
	Scope    string
	Language vocab.Language
}

// Answered is what one analysis gave: the JSON report, nil where the run
// ended without one, what it printed on standard error, its exit code, and
// the exemption classes that hold each declaration, by its site.
type Answered struct {
	Retained map[lineSite][]string
	Stderr   string
	Report   []byte
	Code     int
}

// hostVersion is the version the host answers the corpus at, so a report is
// the same at every build.
const hostVersion = "0.0.0-devel"

// InProcess is the host answering an invocation in this program, through
// the registry's front ends, over the invocation's language alone, as a run
// of deadset analyze with --languages naming it would.
func InProcess(registry *frontend.Registry) func(context.Context, *Invocation) *Answered {
	return func(ctx context.Context, in *Invocation) *Answered {
		answered, err := analyzeInProcess(ctx, registry, in)
		if err == nil {
			return answered
		}
		var stderr bytes.Buffer
		if refusedRun(err) {
			fmt.Fprintf(&stderr, "%s: %v\n", run.Product, err)
			return &Answered{Stderr: stderr.String(), Code: vocab.ExitUsage}
		}
		_ = failure.Write(&stderr, failure.Of(err))
		return &Answered{Stderr: stderr.String(), Code: vocab.ExitFailure}
	}
}

func analyzeInProcess(ctx context.Context, registry *frontend.Registry, in *Invocation) (*Answered, error) {
	result, resolved, err := solveInProcess(ctx, registry, in)
	if err != nil {
		return nil, err
	}
	var report bytes.Buffer
	if err := render.Render(&report, vocab.FormatJSON, result.Report, &render.Options{}); err != nil {
		return nil, err
	}
	code := vocab.ExitClean
	if render.Failing(&result.Report.Totals.BySeverity, resolved.Config.Reporters.FailOn) {
		code = vocab.ExitFindings
	}
	return &Answered{Report: report.Bytes(), Code: code, Retained: retainedBy(result.Core)}, nil
}

// Solve writes the fixture's rendering for language into dir, analyzes it as
// InProcess answers an invocation, and returns the core the run solved, its
// edges file, configured roots and suppression records included.
func Solve(ctx context.Context, registry *frontend.Registry, fixture *Fixture, language, dir string) (*core.Result, error) {
	rendering, ok := fixture.Renderings[language]
	if !ok {
		return nil, fmt.Errorf("fixture %s has no %s rendering", fixture.Name, language)
	}
	at := &scratch{dir: dir, rendering: filepath.Join(dir, renderingDir), scope: len(fixture.Expect.Consumers) > 0}
	if _, err := at.prepare(&fixture.Expect, rendering, language); err != nil {
		return nil, err
	}
	in := &Invocation{Target: filepath.Join(at.rendering, TargetDir), Config: filepath.Join(at.dir, "deadset.json"), Language: vocab.Language(language)}
	if at.scope {
		in.Scope = filepath.Join(at.dir, "scope.json")
	}
	result, _, err := solveInProcess(ctx, registry, in)
	if err != nil {
		return nil, err
	}
	return result.Core, nil
}

// solveInProcess runs the host's analysis of one invocation, and returns the
// run's result and the configuration it resolved.
func solveInProcess(ctx context.Context, registry *frontend.Registry, in *Invocation) (*run.Result, *config.Resolved, error) {
	data, err := os.ReadFile(in.Config)
	if err != nil {
		return nil, nil, err
	}
	languages, err := json.Marshal([]vocab.Language{in.Language})
	if err != nil {
		return nil, nil, err
	}
	resolved, err := config.Resolve(&config.Inputs{
		Repository: config.Document{Path: in.Config, Data: data},
		Flags:      map[vocab.Key]json.RawMessage{vocab.Key("analysis.languages"): languages},
	})
	if err != nil {
		return nil, nil, err
	}
	declared := &scope.Document{Target: scope.Module{Path: in.Target}}
	if in.Scope != "" {
		if declared, err = scope.Read(ctx, in.Scope); err != nil {
			return nil, nil, err
		}
	}
	result, err := run.Analyze(ctx, &run.Request{
		Resolved: resolved, Scope: declared, FrontEnds: registry, Root: in.Target, Version: hostVersion,
	})
	if err != nil {
		return nil, nil, err
	}
	return result, resolved, nil
}

// retainedBy is the exemption classes that hold each declaration of the
// solved core, by the site of its first span below the rendering root.
func retainedBy(res *core.Result) map[lineSite][]string {
	classes := map[string]bool{}
	for _, c := range vocab.ExemptionClasses() {
		classes[string(c.Name)] = true
	}
	held := map[lineSite][]string{}
	for _, ref := range res.Refs() {
		for _, n := range res.Nodes(ref) {
			spans := res.Spans(n)
			if len(spans) == 0 {
				continue
			}
			site := lineSite{File: path.Join(TargetDir, filepath.ToSlash(spans[0].Path)), Line: int(spans[0].Line)}
			for _, reason := range res.Retainers(n) {
				if classes[reason] && !slices.Contains(held[site], reason) {
					held[site] = append(held[site], reason)
				}
			}
			slices.Sort(held[site])
		}
	}
	return held
}

// refusedRun reports whether err refuses what the run was asked to do, as
// deadset analyze ends it with the usage code: a configuration, scope or
// shared document refused, or a front end's or the grammar's refusal.
func refusedRun(err error) bool {
	_, configuration := errors.AsType[*config.Error](err)
	_, document := errors.AsType[*documents.Error](err)
	_, frontEnd := errors.AsType[*frontend.RefusedError](err)
	_, suppression := errors.AsType[*suppress.MalformedError](err)
	return configuration || document || frontEnd || suppression
}
