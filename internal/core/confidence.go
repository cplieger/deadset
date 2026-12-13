package core

import (
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// rank orders the classes, the most certain highest; a class the vocabulary
// does not hold ranks as possible.
func rank(c vocab.Class) int {
	switch c {
	case vocab.Certain:
		return 2
	case vocab.Probable:
		return 1
	default:
		return 0
	}
}

// lower is the less certain of c and other.
func lower(c, other vocab.Class) vocab.Class {
	if rank(other) < rank(c) {
		return other
	}
	return c
}

// RootsCap sets confidence.25's cap for language: a finding about a
// declaration only dead code references is probable at most unless complete,
// and complete lifts no cap from a node a computed-load note's configuration
// compiles.
func (c *Core) RootsCap(language string, complete bool) {
	if c.rootsCap == nil {
		c.rootsCap = map[int]bool{}
	}
	c.rootsCap[c.intern(graph.Text(language))] = complete
}

// confidence gives every published finding its class, confidence, component
// and deletability, each step only lowering, in confidence.30's order.
func (r *Result) confidence(out []Finding) {
	sg := r.deletionSubgraph(out)
	comps, of := r.componentsOf(sg)
	ceiling, ceilingOf := r.componentsOf(r.ceilingSubgraph(sg))
	own := r.testUsed(sg)
	g3 := r.exposure()
	hasIn := r.referenced()
	shared := make([]vocab.Class, len(out))
	for i := range out {
		f, k := &out[i], &r.c.cands[i]
		f.Component = -1
		if !f.Published {
			continue
		}
		f.Class = r.classOf(k, g3)
		f.Confidence = lower(f.Class, maxClass(f.Code))
		f.Confidence = r.capRoots(k, f.Confidence, hasIn)
		shared[i] = f.Confidence
		if k.part != nil {
			continue
		}
		if own[k.node] || (f.Code == string(vocab.TestOfDeadCode) && r.testsOwn(k, own)) {
			if f.Code != string(vocab.TestOfDeadCode) {
				f.Class = vocab.Possible
			}
			f.Confidence = vocab.Possible
		}
		f.Component = of[k.node]
		if f.Component >= 0 {
			cp := &comps[f.Component]
			f.Root = slices.Contains(cp.Roots, k.node)
			f.Deletable = cp.Deletable && !cp.Held && r.c.nodes[k.node].flags&flagGenerated == 0
		}
	}
	r.capComponents(out, shared, comps, of)
	r.capComponents(out, shared, ceiling, ceilingOf)
	keepShared(out, shared)
}

// keepShared records on each finding the confidence its component's other
// members read.
func keepShared(out []Finding, shared []vocab.Class) {
	for i := range out {
		out[i].Shared = shared[i]
	}
}

// deletionSubgraph is every node no production fact holds in the marked
// view, which the published findings are read in: dead, or production code
// only tests use. A node a mark holds is kept, and holds what depends on it. A test node joins only as
// an admitted test of dead code (a published DS1103) or when it holds no
// fact at all.
func (r *Result) deletionSubgraph(out []Finding) subgraph {
	n := r.n()
	sg := subgraph{in: make([]bool, n), admitted: make([]bool, n)}
	for i := range out {
		if out[i].Published && out[i].Code == string(vocab.TestOfDeadCode) {
			sg.admitted[r.c.cands[i].node] = true
		}
	}
	for i := range n {
		if r.productionLive(i) {
			continue
		}
		sg.in[i] = (!r.Test(i) || sg.admitted[i] || !r.live(i, tierMark))
	}
	return sg
}

// productionLive reports whether node n holds a fact other than test and
// whole, which says how test code reads it, in the marked view.
func (r *Result) productionLive(n int) bool { return r.production(n, tierMark) }

// ceilingSubgraph adds to sg every production node that holds facts but none
// at tier caller: an exemption splits no ceiling component.
func (r *Result) ceilingSubgraph(sg subgraph) subgraph {
	in := make([]bool, r.n())
	for i := range in {
		in[i] = sg.in[i] || (!r.Test(i) && r.live(i, tierMark) && !r.live(i, tierCaller))
	}
	return subgraph{in: in, admitted: sg.admitted}
}

// testsOwn reports whether a DS1103 candidate's test tests a node of own:
// a test of production code only tests use is no surer than that code.
func (r *Result) testsOwn(k *cand, own []bool) bool {
	c := r.c
	for _, d := range c.details[k.detailAt : k.detailAt+k.detailN] {
		if c.str[d.key].Value == detailTarget && slices.ContainsFunc(r.refIndex[d.value], func(n int) bool { return own[n] }) {
			return true
		}
	}
	return false
}

// testUsed is confidence.20 and .21's set: each production node only tests
// use, and each node of the subgraph one reaches.
func (r *Result) testUsed(sg subgraph) []bool {
	own := make([]bool, r.n())
	var queue []int
	for i := range r.n() {
		if sg.in[i] && !r.Test(i) && r.tier[i*nfacts+factTest] <= tierExemption {
			own[i] = true
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		for _, t := range r.csrTo[r.csrOff[i]:r.csrOff[i+1]] {
			if sg.in[t] && !r.Test(t) && !own[t] {
				own[t] = true
				queue = append(queue, t)
			}
		}
	}
	return own
}

// exposure is G3's class of each language's exposed surface: certain when
// every declared consumer was read, probable when one was not, possible when
// the plan declares none.
func (r *Result) exposure() map[int]vocab.Class {
	out := map[int]vocab.Class{}
	for _, rd := range r.readings() {
		if !rd.consumer {
			continue
		}
		if _, ok := out[rd.language]; !ok {
			out[rd.language] = vocab.Certain
		}
		if rd.state != graph.StateLoaded && rd.state != graph.StateEmpty {
			out[rd.language] = vocab.Probable
		}
	}
	return out
}

// classOf is a candidate's reachability class: certain for a part, else G3's
// class on the exposed surface, lowered by every cap any node carrying the
// ref holds or a binds endpoint sets on it, and to possible inside an unread
// scope.
func (r *Result) classOf(k *cand, g3 map[int]vocab.Class) vocab.Class {
	c := r.c
	if k.part != nil {
		// A part's own rule may lower it (graph.md's detail class).
		if class := vocab.Class(r.detail(k, "class")); rank(class) < rank(vocab.Certain) && class != "" {
			return class
		}
		return vocab.Certain
	}
	class := vocab.Certain
	if r.exposedRef(k.node) {
		class = vocab.Possible
		if g, ok := g3[c.frags[c.nodes[k.node].frag].language]; ok {
			class = g
		}
	}
	for _, m := range r.refIndex[r.refOf[k.node]] {
		nd := &c.nodes[m]
		for _, cp := range c.caps[nd.capAt : nd.capAt+nd.capN] {
			class = lower(class, vocab.Class(c.str[cp.class].Value))
		}
	}
	for _, m := range r.refIndex[r.refOf[k.node]] {
		for _, cp := range r.boundCaps(m) {
			class = lower(class, cp)
		}
	}
	if r.unreadCovers(k.node) {
		class = vocab.Possible
	}
	return class
}

// unreadCovers reports whether an unread entry's scope holds node n.
func (r *Result) unreadCovers(n int) bool {
	c := r.c
	g := &c.frags[c.nodes[n].frag]
	for _, u := range c.unread {
		f := &c.frags[u.frag]
		switch {
		case u.scope == graph.ScopeRun,
			u.scope == graph.ScopeTarget && f.language == g.language,
			u.scope == graph.ScopePackage && f.language == g.language && f.pkg == g.pkg:
			return true
		}
	}
	return false
}

// maxClass is the kind's max_class; a code the vocabulary does not hold is
// possible at most.
func maxClass(code string) vocab.Class {
	if k, ok := vocab.KindOf(vocab.Code(code)); ok {
		return k.MaxClass
	}
	return vocab.Possible
}

// referenced is, per node, whether a front-end edge with a use points at
// it: a requirement a container or a file states is no reference.
func (r *Result) referenced() []bool {
	out := make([]bool, r.n())
	for i, t := range r.csrTo {
		if e := &r.c.edges[r.csrAttr[i]]; !e.synthetic && e.use != "" {
			out[t] = true
		}
	}
	return out
}

// capRoots is confidence.25: a dead declaration some dead code references, in
// a language whose roots the analysis cannot see, is probable at most unless
// its roots are complete and no computed load is compiled with it.
func (r *Result) capRoots(k *cand, conf vocab.Class, hasIn []bool) vocab.Class {
	c := r.c
	complete, capped := c.rootsCap[c.frags[c.nodes[k.node].frag].language]
	if !capped || k.part != nil || !hasIn[k.node] || !r.condHas(k, graph.OpDead) {
		return conf
	}
	if complete && !r.computedLoad(c.nodes[k.node].frag) {
		return conf
	}
	return lower(conf, vocab.Probable)
}

// condHas reports whether candidate k's condition names op.
func (r *Result) condHas(k *cand, op graph.Op) bool {
	for _, p := range r.c.conds[k.condAt : k.condAt+k.condN] {
		if p.Op == op {
			return true
		}
	}
	return false
}

// computedLoad reports whether fragment fi shares a configuration with a
// fragment of its language carrying a computed-load note.
func (r *Result) computedLoad(fi int) bool {
	c := r.c
	f := &c.frags[fi]
	for _, nt := range c.notes {
		g := &c.frags[nt.frag]
		if c.str[nt.code].Value != "computed-load" || g.language != f.language {
			continue
		}
		for _, cfg := range g.configs {
			if slices.Contains(f.configs, cfg) {
				return true
			}
		}
	}
	return false
}

// capComponents is the component cap: every finding about a member of a
// component is capped by the lowest shared confidence among the findings
// about its root members, and a held component by each component beneath it
// as well. A test-only finding's own possible is not shared, so it travels to
// no other member.
func (r *Result) capComponents(out []Finding, shared []vocab.Class, comps []Component, of []int) {
	floor, seen := r.floors(out, shared, comps, of)
	for i := range out {
		k := &r.c.cands[i]
		if !out[i].Published || k.part != nil || of[k.node] < 0 || !seen[of[k.node]] {
			continue
		}
		out[i].Confidence = lower(out[i].Confidence, floor[of[k.node]])
		shared[i] = lower(shared[i], floor[of[k.node]])
	}
}

// floors is each component's lowest shared confidence among the findings
// about its root members, lowered for a held component to each floor beneath
// it until none moves; seen is false for a component no root finding names.
func (r *Result) floors(out []Finding, shared []vocab.Class, comps []Component, of []int) (floor []vocab.Class, seen []bool) {
	floor, seen = make([]vocab.Class, len(comps)), make([]bool, len(comps))
	for i := range out {
		k := &r.c.cands[i]
		if !out[i].Published || k.part != nil || of[k.node] < 0 || !slices.Contains(comps[of[k.node]].Roots, k.node) {
			continue
		}
		if at := of[k.node]; !seen[at] || rank(shared[i]) < rank(floor[at]) {
			floor[at], seen[at] = shared[i], true
		}
	}
	for lowerHeld(floor, seen, comps) {
	}
	return floor, seen
}

// lowerHeld lowers each held component's floor to each floor beneath it, and
// reports whether one moved.
func lowerHeld(floor []vocab.Class, seen []bool, comps []Component) bool {
	changed := false
	for at := range comps {
		for _, under := range comps[at].Beneath {
			if seen[under] && seen[at] && rank(floor[under]) < rank(floor[at]) {
				floor[at], changed = floor[under], true
			}
		}
	}
	return changed
}
