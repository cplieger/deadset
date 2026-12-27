// Package core is the one reachability pass over every front end's graph: it
// folds each fragment into interned tables as the builder accepts it, links
// the fragments by public ref and boundary identity, runs one worklist of
// typed facts, and decides each candidate's publication, deletion component
// and confidence. contract/grammar/graph.md states what each record means.
package core

import (
	"errors"
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Core holds every folded fragment of a run. Fold it fragments, give it each
// transfer's coverage, then Solve it once.
type Core struct {
	strs        map[graph.Str]int
	rootsCap    map[int]bool
	off         func(string) bool
	minimum     vocab.Class
	str         []graph.Str
	frags       []frag
	nodes       []node
	caps        []capRow
	deps        []int
	spans       []span
	ends        []endpoint
	edges       []edge
	roots       []root
	cands       []cand
	details     []detail
	conds       []graph.Predicate
	questions   []question
	unread      []unread
	marks       []mark
	notes       []note
	ints        []int
	coverage    []coverage
	entries     []edgeEntry
	userRoots   []userRoot
	records     []record
	publication bool
	solved      bool
}

// New is an empty core.
func New() *Core { return &Core{strs: map[graph.Str]int{}} }

// intern is the core's index of s.
func (c *Core) intern(s graph.Str) int {
	if i, ok := c.strs[s]; ok {
		return i
	}
	c.str = append(c.str, s)
	c.strs[s] = len(c.str) - 1
	return len(c.str) - 1
}

// lookup is the core's index of s, or -1 when no record named it.
func (c *Core) lookup(s graph.Str) int {
	if i, ok := c.strs[s]; ok {
		return i
	}
	return -1
}

type frag struct {
	configs                []int
	language, pkg, reading int
	module                 int
	firstNode, nodes       int
	firstCand, cands       int
}

const (
	flagReportable uint8 = 1 << iota
	flagGenerated
	flagTest
)

type node struct {
	ref, frag   int
	kind        int
	owner       int
	capAt, capN int
	depAt, depN int
	// spanAt, spanN are its spans in the span table.
	spanAt, spanN int
	hazards       uint8
	flags         uint8
}

type capRow struct{ class, row int }

// span is one source range of a node, its path interned.
type span struct {
	path                  int
	line, endLine, column uint32
}

// endpoint is a remote node or a boundary identity; an edge names one by a
// negative index, and a local node by its id.
type endpoint struct {
	role      graph.Role
	frag      int
	language  int
	pkg       int
	reading   int
	ref       int
	protocol  int
	namespace int
	name      int
	file      int
	scope     int
	cap       int
	boundary  bool
}

type edge struct {
	use  graph.Use
	kind graph.EdgeKind
	// role is the boundary role of a link the core makes itself: edge-side
	// for an edges-file entry's links, empty for every other.
	role graph.Role
	// discards is the result indexes a call that reads its callee's other
	// results drops.
	discards  []uint32
	to        int
	reason    int
	frag      int
	from      int
	fires     factSet
	gives     factSet
	when      factSet
	tier      uint8
	synthetic bool
}

type root struct {
	use          graph.Use
	discards     []uint32
	node, reason int
	gives        factSet
	tier         uint8
	hypothetical bool
}

type cand struct {
	part     *graph.Span
	spelling spelling
	node     int
	code     int
	sitePath int
	detailAt int
	detailN  int
	condAt   int
	condN    int
	frag     int
	site     graph.Site
}

type detail struct{ key, value int }

// spelling is a candidate's graph.Spelling with its strings interned.
type spelling struct {
	exported           *bool
	kind               string
	details            graph.FindingDetails
	parent, referenced int
	name, message      int
	endLine            uint32
}

type question struct {
	scope           graph.Scope
	nodesAt, nodesN int
	reason          int
	frag            int
	// path is the string of the file the question is asked at.
	path int
}

type unread struct {
	scope graph.Scope
	frag  int
}

type mark struct {
	codesAt, codesN int
	nodesAt, nodesN int
	candsAt, candsN int
	reason          int
	text, mechanism int
	path            int
	line, column    uint32
	// written is where a front end's directive is written (graph.Mark's
	// Written), -1 where the front end names no such place.
	written int
	// record is the host's index of an ignore entry or baseline row the
	// mark stands for, -1 for a front end's mark.
	record int
	frag   int
	exact  bool
}

type note struct{ code, frag int }

type coverage struct {
	state    graph.State
	language int
	subject  int
	consumer bool
}

// Fold takes one complete fragment; it is graph.NewBuilder's fold. The core
// keeps its own interned copy, so the fragment is garbage once Fold returns.
func (c *Core) Fold(b *graph.Built) error {
	if c.solved {
		return errors.New("core: a fragment after Solve")
	}
	fd := folding{c: c, b: b, fi: len(c.frags), names: make([]int, len(b.Names))}
	for i, s := range b.Names {
		fd.names[i] = c.intern(s)
	}
	f := frag{
		language: c.intern(b.Fragment.Key.Language), pkg: c.intern(b.Fragment.Key.Package), reading: c.intern(b.Fragment.Key.Reading),
		module:    c.intern(b.Fragment.Module),
		firstNode: len(c.nodes), nodes: len(b.Nodes),
		firstCand: len(c.cands), cands: len(b.Candidates),
	}
	for _, s := range b.Fragment.Configurations {
		f.configs = append(f.configs, c.intern(s))
	}
	c.frags = append(c.frags, f)
	fd.firstNode, fd.firstCand = f.firstNode, f.firstCand
	fd.nodes()
	fd.edges()
	fd.candidates()
	fd.holds()
	fd.marks()
	return nil
}

// folding is one fragment being folded: its names in the core's tables.
type folding struct {
	c                    *Core
	b                    *graph.Built
	names                []int
	fi                   int
	firstNode, firstCand int
}

func (fd *folding) local(id uint32) int { return fd.firstNode + int(id) }

// ints appends ids, each offset by base, to the core's int pool.
func (fd *folding) ints(ids []uint32, base int) (at, n int) {
	c := fd.c
	at = len(c.ints)
	for _, id := range ids {
		c.ints = append(c.ints, base+int(id))
	}
	return at, len(ids)
}

func (fd *folding) nodes() {
	c, names := fd.c, fd.names
	for i := range fd.b.Nodes {
		n := &fd.b.Nodes[i]
		nd := node{
			ref: names[n.Ref], frag: fd.fi, owner: -1, kind: names[n.Kind],
			capAt: len(c.caps), capN: len(n.Caps),
			depAt: len(c.deps), depN: len(n.Dependents),
			spanAt: len(c.spans), spanN: len(n.Spans),
			hazards: hazardBits(n.Hazards), flags: nodeFlags(n),
		}
		for _, sp := range n.Spans {
			c.spans = append(c.spans, span{path: names[sp.Path], line: sp.Line, endLine: sp.EndLine, column: sp.Column})
		}
		if n.Owner != nil {
			nd.owner = fd.local(*n.Owner)
		}
		for _, k := range n.Caps {
			c.caps = append(c.caps, capRow{class: names[k.Class], row: names[k.Row]})
		}
		for _, d := range n.Dependents {
			c.deps = append(c.deps, fd.local(d))
		}
		c.nodes = append(c.nodes, nd)
	}
}

func hazardBits(hs []graph.Hazard) uint8 {
	var bits uint8
	for _, h := range hs {
		bits |= 1 << slices.Index(hazards, h)
	}
	return bits
}

func nodeFlags(n *graph.Node) uint8 {
	var flags uint8
	if n.Reportable {
		flags |= flagReportable
	}
	if n.Generated {
		flags |= flagGenerated
	}
	if n.Test {
		flags |= flagTest
	}
	return flags
}

// end is the index an edge keeps for e: a local node's id, or the negated
// place of a remote or boundary endpoint in the core's endpoint table.
func (fd *folding) end(e *graph.Endpoint) int {
	c, names := fd.c, fd.names
	switch {
	case e.Node != nil:
		return fd.local(*e.Node)
	case e.Remote != nil:
		r := e.Remote
		c.ends = append(c.ends, endpoint{frag: fd.fi, language: names[r.Language], pkg: names[r.Package], reading: names[r.Reading], ref: names[r.Ref]})
	default:
		bd := e.Boundary
		ep := endpoint{frag: fd.fi, boundary: true, role: bd.Role, protocol: names[bd.Protocol], namespace: names[bd.Namespace], name: names[bd.Name], file: names[bd.File], scope: -1, cap: -1}
		if bd.Scope != nil {
			ep.scope = names[*bd.Scope]
		}
		if bd.Cap != nil {
			ep.cap = names[*bd.Cap]
		}
		c.ends = append(c.ends, ep)
	}
	return -len(c.ends)
}

func (fd *folding) edges() {
	c, names := fd.c, fd.names
	for i := range fd.b.Edges {
		e := &fd.b.Edges[i]
		ed := edge{
			from: fd.end(&e.From), to: fd.end(&e.To), reason: names[e.Reason], kind: e.Kind, use: e.Use,
			tier: tierOf(e.Tier), when: setOf(e.When), gives: setOf(e.Gives), fires: allFacts, frag: fd.fi, discards: e.Discards,
		}
		if ed.from >= 0 && c.nodes[ed.from].flags&flagTest == 0 {
			ed.fires &^= 1 << factTest
		}
		c.edges = append(c.edges, ed)
	}
	for _, r := range fd.b.Roots {
		c.roots = append(c.roots, root{node: fd.local(r.Node), reason: names[r.Reason], gives: setOf(r.Gives), tier: tierOf(r.Tier), hypothetical: r.Caller == graph.CallerHypothetical, use: r.Use, discards: r.Discards})
	}
}

func (fd *folding) candidates() {
	c, names := fd.c, fd.names
	for i := range fd.b.Candidates {
		k := &fd.b.Candidates[i]
		cd := cand{
			node: fd.local(k.Subject.Node), code: names[k.Code], site: k.Site, sitePath: names[k.Site.Path], frag: fd.fi,
			detailAt: len(c.details), detailN: len(k.Details), condAt: len(c.conds), condN: len(k.Condition),
			spelling: spelling{
				parent: -1, referenced: -1, exported: k.Finding.Exported, details: k.Finding.Details, kind: k.Finding.Kind,
				name: names[k.Finding.Name], message: names[k.Finding.Message], endLine: k.Finding.EndLine,
			},
		}
		if k.Subject.Part != nil {
			p := *k.Subject.Part
			cd.part = &p
		}
		for _, d := range k.Details {
			c.details = append(c.details, detail{key: names[d.Key], value: names[d.Value]})
		}
		if k.Finding.Parent != nil {
			cd.spelling.parent = names[*k.Finding.Parent]
		}
		if k.Finding.Referenced != nil {
			cd.spelling.referenced = names[*k.Finding.Referenced]
		}
		c.conds = append(c.conds, k.Condition...)
		c.cands = append(c.cands, cd)
	}
}

// holds folds the questions, unread entries and notes.
func (fd *folding) holds() {
	c, names := fd.c, fd.names
	for i := range fd.b.Questions {
		q := &fd.b.Questions[i]
		qu := question{scope: q.Scope, reason: names[q.Reason], frag: fd.fi, path: names[q.Site.Path]}
		qu.nodesAt, qu.nodesN = fd.ints(q.Nodes, fd.firstNode)
		c.questions = append(c.questions, qu)
	}
	for i := range fd.b.Unread {
		u := &fd.b.Unread[i]
		c.unread = append(c.unread, unread{scope: u.Scope, frag: fd.fi})
	}
	for _, n := range fd.b.Notes {
		c.notes = append(c.notes, note{code: names[n.Code], frag: fd.fi})
	}
}

func (fd *folding) marks() {
	c, names := fd.c, fd.names
	for i := range fd.b.Marks {
		m := &fd.b.Marks[i]
		mk := mark{
			reason: names[m.Reason], exact: m.Exact, frag: fd.fi, record: -1,
			text: names[m.Text], mechanism: names[m.Mechanism], path: names[m.Record.Path], line: m.Record.Line, column: m.Record.Column,
			written: -1,
		}
		if m.Written != nil {
			mk.written = names[*m.Written]
		}
		mk.codesAt, mk.codesN = len(c.ints), len(m.Codes)
		for _, code := range m.Codes {
			c.ints = append(c.ints, names[code])
		}
		mk.nodesAt, mk.nodesN = fd.ints(m.Nodes, fd.firstNode)
		mk.candsAt, mk.candsN = fd.ints(m.Candidates, fd.firstCand)
		c.marks = append(c.marks, mk)
	}
}

// Coverage takes one front end's coverage, for the fragments of language.
func (c *Core) Coverage(language string, entries []graph.CoverageEntry) {
	lang := c.intern(graph.Text(language))
	for _, e := range entries {
		c.coverage = append(c.coverage, coverage{language: lang, subject: c.intern(e.Subject), state: e.State, consumer: e.Consumer})
	}
}
