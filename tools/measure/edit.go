package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/tools/imports"
)

// errNoEdit is a unit the oracle cannot delete exactly, so it judges nothing.
var errNoEdit = errors.New("no exact edit")

// span is one finding's subject in a file: the line and UTF-16 column it
// starts at and the line it ends on.
type span struct {
	line, column, end int
}

// spansOf is each finding's subject by its target-relative file.
func spansOf(findings []map[string]any) (map[string][]span, error) {
	spans := map[string][]span{}
	for _, f := range findings {
		pos := asObject(f["position"])
		file, _ := field(pos, "path").(string)
		s := span{line: lineOf(field(pos, "line")), column: lineOf(field(pos, "column")), end: lineOf(field(pos, "end_line"))}
		if file == "" || s.line < 1 || s.column < 1 || !validRelative(file) {
			return nil, fmt.Errorf("%w: a finding of %v names no position in the target", errNoEdit, field(asObject(f["symbol"]), "ref"))
		}
		spans[file] = append(spans[file], span{s.line, s.column, max(s.end, s.line)})
	}
	return spans, nil
}

// validRelative reports whether a report path names a file below the target.
func validRelative(p string) bool {
	return !path.IsAbs(p) && path.Clean(p) == p && p != ".." && !strings.HasPrefix(p, "../")
}

// deleteUnit removes every finding's subject from its file below the target
// root, through root so no edit leaves it: a file whose subjects span every
// line goes, a Go file loses exactly the declarations named and the imports
// that leaves unused, and any other file the lines of its subjects. A
// subject the oracle cannot remove exactly is an errNoEdit.
func deleteUnit(root *os.Root, findings []map[string]any) error {
	spans, err := spansOf(findings)
	if err != nil {
		return err
	}
	for _, file := range slices.Sorted(maps.Keys(spans)) {
		if err := deleteFromFile(root, file, spans[file]); err != nil {
			return err
		}
	}
	return nil
}

// deleteFromFile removes the subjects spans names from one file below root.
func deleteFromFile(root *os.Root, file string, spans []span) error {
	data, err := root.ReadFile(file)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if i := slices.IndexFunc(spans, func(s span) bool { return s.end > len(lines) }); i >= 0 {
		return fmt.Errorf("%w: %s has %d lines, and a finding spans %d to %d", errNoEdit, file, len(lines), spans[i].line, spans[i].end)
	}
	if slices.ContainsFunc(spans, func(s span) bool { return s.line == 1 && s.end == len(lines) }) {
		return root.Remove(file)
	}
	var out []byte
	if strings.HasSuffix(file, ".go") {
		out, err = deleteGo(file, data, spans)
	} else {
		out, err = deleteLines(file, lines, spans)
	}
	if err != nil {
		return err
	}
	return root.WriteFile(file, out, 0o600)
}

// deleteLines removes the lines of each span, merged where they overlap. A
// span whose first line holds the end of another statement before its column
// shares that line with a declaration the unit keeps.
func deleteLines(file string, lines []string, spans []span) ([]byte, error) {
	var ranges [][2]int
	for _, s := range spans {
		if prefix := columnPrefix(lines[s.line-1], s.column); strings.ContainsAny(prefix, ";{}=") {
			return nil, fmt.Errorf("%w: %s:%d holds another declaration before column %d", errNoEdit, file, s.line, s.column)
		}
		ranges = append(ranges, [2]int{s.line - 1, s.end})
	}
	for _, r := range mergeRanges(ranges) {
		lines = slices.Delete(lines, r[0], r[1])
	}
	return []byte(strings.Join(lines, "")), nil
}

// columnPrefix is the text of line before a UTF-16 column.
func columnPrefix(line string, column int) string {
	units := 0
	for i, r := range line {
		if units >= column-1 {
			return line[:i]
		}
		units += len(utf16.Encode([]rune{r}))
	}
	return line
}

// mergeRanges merges overlapping half-open ranges, returned last first so
// each can be deleted without moving the next.
func mergeRanges(ranges [][2]int) [][2]int {
	slices.SortFunc(ranges, func(a, b [2]int) int { return a[0] - b[0] })
	var merged [][2]int
	for _, r := range ranges {
		if n := len(merged); n > 0 && r[0] <= merged[n-1][1] {
			merged[n-1][1] = max(merged[n-1][1], r[1])
			continue
		}
		merged = append(merged, r)
	}
	slices.Reverse(merged)
	return merged
}

// deleteGo removes the declaration each span names from a Go file: a
// function or method, a type, variable or constant spec (its whole group
// where every spec goes), or a field or interface method, each with its doc
// and line comment; then drops the imports left unused.
func deleteGo(file string, data []byte, spans []span) ([]byte, error) {
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, file, data, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("%w: %s does not parse: %v", errNoEdit, file, err)
	}
	decls := goDeclarations(parsed)
	at := func(pos token.Pos) span {
		p := fset.Position(pos)
		return span{line: p.Line, column: utf16Column(data, p.Offset, p.Column)}
	}
	chosen := map[ast.Node]int{}
	for _, sp := range spans {
		i := slices.IndexFunc(decls, func(d goDecl) bool {
			return slices.ContainsFunc(d.names, func(name token.Pos) bool { return at(name) == span{line: sp.line, column: sp.column} })
		})
		if i < 0 {
			return nil, fmt.Errorf("%w: %s:%d:%d names no declaration the oracle deletes", errNoEdit, file, sp.line, sp.column)
		}
		chosen[decls[i].node]++
	}
	var ranges [][2]int
	for _, d := range decls {
		switch n := chosen[d.node]; {
		case n == 0:
		case n < len(d.names):
			return nil, fmt.Errorf("%w: %s:%d declares other names beside the subject", errNoEdit, file, fset.Position(d.names[0]).Line)
		case d.group == nil || !d.group.chosenAll(decls, chosen):
			ranges = append(ranges, offsets(fset, d.from, d.to))
		}
	}
	for _, g := range groupsOf(decls) {
		if g.chosenAll(decls, chosen) {
			ranges = append(ranges, offsets(fset, g.from, g.to))
		}
	}
	out := slices.Clone(data)
	for _, r := range mergeRanges(ranges) {
		out = slices.Delete(out, r[0], r[1])
	}
	fixed, err := imports.Process(file, out, &imports.Options{Comments: true, TabIndent: true, TabWidth: 8})
	if err != nil {
		return nil, fmt.Errorf("%w: deleting from %s leaves it unparsable: %v", errNoEdit, file, err)
	}
	return fixed, nil
}

// utf16Column is the UTF-16 column of the byte at offset, whose byte column
// on its line is byteColumn.
func utf16Column(data []byte, offset, byteColumn int) int {
	line := data[offset-(byteColumn-1) : offset]
	units := 1
	for len(line) > 0 {
		r, size := utf8.DecodeRune(line)
		units += len(utf16.Encode([]rune{r}))
		line = line[size:]
	}
	return units
}

func offsets(fset *token.FileSet, from, to token.Pos) [2]int {
	return [2]int{fset.Position(from).Offset, fset.Position(to).Offset}
}

// goDecl is one declaration the oracle can delete from a Go file: the node
// it is, where each name it declares starts, the byte range that removes it,
// and the parenthesized group it belongs to, if any.
type goDecl struct {
	node     ast.Node
	group    *goGroup
	names    []token.Pos
	from, to token.Pos
}

// goGroup is a parenthesized declaration group.
type goGroup struct {
	from, to token.Pos
}

// chosenAll reports whether every name of every spec of the group is chosen.
func (g *goGroup) chosenAll(decls []goDecl, chosen map[ast.Node]int) bool {
	return !slices.ContainsFunc(decls, func(d goDecl) bool { return d.group == g && chosen[d.node] < len(d.names) })
}

func groupsOf(decls []goDecl) []*goGroup {
	var groups []*goGroup
	for _, d := range decls {
		if d.group != nil && !slices.Contains(groups, d.group) {
			groups = append(groups, d.group)
		}
	}
	return groups
}

// withDoc is where n starts with its doc comment.
func withDoc(doc *ast.CommentGroup, n ast.Node) token.Pos {
	if doc != nil {
		return doc.Pos()
	}
	return n.Pos()
}

// withComment is where n ends with its line comment.
func withComment(comment *ast.CommentGroup, n ast.Node) token.Pos {
	if comment != nil {
		return comment.End()
	}
	return n.End()
}

// goDeclarations is every declaration of a file the oracle can delete.
func goDeclarations(file *ast.File) []goDecl {
	var out []goDecl
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			out = append(out, goDecl{node: d, names: []token.Pos{d.Name.Pos()}, from: withDoc(d.Doc, d), to: d.End()})
		case *ast.GenDecl:
			out = append(out, genDecls(d)...)
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch t := n.(type) {
		case *ast.StructType:
			out = append(out, fieldDecls(t.Fields)...)
		case *ast.InterfaceType:
			out = append(out, fieldDecls(t.Methods)...)
		}
		return true
	})
	return out
}

// fieldDecls is each field or interface method of a list as a goDecl.
func fieldDecls(fields *ast.FieldList) []goDecl {
	out := make([]goDecl, 0, len(fields.List))
	for _, f := range fields.List {
		names := []token.Pos{f.Type.Pos()}
		if len(f.Names) > 0 {
			names = identPositions(f.Names)
		}
		out = append(out, goDecl{node: f, names: names, from: withDoc(f.Doc, f), to: withComment(f.Comment, f)})
	}
	return out
}

// genDecls is each spec of one import-free declaration as a goDecl: a lone
// spec removes its whole declaration, a grouped one itself.
func genDecls(d *ast.GenDecl) []goDecl {
	if d.Tok == token.IMPORT {
		return nil
	}
	var group *goGroup
	if d.Lparen.IsValid() {
		group = &goGroup{from: withDoc(d.Doc, d), to: d.End()}
	}
	var out []goDecl
	for _, spec := range d.Specs {
		var names []*ast.Ident
		var doc, comment *ast.CommentGroup
		switch s := spec.(type) {
		case *ast.TypeSpec:
			names, doc, comment = []*ast.Ident{s.Name}, s.Doc, s.Comment
		case *ast.ValueSpec:
			names, doc, comment = s.Names, s.Doc, s.Comment
		}
		one := goDecl{node: spec, names: identPositions(names), from: withDoc(doc, spec), to: withComment(comment, spec), group: group}
		if group == nil {
			one.from, one.to = withDoc(d.Doc, d), d.End()
		}
		out = append(out, one)
	}
	return out
}

func identPositions(ids []*ast.Ident) []token.Pos {
	out := make([]token.Pos, len(ids))
	for i, id := range ids {
		out[i] = id.Pos()
	}
	return out
}
