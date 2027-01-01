// Package run is the order of one analysis by the host: check the shared
// documents, plan, run every front end in turn, fold their graphs into one
// core, hand it the run's edges, roots and records, solve it, decide the
// ledger and the dials, and assemble, cap and return the report. Each stage's
// decision belongs to the package that makes it; this one holds only their
// order and what one stage hands the next.
package run

import (
	"context"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/documents"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/plan"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/scope"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Product is the name the report names this program by.
const Product = "deadset"

// Request is one analysis.
type Request struct {
	Resolved *config.Resolved

	// Scope is the declared scope, whose target is the target root.
	Scope *scope.Document

	// FrontEnds is every front end the run may run, one per language.
	FrontEnds *frontend.Registry

	// Root is the target root, which every path of the report is relative
	// to.
	Root string

	// Version is this program's version, which the report names.
	Version string

	// BaselineWrite asks the run to write the baseline document the run's
	// findings are: the rows of the private fixpoint over the core.
	BaselineWrite bool

	// Evidence asks for what each exemption rests on, which Result then holds.
	Evidence bool
}

// Result is a finished run: its report, and what the run left out.
type Result struct {
	Report *report.Report

	// Core is the solved core the report was decided over, which explain
	// and the corpus runner read.
	Core *core.Result

	// Failing is the subject of every finding that fails the run, those the
	// maximum finding count left out of Report included, in kinds.json's
	// order.
	Failing []vocab.Subject

	// Unlisted is every finding the core published that a dial or a record
	// keeps out of Report, in the core's candidate order.
	Unlisted []Unlisted

	// Evidence is what each exemption rests on, by place, where the request asks
	// for it.
	Evidence []graph.Evidence

	// Omitted is every language the run left out because its front end
	// found no program of it, in the order they ran.
	Omitted []Omission
}

// Unlisted is one finding the core published and the report does not list.
type Unlisted struct {
	// By is what keeps it out: the dial or the record kind that withholds
	// it, as a stale record's message names it.
	By suppress.Withholding

	Code vocab.Code

	// Ref is the public ref the report would name its subject by.
	Ref string

	Confidence vocab.Class
}

// Omission is a language the run left out: its front end found no program.
type Omission struct {
	// Failure is what the front end said.
	Failure string

	Language vocab.Language

	// Dropped is the declared consumers the run leaves out with it.
	Dropped []string
}

// Analyze runs one analysis. An error is a run that produced no report, or a
// baseline it could not write.
func Analyze(ctx context.Context, req *Request) (*Result, error) {
	if err := documents.Check(ctx, req.Root); err != nil {
		return nil, err
	}
	in, census, planned, err := start(req.Resolved, req.Scope)
	if err != nil {
		return nil, err
	}
	graphs, err := produce(ctx, req, planned)
	if err != nil {
		return nil, err
	}
	last, omitted, err := narrow(ctx, req, &in, census, planned, graphs)
	if err != nil {
		return nil, err
	}
	s, err := newSolve(ctx, req, last, graphs)
	if err != nil {
		return nil, err
	}
	r, failing, unlisted, err := s.publish()
	if err != nil {
		return nil, err
	}
	if req.BaselineWrite {
		if err := s.writeBaseline(); err != nil {
			return nil, err
		}
	}
	return &Result{Report: r, Failing: failing, Unlisted: unlisted, Omitted: omitted, Core: s.res, Evidence: s.evidence()}, nil
}

// Plan is the plan [Analyze] makes over resolved and declared before it runs
// any front end; an error is the refusal or failure that ends that run there.
func Plan(resolved *config.Resolved, declared *scope.Document) (*plan.Plan, error) {
	_, _, planned, err := start(resolved, declared)
	return planned, err
}

// start is the first plan with its input and the census it read, which a
// plan without the languages left out reads again.
func start(resolved *config.Resolved, declared *scope.Document) (plan.Input, *plan.Census, *plan.Plan, error) {
	in := plan.Input{Scope: declared, Languages: resolved.Config.Languages}
	census := plan.NewCensus(plan.Disk{})
	planned, err := plan.Make(&in, census)
	return in, census, planned, err
}
