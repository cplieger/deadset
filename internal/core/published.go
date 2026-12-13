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

// Language is the language of node n's fragment.
func (r *Result) Language(n int) string {
	return r.c.str[r.c.frags[r.c.nodes[n].frag].language].Value
}

// Configurations is every configuration a fragment holding a node that
// carries node n's ref was read in, each once, sorted.
func (r *Result) Configurations(n int) []string {
	var out []string
	for _, m := range r.refIndex[r.refOf[n]] {
		for _, cfg := range r.c.frags[r.c.nodes[m].frag].configs {
			out = append(out, r.c.str[cfg].Value)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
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
