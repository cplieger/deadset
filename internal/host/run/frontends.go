package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// sent is one front end's graph as it sent it, every fragment the builder
// accepted with its coverage and report items, or the no-program failure
// that left its language out.
type sent struct {
	noProgram *failure.Error
	input     *frontend.Input
	language  vocab.Language
	built     []*graph.Built
	covered   []graph.CoverageEntry
	reported  []graph.ReportItem
}

// produce runs the front end of every language of the plan in turn, in
// languages.json's order, each to the end, so every failure is named. Where a
// census put the languages in scope, a front end whose one failure is
// no-program leaves its language out rather than failing the run.
func produce(ctx context.Context, req *Request, planned *plan.Plan) ([]*sent, error) {
	var graphs []*sent
	var failures []error
	for _, language := range planned.Languages {
		in, err := inputOf(req, planned, language)
		if err != nil {
			return nil, err
		}
		g, err := runOne(ctx, req, language, in)
		switch {
		case err == nil:
		case planned.Detected && isNoProgram(err):
			g = &sent{language: language, input: in, noProgram: noProgramOf(err)}
		default:
			failures = append(failures, err)
			continue
		}
		graphs = append(graphs, g)
	}
	return graphs, errors.Join(failures...)
}

// runOne runs language's front end over in, keeping what it sent.
func runOne(ctx context.Context, req *Request, language vocab.Language, in *frontend.Input) (*sent, error) {
	fe, ok := req.FrontEnds.For(language)
	if !ok {
		return nil, failure.New(vocab.RunMissingFrontend, fmt.Sprintf("no front end reads %s; %s", language, "install the worker built from the same release as deadset (docs/install-dev.md for a dev tag)"))
	}
	g := &sent{language: language, input: in}
	b := graph.NewBuilder(string(language), func(f *graph.Built) error {
		g.built = append(g.built, f)
		return nil
	})
	if err := fe.Analyze(ctx, in, b); err != nil {
		return nil, err
	}
	var err error
	if g.covered, err = b.Covered(); err != nil {
		return nil, frontendFailed(language, err)
	}
	if g.reported, err = b.Reported(); err != nil {
		return nil, frontendFailed(language, err)
	}
	return g, nil
}

// frontendFailed is a transfer the builder refused after its front end
// returned.
func frontendFailed(language vocab.Language, err error) error {
	return failure.Wrap(vocab.RunFrontendFailed, fmt.Errorf("front end %s: %w", language, err))
}

// isNoProgram reports whether err's one failure is the setup failure
// no-program.
func isNoProgram(err error) bool {
	return noProgramOf(err) != nil
}

func noProgramOf(err error) *failure.Error {
	e, ok := errors.AsType[*failure.Error](err)
	if !ok || len(e.Failures) != 1 || e.Failures[0].Class != vocab.SetupNoProgram {
		return nil
	}
	return e
}

// inputOf is what language's front end is handed under planned: the target
// root, the scope document of the plan entry that claims it, its
// configuration, and every language the plan's code front ends read, which
// decides whether the schema front end reads a plugin's output.
func inputOf(req *Request, planned *plan.Plan, language vocab.Language) (*frontend.Input, error) {
	entry := entryOf(planned, language)
	if entry == nil {
		return nil, fmt.Errorf("the plan routes no entry for %s", language)
	}
	handed := &planned.Scope
	if entry.Scope != nil {
		handed = entry.Scope
	}
	encoded, err := handed.Encode()
	if err != nil {
		return nil, err
	}
	var split []byte
	if entry.InProcess {
		split, err = req.Resolved.Read(language)
	} else {
		split, err = req.Resolved.Split(language)
	}
	if err != nil {
		return nil, err
	}
	return &frontend.Input{Root: planned.Scope.Target.Path, Scope: encoded, Config: split, Languages: analyzed(planned)}, nil
}

// entryOf is the plan entry that claims language.
func entryOf(planned *plan.Plan, language vocab.Language) *plan.Source {
	for i := range planned.Sources {
		if slices.Contains(planned.Sources[i].Languages, language) {
			return &planned.Sources[i]
		}
	}
	return nil
}

// analyzed is every language the plan's code front ends read: every entry's
// but the schema reader's.
func analyzed(planned *plan.Plan) []vocab.Language {
	var out []vocab.Language
	for i := range planned.Sources {
		if !planned.Sources[i].InProcess {
			out = append(out, planned.Sources[i].Languages...)
		}
	}
	return out
}

// narrow plans the run again without the languages a front end found no
// program of, over the census the first plan read, and runs again every kept
// front end whose input that plan changes, so no language left out names a
// module a kept front end reads or counts as analyzed. It returns the last
// plan, the graphs of the front ends kept, in place, and the omissions.
func narrow(ctx context.Context, req *Request, in *plan.Input, census plan.Tree, planned *plan.Plan, graphs []*sent) (*plan.Plan, []Omission, error) {
	omitted := omissions(in, graphs)
	if len(omitted) == 0 {
		return planned, nil, nil
	}
	narrowed, err := plan.Make(in, census)
	if err != nil {
		return nil, nil, err
	}
	for i := range omitted {
		omitted[i].Dropped = narrowed.DroppedWith([]vocab.Language{omitted[i].Language})
	}
	var failures []error
	for i, g := range graphs {
		if g.noProgram != nil {
			continue
		}
		again, err := inputOf(req, narrowed, g.language)
		if err != nil {
			return nil, nil, err
		}
		if bytes.Equal(again.Scope, g.input.Scope) && slices.Equal(again.Languages, g.input.Languages) {
			continue
		}
		// Not detected: this front end found a program before, so a
		// no-program now is a failure.
		rerun, err := runOne(ctx, req, g.language, again)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		graphs[i] = rerun
	}
	return narrowed, omitted, errors.Join(failures...)
}

// omissions is every language a front end found no program of, each added
// to in's omitted languages.
func omissions(in *plan.Input, graphs []*sent) []Omission {
	var omitted []Omission
	for _, g := range graphs {
		if g.noProgram != nil {
			in.Omitted = append(in.Omitted, g.language)
			omitted = append(omitted, Omission{Language: g.language, Failure: g.noProgram.Failures[0].Detail})
		}
	}
	return omitted
}
