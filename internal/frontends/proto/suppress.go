package schema

import (
	"fmt"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/proto/proto"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/segment"
)

// directiveMark is one inline directive as the graph writes it: the record
// it reads as, and the declaration it binds, nil where it binds none.
type directiveMark struct {
	d   *decl
	rec suppress.Record
}

// directives is schemas.21's inline directives: every directive of each
// schema file's line comments, one mark per code and declaration it binds,
// one binding nothing per code where it binds no declaration, and one with
// no reason per code where it carries none (graph.md "mark"). The host
// reads the ignore file and the baseline itself.
func (r *reading) directives() error {
	for _, f := range r.files {
		if f.unit == nil {
			continue
		}
		for _, c := range f.unit.File.LineComments {
			marks, err := directive(f, c)
			if err != nil {
				return err
			}
			r.marks = append(r.marks, marks...)
		}
	}
	return nil
}

// directive reads one // comment: no mark where it is no directive, else
// one per code and declaration it binds.
func directive(f *schemaFile, c proto.LineComment) ([]directiveMark, error) {
	read := suppress.ReadDirective(c.Text)
	if read.Verdict == suppress.NotADirective {
		return nil, nil
	}
	site := suppress.Site{Path: f.rel, File: f.rel, Line: int(c.Line) + 1, Column: utf16Column(f.src, int(c.Line), int(c.Column))}
	if read.Verdict == suppress.Malformed {
		return nil, suppress.MalformedDirective(c.Text, site)
	}
	line := site.Line + 1
	if !c.Alone {
		line = site.Line
	}
	bound := slices.DeleteFunc(slices.Clone(f.decls), func(d *decl) bool { return d.line != line })
	var marks []directiveMark
	for _, code := range read.Codes {
		one := suppress.Record{Code: code, Path: f.rel, Reason: read.Reason, Mechanism: suppress.Inline, Site: site}
		if read.Verdict == suppress.Reasonless {
			one.Reason = ""
			marks = append(marks, directiveMark{rec: one})
			continue
		}
		if len(bound) == 0 {
			marks = append(marks, directiveMark{rec: one})
		}
		for _, d := range bound {
			one.Symbol, one.Bound = d.ref, key(d)
			marks = append(marks, directiveMark{rec: one, d: d})
		}
	}
	return marks, nil
}

func key(d *decl) string { return fmt.Sprintf("%s:%d:%d", d.file.rel, d.line, d.column) }

// fileRef is symbol-ref.md's schema file reference of schema file f: the
// package's scope, the import path spelled segment by segment as a file
// operand, and the :file selector.
func fileRef(f *schemaFile) string {
	return scopeOf(f.unit.File.Package) + segment.SpellPath(segment.FileOperand, f.importPath) + ":file"
}
