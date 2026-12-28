package findings

import (
	"github.com/cplieger/deadset/v2/internal/report"
)

// ReportedPath is path as a report, a facts document or a baseline row carries it,
// every character as the file name holds it. Every path those documents carry is
// built through it, so their spelling is decided in one place.
func ReportedPath(path string) string {
	return path
}

// Written is f's details as the report carries them.
func (f *Finding) Written() report.Details { return f.Details.document() }

func (p *Position) document() report.Position {
	return report.Position{Path: ReportedPath(p.Path), Line: p.Line, Column: p.Column, EndLine: p.EndLine}
}

func (d *Details) document() report.Details {
	written := report.Details{
		NarrowerVisibility: d.NarrowerVisibility,
		ExcludedBy:         d.ExcludedBy,
		DependencyClass:    d.DependencyClass,
		Replacement:        d.Replacement,
		Mechanism:          d.Mechanism,
		Overlap:            omitted(d.Overlap),
		RemovesLastUseOf:   omitted(d.RemovesLastUseOf),
	}
	if d.Entry != nil {
		written.Entry = &report.Entry{Code: d.Entry.Code, Symbol: d.Entry.Symbol, Path: ReportedPath(d.Entry.Path), Reason: d.Entry.Reason}
	}
	if d.Implementations != nil {
		written.Implementations = make([]report.Positioned, len(d.Implementations))
		for i := range d.Implementations {
			one := &d.Implementations[i]
			written.Implementations[i] = report.Positioned{Ref: one.Ref, Name: one.Name, Position: one.Position.document()}
		}
	}
	for i := range d.WritePositions {
		written.WritePositions = append(written.WritePositions, d.WritePositions[i].document())
	}
	if d.NameLiteral != nil {
		at := d.NameLiteral.document()
		written.NameLiteral = &at
	}
	return written
}

// omitted is items, or nil where it holds none, so an optional member with
// nothing to say is left out rather than written empty.
func omitted(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	return items
}
