package core

import (
	"maps"
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// record is one ignore entry or baseline row the host read, resolved to the
// nodes or candidates it names when the core is solved.
type record struct {
	code, ref, path, reason int
	mechanism               int
	index                   int
}

// Record is one ignore entry or baseline row: its code, the public ref and
// the target-relative path it names, its reason and mechanism, and the
// host's index of it. Solve resolves it by code, ref and path before the
// pass is seeded: a declaration code binds every declaration node carrying
// the ref with a span in the path, as an exact mark, which withholds the candidates of the
// code the ref names too ([Result.PartRef]), and every candidate of the code sited in the
// path whose ref detail is the ref; any other code binds the candidates
// of that code sited in the path whose node, or whose part, carries the ref.
// A record that resolves to nothing, or whose mechanism kinds.json's remedies
// give the code's subject no suppression by, is a mark that binds nothing.
func (c *Core) Record(code, ref, path, reason, mechanism string, index int) {
	c.records = append(c.records, record{
		code: c.intern(graph.Text(code)), ref: c.intern(graph.Text(ref)), path: c.intern(graph.Text(path)),
		reason: c.intern(graph.Text(reason)), mechanism: c.intern(graph.Text(mechanism)), index: index,
	})
}

// detailRef is the detail key a candidate names the ref its finding is
// reported under, where that is not its node's own: a part's ref, the
// enclosing declaration's ref of a declaration a function body makes, or
// the interface's ref a satisfaction assertion is reported under.
const detailRef = "ref"

// resolveRecords turns each record into a mark on what it names.
func (r *Result) resolveRecords() {
	c := r.c
	for _, rec := range c.records {
		m := mark{
			reason: rec.reason, text: rec.ref, mechanism: rec.mechanism, path: rec.path,
			record: rec.index, frag: -1, codesAt: len(c.ints), codesN: 1, written: -1,
		}
		c.ints = append(c.ints, rec.code)
		subject := vocab.Code(c.str[rec.code].Value).Subject()
		switch {
		case !subject.Names(c.str[rec.mechanism].Value):
			// The mark binds nothing: the record is stale unless dormant.
		case subject == vocab.SubjectDeclaration:
			m.exact = true
			m.nodesAt = len(c.ints)
			c.ints = append(c.ints, r.recordNodes(&rec)...)
			m.nodesN = len(c.ints) - m.nodesAt
			// A finding reported under another declaration's ref, a satisfaction
			// assertion's under its interface's, is named by that ref and its site.
			m.candsAt = len(c.ints)
			c.ints = append(c.ints, r.recordNamed(&rec)...)
			m.candsN = len(c.ints) - m.candsAt
		default:
			m.candsAt = len(c.ints)
			c.ints = append(c.ints, r.recordCands(&rec)...)
			m.candsN = len(c.ints) - m.candsAt
		}
		c.marks = append(c.marks, m)
	}
}

// recordNodes is every declaration node carrying rec's ref with a span in
// its path: a declaration code names no file, dependency or directive.
func (r *Result) recordNodes(rec *record) []int {
	c := r.c
	var out []int
	for _, n := range r.refIndex[rec.ref] {
		nd := &c.nodes[n]
		if subject, known := vocab.SubjectOf(c.str[nd.kind].Value); known && subject != vocab.SubjectDeclaration {
			continue
		}
		if slices.ContainsFunc(c.spans[nd.spanAt:nd.spanAt+nd.spanN], func(s span) bool { return s.path == rec.path }) {
			out = append(out, n)
		}
	}
	return out
}

// recordCands is every candidate of rec's code sited in its path whose node,
// or whose part, carries its ref.
func (r *Result) recordCands(rec *record) []int {
	c := r.c
	var out []int
	for i := range c.cands {
		k := &c.cands[i]
		if k.code == rec.code && k.sitePath == rec.path && (c.nodes[k.node].ref == rec.ref || r.hasDetail(k, detailRef, rec.ref)) {
			out = append(out, i)
		}
	}
	return out
}

// recordNamed is every candidate of rec's code sited in its path whose ref
// detail, not its node, carries its ref.
func (r *Result) recordNamed(rec *record) []int {
	c := r.c
	var out []int
	for i := range c.cands {
		k := &c.cands[i]
		if k.code == rec.code && k.sitePath == rec.path && c.nodes[k.node].ref != rec.ref && r.hasDetail(k, detailRef, rec.ref) {
			out = append(out, i)
		}
	}
	return out
}

// Mark is one suppression record as the core holds it: what the directive,
// entry or row says, and the public refs of what it binds.
type Mark struct {
	Text      string
	Mechanism string
	Reason    string
	Path      string
	// Written is where a front end's directive is written (graph.Mark's
	// Written), empty where the front end names no such place.
	Written string
	Codes   []string
	Bound   []string
	// Withholds is every candidate the mark withholds in the marked view.
	Withholds []int
	// Record is the host's index of the ignore entry or baseline row the mark
	// stands for, -1 for a front end's directive.
	Record int
	Line   uint32
	Column uint32
}

// Marks is every mark of the run, the front ends' in fragment order, then
// the host's records in the order given; Bound names each node's ref once,
// a bound candidate's node standing for it where the mark binds no node.
func (r *Result) Marks() []Mark {
	c := r.c
	out := make([]Mark, 0, len(c.marks))
	withholds := r.boundByMark()
	for i, m := range c.marks {
		mk := Mark{
			Text: c.str[m.text].Value, Mechanism: c.str[m.mechanism].Value, Reason: c.str[m.reason].Value,
			Path: c.str[m.path].Value, Record: m.record, Line: m.line, Column: m.column,
		}
		if m.written >= 0 {
			mk.Written = c.str[m.written].Value
		}
		mk.Withholds = withholds[i]
		for _, code := range c.ints[m.codesAt : m.codesAt+m.codesN] {
			mk.Codes = append(mk.Codes, c.str[code].Value)
		}
		bound := map[string]bool{}
		for _, n := range c.ints[m.nodesAt : m.nodesAt+m.nodesN] {
			bound[r.Ref(n).Value] = true
		}
		if m.nodesN == 0 {
			for _, k := range c.ints[m.candsAt : m.candsAt+m.candsN] {
				bound[r.Ref(c.cands[k].node).Value] = true
			}
		}
		mk.Bound = slices.Sorted(maps.Keys(bound))
		out = append(out, mk)
	}
	return out
}

// Held reports whether a record of code on ref is dormant rather than stale, because
// the analysis has a gap there: a question or a lost reading names a node of ref that
// has a candidate of code, or any node of ref for a part code, whose parts an unread
// body may hold, or an answer could change what a candidate of code about ref reads.
func (r *Result) Held(code, ref string) bool {
	part := vocab.Code(code).Subject() == vocab.SubjectPart
	for _, n := range r.Nodes(graph.Text(ref)) {
		asked := r.asked[n]
		if asked && part {
			return true
		}
		for i := range r.c.cands {
			if k := &r.c.cands[i]; k.node == n && r.c.str[k.code].Value == code && (asked || r.couldChange(n)) {
				return true
			}
		}
	}
	return false
}

// couldChange reports whether an answer could change what a condition about node n's
// declaration reads: one of its nodes holds a fact only a question gives, a use of one
// counts only with it, or one is a test whose every target an answer could bring to life.
func (r *Result) couldChange(n int) bool {
	if r.undecided == nil {
		r.undecided = r.perDeclaration(r.unsettled())
	}
	return r.undecided[n]
}

// unsettled is every node an answer itself touches, as couldChange states.
func (r *Result) unsettled() []bool {
	touched := make([]bool, r.n())
	for i, t := range r.tier {
		touched[i/nfacts] = touched[i/nfacts] || t == tierQuestion
	}
	for src := range r.n() {
		for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
			if to := r.csrTo[i]; !touched[to] {
				touched[to] = r.fired(src, i, tierQuestion) && !r.fired(src, i, tierExemption)
			}
		}
	}
	for i := range r.c.cands {
		if k := &r.c.cands[i]; r.c.str[k.code].Value == testOfDeadCode && !touched[k.node] {
			touched[k.node] = r.targetsDead(k, tierExemption) && !r.targetsDead(k, tierQuestion)
		}
	}
	return touched
}

// Unread reports whether a question over its language's target or the run
// is asked at a file of path: the front end could not read that file, so a
// record naming a declaration there that the graph lacks is dormant.
func (r *Result) Unread(path string) bool {
	c := r.c
	for i := range c.questions {
		q := &c.questions[i]
		if (q.scope == graph.ScopeTarget || q.scope == graph.ScopeRun) && q.path >= 0 && c.str[q.path].Value == path {
			return true
		}
	}
	return false
}

// PartRef is the ref a candidate's finding is reported under where that is
// not its node's own: a part's, the enclosing declaration's of a
// declaration a function body makes, or the asserted interface's of a
// satisfaction assertion. It is empty for any other candidate.
func (r *Result) PartRef(candidate int) string {
	return r.detail(&r.c.cands[candidate], detailRef)
}

// Clone is an unsolved copy of the core, which a baseline write solves once
// per round with that round's rows.
func (c *Core) Clone() *Core {
	if c.solved {
		panic("core: Clone after Solve")
	}
	out := *c
	out.strs, out.rootsCap = maps.Clone(c.strs), maps.Clone(c.rootsCap)
	out.str, out.frags, out.nodes, out.caps, out.deps, out.spans = slices.Clone(c.str), cloneFrags(c.frags), slices.Clone(c.nodes), slices.Clone(c.caps), slices.Clone(c.deps), slices.Clone(c.spans)
	out.ends, out.edges, out.roots, out.cands = slices.Clone(c.ends), slices.Clone(c.edges), slices.Clone(c.roots), slices.Clone(c.cands)
	for i := range out.edges {
		out.edges[i].with = slices.Clone(c.edges[i].with)
	}
	out.details, out.conds, out.questions, out.unread = slices.Clone(c.details), slices.Clone(c.conds), slices.Clone(c.questions), slices.Clone(c.unread)
	out.marks, out.notes, out.ints, out.coverage = slices.Clone(c.marks), slices.Clone(c.notes), slices.Clone(c.ints), slices.Clone(c.coverage)
	out.entries, out.userRoots, out.records = slices.Clone(c.entries), slices.Clone(c.userRoots), slices.Clone(c.records)
	return &out
}

func cloneFrags(fs []frag) []frag {
	out := slices.Clone(fs)
	for i := range out {
		out[i].configs = slices.Clone(fs[i].configs)
	}
	return out
}
