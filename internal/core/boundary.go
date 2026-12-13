package core

import (
	"maps"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// boundaries is the run's boundary identities: one synthetic node per
// declared proto identity and per edge identifier, and the nodes each
// endpoint stands for. contract/grammar/boundary.md states the rules.
type boundaries struct {
	nodes    map[int][]int
	bound    map[int]bool
	caps     map[int][]int
	nodeCaps map[int][]int
	declTo   map[int][]int
	provTo   map[int][]int
	declared map[int]int
	edgeIDs  map[int]int
	byName   map[[2]int][]int
	unbound  []int
}

// identityKey is a proto identity's namespace and name.
func identityKey(ep *endpoint) [2]int { return [2]int{ep.namespace, ep.name} }

// sameSchemaFile reports whether two schema files match: equal, or one is the
// other preceded by whole path segments.
func sameSchemaFile(a, b string) bool {
	return a == b || strings.HasSuffix(a, "/"+b) || strings.HasSuffix(b, "/"+a)
}

// coversScope reports whether a fallback of scope covers a proto namespace:
// types covers every namespace but service and rpc.
func coversScope(scope, namespace string) bool {
	return scope == "all" || (scope == "types" && namespace != "service" && namespace != "rpc")
}

// linkBoundaries makes one node per identity and resolves every boundary
// endpoint: a declares endpoint to its identity, any other proto endpoint to
// every declared identity it matches (ambiguity widens), and an edge
// endpoint to its identifier's node. A binds or uses endpoint fires only on
// the binding facts, and a registers endpoint fires on none.
func (r *Result) linkBoundaries() {
	c := r.c
	r.boundary = &boundaries{
		nodes: map[int][]int{}, bound: map[int]bool{}, caps: map[int][]int{}, nodeCaps: map[int][]int{},
		declTo: map[int][]int{}, provTo: map[int][]int{}, declared: map[int]int{}, edgeIDs: map[int]int{}, byName: map[[2]int][]int{},
	}
	r.declareIdentities()
	r.resolveEndpoints()
	for i := range c.edges {
		if e := &c.edges[i]; !e.synthetic {
			r.noteTargets(e)
			r.fireOn(e)
		}
	}
}

// declareIdentities makes one node per distinct declared proto identity.
func (r *Result) declareIdentities() {
	c, b := r.c, r.boundary
	proto := c.lookup(graph.Text("proto"))
	byFull := map[[3]int]int{}
	for i := range c.ends {
		ep := &c.ends[i]
		if !ep.boundary || ep.protocol != proto || ep.role != graph.RoleDeclares {
			continue
		}
		k := [3]int{ep.namespace, ep.name, ep.file}
		n, ok := byFull[k]
		if !ok {
			n = r.node(ep.name)
			byFull[k] = n
			b.declared[n] = i
			b.byName[identityKey(ep)] = append(b.byName[identityKey(ep)], n)
		}
		b.nodes[i] = []int{n}
	}
}

// resolveEndpoints resolves every other boundary endpoint: an edge endpoint
// to its identifier's node, and a proto one to every identity it matches.
func (r *Result) resolveEndpoints() {
	c, b := r.c, r.boundary
	edge := c.lookup(graph.Text("edge"))
	for i := range c.ends {
		ep := &c.ends[i]
		switch {
		case !ep.boundary:
		case ep.protocol == edge:
			n, ok := b.edgeIDs[ep.namespace]
			if !ok {
				n = r.node(ep.namespace)
				b.edgeIDs[ep.namespace] = n
			}
			b.nodes[i] = []int{n}
		case ep.role != graph.RoleDeclares && ep.role != graph.RoleFallback:
			b.nodes[i] = r.matching(ep)
			r.noteBinding(i, b.nodes[i])
		}
	}
}

// fireOn limits what an edge into a boundary fires on: a binds or uses
// endpoint the binding facts, a registers endpoint none.
func (r *Result) fireOn(e *edge) {
	if e.to >= 0 {
		return
	}
	switch ep := &r.c.ends[-e.to-1]; {
	case !ep.boundary:
	case ep.role == graph.RoleBinds || ep.role == graph.RoleUses:
		e.fires = bindingFacts
	case ep.role == graph.RoleRegisters:
		e.fires = 0
	}
}

// noteTargets records, for an edge from a boundary endpoint to a node, the
// node each declared identity gives facts to through declares (with the
// binds caps) and through provides.
func (r *Result) noteTargets(e *edge) {
	b := r.boundary
	if e.from >= 0 || e.to < 0 {
		return
	}
	i := -e.from - 1
	switch ep := &r.c.ends[i]; {
	case r.isDeclares(i):
		n := b.nodes[i][0]
		b.declTo[n] = append(b.declTo[n], e.to)
		b.nodeCaps[e.to] = append(b.nodeCaps[e.to], b.caps[n]...)
	case ep.boundary && ep.role == graph.RoleProvides:
		for _, n := range b.nodes[i] {
			b.provTo[n] = append(b.provTo[n], e.to)
		}
	}
}

// eligible gives the implementers of each declared RPC the dials withhold,
// and the declaration of each RPC whose implementer they withhold.
func (b *boundaries) eligible(r *Result, withheld func([]int) bool, give func([]int, int, int)) {
	reason := r.c.intern(graph.Text("withheld-endpoint"))
	for n, i := range b.declared {
		if withheld(b.declTo[n]) {
			give(b.provTo[n], reason, i)
		}
		for _, m := range b.provTo[n] {
			if withheld([]int{m}) {
				give(b.declTo[n], reason, i)
			}
		}
	}
}

// matching is every declared identity a proto endpoint matches: equal
// namespace and name, and schema files equal or matching by whole segments.
func (r *Result) matching(ep *endpoint) []int {
	c := r.c
	var out []int
	for _, n := range r.boundary.byName[identityKey(ep)] {
		d := &c.ends[r.boundary.declared[n]]
		if sameSchemaFile(c.str[d.file].Value, c.str[ep.file].Value) {
			out = append(out, n)
		}
	}
	return out
}

// noteBinding records that endpoint i binds each identity it matched, with
// its cap, and keeps an unmatched provides endpoint for its hold.
func (r *Result) noteBinding(i int, ids []int) {
	b, ep := r.boundary, &r.c.ends[i]
	switch {
	case ep.role == graph.RoleProvides && len(ids) == 0:
		b.unbound = append(b.unbound, i)
	case ep.role == graph.RoleBinds:
		for _, n := range ids {
			b.bound[n] = true
			if ep.cap >= 0 {
				b.caps[n] = append(b.caps[n], ep.cap)
			}
		}
	}
}

// nodesOf is the nodes boundary endpoint i stands for.
func (b *boundaries) nodesOf(i int) []int { return b.nodes[i] }

// seed adds the boundary holds: an identity no binds endpoint and no
// fallback covers (unbound-boundary, which holds its implementers too), each
// declaration a fallback covers (binding-fallback), and each method whose
// provides endpoint matched no declared RPC (unbound-boundary).
func (b *boundaries) seed(r *Result) {
	c := r.c
	unbound, fallback := c.intern(graph.Text("unbound-boundary")), c.intern(graph.Text("binding-fallback"))
	covered := r.fallbackCovered()
	for n, i := range b.declared {
		if !b.bound[n] && !covered[n] {
			// No analyzed language binds it: a gap, so a record on it is dormant.
			r.addSeed(n, 1<<factUsed|1<<factHeld, tierExemption, unbound, seedBoundary, i)
		}
	}
	r.fallbackSeeds(covered, fallback)
	for _, i := range b.unbound {
		for j := range c.edges {
			e := &c.edges[j]
			if !e.synthetic && e.from == -i-1 && e.to >= 0 {
				r.addSeed(e.to, 1<<factUsed, tierExemption, unbound, seedBoundary, i)
			}
		}
	}
}

// fallbackSeeds roots the local end of each declares edge of a covered
// identity.
func (r *Result) fallbackSeeds(covered map[int]bool, reason int) {
	b := r.boundary
	for i := range r.c.edges {
		e := &r.c.edges[i]
		switch {
		case e.synthetic:
		case e.from < 0 && e.to >= 0 && b.isCovered(r, -e.from-1, covered):
			r.addSeed(e.to, 1<<factUsed, tierExemption, reason, seedBoundary, i)
		case e.to < 0 && e.from >= 0 && b.isCovered(r, -e.to-1, covered):
			r.addSeed(e.from, 1<<factUsed, tierExemption, reason, seedBoundary, i)
		}
	}
}

// isDeclares reports whether endpoint i is a proto declares endpoint.
func (r *Result) isDeclares(i int) bool {
	ep := &r.c.ends[i]
	return ep.boundary && ep.role == graph.RoleDeclares && len(r.boundary.nodes[i]) == 1
}

// isCovered reports whether endpoint i declares an identity a fallback
// covers.
func (b *boundaries) isCovered(r *Result, i int, covered map[int]bool) bool {
	return r.isDeclares(i) && covered[b.nodes[i][0]]
}

// fallbackCovered is every declared identity a fallback endpoint covers: its
// schema file matches by whole segments and its scope covers the namespace.
func (r *Result) fallbackCovered() map[int]bool {
	c := r.c
	out := map[int]bool{}
	for i := range c.ends {
		fb := &c.ends[i]
		if !fb.boundary || fb.role != graph.RoleFallback {
			continue
		}
		for n, d := range r.boundary.declared {
			ep := &c.ends[d]
			if sameSchemaFile(c.str[ep.file].Value, c.str[fb.file].Value) && coversScope(c.str[fb.scope].Value, c.str[ep.namespace].Value) {
				out[n] = true
			}
		}
	}
	return out
}

// boundCaps is the caps binds endpoints set on node n through the declared
// identity that gives it facts.
func (r *Result) boundCaps(n int) []vocab.Class {
	out := make([]vocab.Class, 0, len(r.boundary.nodeCaps[n]))
	for _, cp := range r.boundary.nodeCaps[n] {
		out = append(out, vocab.Class(r.c.str[cp].Value))
	}
	return out
}

// UnboundSchemaFiles is the path of every schema file one of whose
// declarations no binds endpoint and no fallback covers, unbound-boundary
// holding it, and whose own caps leave it at the publication minimum: one a
// language left out may generate code for is possible and names no file
// below that minimum. A declaration a question or a lost reading holds is
// live whatever binds it, so it names no file. Sorted, each once.
func (r *Result) UnboundSchemaFiles() []string {
	b := r.boundary
	if b == nil {
		return nil
	}
	covered, asked := r.fallbackCovered(), r.askedNodes()
	files := map[string]bool{}
	for n := range b.declared {
		if b.bound[n] || covered[n] {
			continue
		}
		for _, to := range b.declTo[n] {
			if asked[to] || rank(r.ownClass(to)) < rank(r.c.minimum) {
				continue
			}
			for _, s := range r.Spans(to) {
				files[s.Path] = true
			}
		}
	}
	out := slices.Collect(maps.Keys(files))
	slices.Sort(out)
	return out
}

// askedNodes is every node a question or a lost reading holds.
func (r *Result) askedNodes() map[int]bool {
	out := map[int]bool{}
	for _, sd := range r.seeds {
		if sd.kind == seedQuestion || sd.kind == seedLostReading {
			out[sd.node] = true
		}
	}
	return out
}

// ownClass is the lowest class node n's own caps state.
func (r *Result) ownClass(n int) vocab.Class {
	c := r.c
	class := vocab.Certain
	nd := &c.nodes[n]
	for _, cp := range c.caps[nd.capAt : nd.capAt+nd.capN] {
		class = lower(class, vocab.Class(c.str[cp.class].Value))
	}
	return class
}
