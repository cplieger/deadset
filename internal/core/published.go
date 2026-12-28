package core

import "slices"

// Span is one source range of a node: its path, first and last line, and
// first column.
type Span struct {
	Path          string
	Line, EndLine uint32
	Column        uint32
}

// Spans is every source range node n declares, in the order its front end
// sent them; a synthetic node has none.
func (r *Result) Spans(n int) []Span {
	if n >= r.nreal {
		return nil
	}
	nd := &r.c.nodes[n]
	out := make([]Span, 0, nd.spanN)
	for _, s := range r.c.spans[nd.spanAt : nd.spanAt+nd.spanN] {
		out = append(out, Span{Path: r.c.str[s.path].Value, Line: s.line, EndLine: s.endLine, Column: s.column})
	}
	return out
}

// Kind is the kind node n's front end declared it with, or empty for a
// synthetic node.
func (r *Result) Kind(n int) string {
	if n >= r.nreal {
		return ""
	}
	return r.c.str[r.c.nodes[n].kind].Value
}

// Language is the language of node n's fragment.
func (r *Result) Language(n int) string {
	return r.c.str[r.c.frags[r.c.nodes[n].frag].language].Value
}

// Configurations is every configuration a fragment holding a node that
// carries node n's ref at node n's site was read in, each once, sorted: a
// declaration another platform's file declares under the same ref is
// another declaration.
func (r *Result) Configurations(n int) []string {
	var out []string
	for _, m := range r.refIndex[r.refOf[n]] {
		if !r.sameSite(n, m) {
			continue
		}
		for _, cfg := range r.c.frags[r.c.nodes[m].frag].configs {
			out = append(out, r.c.str[cfg].Value)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// FileRef is the ref of the file node whose span is path, or empty: what a
// record that names no symbol is about.
func (r *Result) FileRef(path string) string {
	c := r.c
	for n := range r.nreal {
		nd := &c.nodes[n]
		if nd.spanN > 0 && c.str[nd.kind].Value == "file" && c.str[c.spans[nd.spanAt].path].Value == path {
			return r.Ref(n).Value
		}
	}
	return ""
}

// sameSite reports whether nodes n and m start at one place, or either has
// no span.
func (r *Result) sameSite(n, m int) bool {
	a, b := &r.c.nodes[n], &r.c.nodes[m]
	if a.spanN == 0 || b.spanN == 0 {
		return true
	}
	x, y := r.c.spans[a.spanAt], r.c.spans[b.spanAt]
	return x.path == y.path && x.line == y.line
}

// Components is the deletion components found's published findings name,
// by the index each finding's Component holds; found is what [Result.Findings]
// returned.
func (r *Result) Components(found []Finding) []Component {
	comps, _ := r.componentsOf(r.deletionSubgraph(found))
	return comps
}

// Generated reports whether node n is generated code.
func (r *Result) Generated(n int) bool {
	return n < r.nreal && r.c.nodes[n].flags&flagGenerated != 0
}
