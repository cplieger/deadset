package schema

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// The strings the proto front end's graph names its fragments, reasons and
// rows by.
const (
	graphLanguage   = "proto"
	graphReading    = "proto"
	reasonDeclares  = "schema"
	reasonMember    = "member"
	reasonTypeUse   = "type"
	reasonUnclean   = "unclean-file"
	rowSchemaReach  = "schema-reach"
	mechanismInline = "inline"
)

// namespaceOf is each symbol kind's proto namespace, contract/grammar/boundary.md.
var namespaceOf = map[string]string{
	kindMessage: "message", kindEnum: "enum", kindField: "field", kindValue: "value", kindService: "service", kindRPC: "rpc",
}

// Emit writes the reading's graph to sink: one fragment per schema file
// that compiled, in path order, then the coverage, its notes and End.
func (res *readResult) Emit(sink graph.Sink) error {
	r := res.reading
	var files []*schemaFile
	for _, f := range r.files {
		if f.unit != nil {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b *schemaFile) int { return strings.Compare(a.rel, b.rel) })
	unclean := slices.Sorted(func(yield func(string) bool) {
		for rel := range r.unclean {
			if !yield(rel) {
				return
			}
		}
	})
	entries := make([]graph.CoverageEntry, 0, len(files))
	for i, f := range files {
		var asked []string
		if i == 0 {
			asked = unclean
		}
		if err := r.fragment(sink, f, asked); err != nil {
			return err
		}
		entries = append(entries, graph.CoverageEntry{Subject: graph.Bytes(f.rel), Configuration: graph.Bytes(graphReading), State: graph.StateLoaded})
	}
	if err := sink.Coverage(0, 1, entries); err != nil {
		return err
	}
	return r.report(sink)
}

// report sends the reading's notes as report items, then End.
func (r *reading) report(sink graph.Sink) error {
	for i := range r.notes {
		if err := sink.Report(&graph.ReportItem{Note: &r.notes[i]}); err != nil {
			return err
		}
	}
	return sink.End()
}

// fragOut is one schema file's fragment as it is assembled.
type fragOut struct {
	f     *schemaFile
	local map[*decl]uint32
	at    map[graph.Str]graph.Name
	table []graph.Str
	seen  map[string]bool
	edges []graph.Edge
}

func (fo *fragOut) name(s string) graph.Name {
	str := graph.Bytes(s)
	if i, ok := fo.at[str]; ok {
		return i
	}
	fo.table = append(fo.table, str)
	fo.at[str] = graph.Name(len(fo.table) - 1) //nolint:gosec // a table never nears 2^31 strings
	return fo.at[str]
}

func (fo *fragOut) add(e *graph.Edge, key string) {
	if !fo.seen[key] {
		fo.seen[key] = true
		fo.edges = append(fo.edges, *e)
	}
}

// fragment sends schema file f's fragment, with a question over the whole
// target for each unclean file of asked.
func (r *reading) fragment(sink graph.Sink, f *schemaFile, asked []string) error {
	fo := &fragOut{f: f, local: map[*decl]uint32{}, at: map[graph.Str]graph.Name{}, seen: map[string]bool{}}
	decls := slices.Clone(f.decls)
	starts := lineStarts(f.src)
	offsetOf := func(d *decl) uint32 { return starts[min(max(d.line-1, 0), len(starts)-1)] }
	slices.SortFunc(decls, func(a, b *decl) int {
		return cmp.Or(cmp.Compare(offsetOf(a), offsetOf(b)), strings.Compare(a.kind, b.kind), strings.Compare(a.ref, b.ref))
	})
	file := localIDs(fo, decls, offsetOf)
	nodes := make([]graph.Node, 0, len(decls)+1)
	var roots []graph.Root
	cands := make([]graph.Candidate, 0, len(decls))
	for _, d := range decls {
		id := fo.local[d]
		if id > file && len(nodes) == int(file) {
			nodes = append(nodes, fileNode(fo, file, len(starts)))
		}
		nodes = append(nodes, nodeOf(fo, d, id, offsetOf(d)))
		declares(fo, d, id)
		r.uses(fo, d, id)
		site := graph.Site{Path: fo.name(f.rel), Line: uint32(max(d.line, 1)), Column: uint32(max(d.column, 1))} //nolint:gosec // positions fit
		if reason := r.rooted[d]; reason != "" {
			roots = append(roots, graph.Root{Node: id, Tier: graph.TierExemption, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactUsed}, Reason: fo.name(reason)})
		}
		code := fo.name(string(codeOf[d.kind]))
		cands = append(cands, graph.Candidate{ID: uint32(len(cands)), Subject: graph.Subject{Node: id}, Code: code, Site: site, Condition: []graph.Predicate{{Op: graph.OpDead}}, Finding: spellingOf(fo, d)}) //nolint:gosec // one per node
	}
	marks := r.fileMarks(fo)
	if len(nodes) == len(decls) {
		nodes = append(nodes, fileNode(fo, file, len(starts)))
	}
	questions := make([]graph.Question, 0, len(asked))
	for _, rel := range asked {
		questions = append(questions, graph.Question{Scope: graph.ScopeTarget, Site: graph.Site{Path: fo.name(rel), Line: 1, Column: 1}, Reason: fo.name(reasonUnclean)})
	}
	sum := sha256.Sum256(f.src)
	fb, err := sink.Fragment(&graph.Fragment{
		Key:            graph.FragmentKey{Language: graph.Text(graphLanguage), Package: graph.Bytes(f.rel), Reading: graph.Bytes(graphReading)},
		Configurations: []graph.Str{graph.Bytes(graphReading)},
		Inputs: graph.Inputs{
			FrontEnd: graph.Text(Name), Conventions: graph.Text("1"), Reusable: true,
			InputsPart: graph.InputsPart{Files: []graph.FileDigest{{Path: graph.Bytes(f.rel), SHA256: hex.EncodeToString(sum[:])}}},
		},
	})
	if err != nil {
		return err
	}
	if err := fb.Names(0, fo.table); err != nil {
		return err
	}
	for _, send := range []func() error{
		func() error { return each(nodes, fb.Node) }, func() error { return each(fo.edges, fb.Edge) },
		func() error { return each(roots, fb.Root) }, func() error { return each(cands, fb.Candidate) },
		func() error { return each(questions, fb.Question) }, func() error { return each(marks, fb.Mark) },
	} {
		if err := send(); err != nil {
			return err
		}
	}
	return fb.Complete(graph.Counts{
		Names: 1, Nodes: count(nodes), Edges: count(fo.edges), Roots: count(roots), Candidates: count(cands), Questions: count(questions), Marks: count(marks),
	})
}

// nodeOf is declaration d's node, local id id, its span starting at the
// line's offset start.
func nodeOf(fo *fragOut, d *decl, id, start uint32) graph.Node {
	n := graph.Node{
		ID: id, Ref: fo.name(d.ref), Kind: fo.name(d.kind), Reportable: true,
		Spans: []graph.Span{{
			Path: fo.name(fo.f.rel), Start: start, End: start,
			Line: uint32(max(d.line, 1)), EndLine: uint32(max(d.end, d.line, 1)), Column: uint32(max(d.column, 1)), //nolint:gosec // positions fit
		}},
	}
	if d.parent != nil {
		owner := fo.local[d.parent]
		n.Owner = &owner
	}
	if d.class != vocab.Certain && d.class != "" {
		n.Caps = []graph.Cap{{Class: fo.name(string(d.class)), Row: fo.name(rowSchemaReach)}}
	}
	return n
}

// localIDs numbers decls, sorted, in fo and is the file node's id: the
// file's node starts at offset 0 and ends past every declaration that does,
// so it follows those in the canonical order.
func localIDs(fo *fragOut, decls []*decl, offsetOf func(*decl) uint32) uint32 {
	file := uint32(0)
	for i, d := range decls {
		fo.local[d] = uint32(i)
		if offsetOf(d) == 0 {
			file++
		} else {
			fo.local[d]++
		}
	}
	return file
}

// fileMarks is the mark of every directive written in fo's file.
func (r *reading) fileMarks(fo *fragOut) []graph.Mark {
	var out []graph.Mark
	for i := range r.marks {
		if m := &r.marks[i]; m.rec.Path == fo.f.rel {
			out = append(out, markOf(fo, m))
		}
	}
	return out
}

// fileNode is schema file fo.f's node, local id id, which no edge reaches
// and no candidate reports: the host names a directive that binds no
// declaration by its file's ref.
func fileNode(fo *fragOut, id uint32, lines int) graph.Node {
	return graph.Node{
		ID: id, Ref: fo.name(fileRef(fo.f)), Kind: fo.name(kindFile),
		Spans: []graph.Span{{Path: fo.name(fo.f.rel), End: uint32(len(fo.f.src)), Line: 1, EndLine: uint32(lines), Column: 1}}, //nolint:gosec // a schema file never nears 4 GiB
	}
}

// declares writes the edge from d's identity to its node, and, for a
// member, the requirement of its container.
func declares(fo *fragOut, d *decl, id uint32) {
	file, full := fo.name(fo.f.importPath), fo.name(fullName(fo.f, d))
	ns := fo.name(namespaceOf[d.kind])
	fo.add(&graph.Edge{
		From: graph.Endpoint{Boundary: &graph.Boundary{Role: graph.RoleDeclares, Protocol: fo.name(graphLanguage), Namespace: ns, Name: full, File: file}},
		To:   graph.Local(id), Kind: graph.EdgeRuntime, Use: graph.UseOther, Tier: graph.TierCaller, Reason: fo.name(reasonDeclares),
	}, "d"+strconv.Itoa(int(id)))
	if d.parent != nil {
		fo.add(&graph.Edge{
			From: graph.Local(id), To: graph.Local(fo.local[d.parent]), Kind: graph.EdgeRequires, Use: graph.UseType,
			Tier: graph.TierCaller, Reason: fo.name(reasonMember),
		}, "m"+strconv.Itoa(int(id)))
	}
}

// uses writes the requirement of each type d names: local within its file,
// by ref into another file of the target, and nothing for a type outside it.
func (r *reading) uses(fo *fragOut, d *decl, id uint32) {
	for _, ref := range d.uses {
		to := r.byRef[ref]
		if to == nil || to.file.unit == nil {
			continue
		}
		end := graph.Local(fo.local[to])
		if to.file != fo.f {
			end = graph.Endpoint{Remote: &graph.Remote{
				Language: fo.name(graphLanguage), Package: fo.name(to.file.rel), Reading: fo.name(graphReading), Ref: fo.name(to.ref),
			}}
		}
		fo.add(&graph.Edge{From: graph.Local(id), To: end, Kind: graph.EdgeRequires, Use: graph.UseType, Tier: graph.TierCaller, Reason: fo.name(reasonTypeUse)},
			"u"+strconv.Itoa(int(id))+">"+ref)
	}
}

// fullName is d's proto full name, pkg.Svc/Method for an RPC.
func fullName(f *schemaFile, d *decl) string {
	name := d.name
	if d.kind == kindRPC {
		if i := strings.LastIndexByte(name, '.'); i >= 0 {
			name = name[:i] + "/" + name[i+1:]
		}
	}
	if pkg := f.unit.File.Package; pkg != "" {
		return pkg + "." + name
	}
	return name
}

// lineStarts is the byte offset each line of src starts at.
func lineStarts(src []byte) []uint32 {
	starts := []uint32{0}
	for i, rest := 0, src; ; {
		j := bytes.IndexByte(rest, '\n')
		if j < 0 {
			return starts
		}
		i += j + 1
		rest = rest[j+1:]
		starts = append(starts, uint32(i)) //nolint:gosec // a schema file never nears 4 GiB
	}
}

// each sends every record of xs, stopping at the first refusal.
func each[T any](xs []T, send func(*T) error) error {
	for i := range xs {
		if err := send(&xs[i]); err != nil {
			return err
		}
	}
	return nil
}

func count[T any](xs []T) uint32 { return uint32(len(xs)) } //nolint:gosec // a fragment never nears 2^31 records

// spellingOf is how a finding about d reads, as findingOf writes it.
func spellingOf(fo *fragOut, d *decl) graph.Spelling {
	exported := true
	sp := graph.Spelling{
		Kind: d.kind, Name: fo.name(d.name), Exported: &exported, EndLine: uint32(max(d.end, d.line, 1)), //nolint:gosec // positions fit
		Message: fo.name(messageOf[codeOf[d.kind]]),
	}
	if d.parent != nil {
		parent := fo.name(d.parent.ref)
		sp.Parent = &parent
	}
	return sp
}

// markOf is directive m's mark: an exact mark on the declaration it binds
// where its code reports a declaration, one naming the declaration where
// its code reports another subject, else one binding nothing, its reason
// empty where the directive carries none.
func markOf(fo *fragOut, m *directiveMark) graph.Mark {
	site := graph.Site{Path: fo.name(m.rec.Site.Path), Line: uint32(max(m.rec.Site.Line, 1)), Column: uint32(max(m.rec.Site.Column, 1))} //nolint:gosec // positions fit
	mark := graph.Mark{
		Codes: []graph.Name{fo.name(string(m.rec.Code))}, Record: site, Text: fo.name(m.rec.Symbol),
		Mechanism: fo.name(mechanismInline), Reason: fo.name(m.rec.Reason),
	}
	if m.d != nil {
		mark.Nodes, mark.Exact = []uint32{fo.local[m.d]}, m.rec.MarksLive()
	}
	return mark
}
