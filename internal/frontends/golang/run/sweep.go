package run

import (
	"context"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/findings"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/suppress"
	core "github.com/cplieger/deadset/v2/internal/host/suppress"
)

// Swept is the inline directives of every configuration: each record they
// write and what the grammar refused with a finding of its own.
type Swept struct {
	*Prepared

	Marks    []core.Record
	refusals []core.Refusal
}

// Facts reads the inline directives of every configuration and runs the
// findings pass over the facts alone ([findings.Facts]): no sweep, and no
// ignore file or baseline, which the host reads.
func (p *Prepared) Facts(ctx context.Context) (*Findings, error) {
	f, factsErr := p.facts(ctx)
	if err := refused(p.mark, factsErr); err != nil {
		return nil, err
	}
	return f, nil
}

func (p *Prepared) facts(ctx context.Context) (*Findings, error) {
	marks, refusals, err := p.inline()
	if err != nil {
		return nil, err
	}
	s := &Swept{Prepared: p, Marks: marks, refusals: refusals}
	in, err := s.input()
	if err != nil {
		return nil, err
	}
	computed, err := findings.Facts(in)
	if err != nil {
		return nil, err
	}
	if cause := context.Cause(ctx); cause != nil {
		return nil, cause
	}
	return &Findings{Swept: s, Result: computed}, nil
}

// inline is the records and refusals of the inline directives of every
// configuration.
func (p *Prepared) inline() ([]core.Record, []core.Refusal, error) {
	return suppress.Inline(p.loads.Len(), func(config int) (*suppress.Configuration, error) {
		one, err := p.loads.At(config)
		if err != nil {
			return nil, err
		}
		return &suppress.Configuration{Result: one.Result, Resolve: one.Resolve, Symbols: one.Symbols}, nil
	})
}
