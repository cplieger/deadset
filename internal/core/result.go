package core

import (
	"cmp"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// live reports whether node n holds a fact at tier limit or stronger:
// tierQuestion is the unmarked view, tierMark the marked one.
func (r *Result) live(n int, limit uint8) bool {
	for f := range nfacts {
		if r.tier[n*nfacts+f] <= limit {
			return true
		}
	}
	return false
}

// fate is the node whose liveness is n's ref's: its ref node, or n itself
// when no other node carries the ref.
func (r *Result) fate(n int) int {
	if n < r.nreal && r.refNode[n] >= 0 {
		return r.refNode[n]
	}
	return n
}

// dead reports whether n's public ref is dead in the view.
func (r *Result) dead(n int, limit uint8) bool { return !r.live(r.fate(n), limit) }

// production reports whether n holds, in the view, a fact other than test
// and test-whole, which say only how test code reads it.
func (r *Result) production(n int, limit uint8) bool {
	for f := range nfacts {
		if f != factTest && f != factTestWhole && r.tier[n*nfacts+f] <= limit {
			return true
		}
	}
	return false
}

// testOnly reports whether n holds test and no other fact in the view but
// test-whole, which says how test code reads it.
func (r *Result) testOnly(n int, limit uint8) bool {
	if r.tier[n*nfacts+factTest] > limit {
		return false
	}
	for f := range nfacts {
		if f != factTest && f != factTestWhole && r.tier[n*nfacts+f] <= limit {
			return false
		}
	}
	return true
}

// Ref is the public ref node n carries.
func (r *Result) Ref(n int) graph.Str { return r.c.str[r.refOf[n]] }

// Nodes is every declared node carrying ref, in id order.
func (r *Result) Nodes(ref graph.Str) []int {
	i := r.c.lookup(ref)
	if i < 0 {
		return nil
	}
	return r.refIndex[i]
}

// Refs is every public ref a declared node carries, sorted.
func (r *Result) Refs() []graph.Str {
	out := make([]graph.Str, 0, len(r.refIndex))
	for ref := range r.refIndex {
		out = append(out, r.c.str[ref])
	}
	slices.SortFunc(out, func(a, b graph.Str) int {
		switch {
		case a.Less(b):
			return -1
		case b.Less(a):
			return 1
		}
		return 0
	})
	return out
}

// Live reports whether ref is live in the unmarked view: some node carrying
// it holds a fact at tier question or stronger. A ref no node carries is
// not live.
func (r *Result) Live(ref graph.Str) bool {
	return slices.ContainsFunc(r.Nodes(ref), func(n int) bool { return !r.dead(n, tierQuestion) })
}

// InUse reports whether ref is live in the unmarked view, or is published API that code
// outside the run may use.
func (r *Result) InUse(ref graph.Str) bool {
	return slices.ContainsFunc(r.Nodes(ref), func(n int) bool { return r.exposed[n] || !r.dead(n, tierQuestion) })
}

// Holding is one fact a node holds, at its tier.
type Holding struct {
	Fact graph.Fact
	Tier graph.Tier
}

// Holds is every fact node n holds, in graph.md's fact order.
func (r *Result) Holds(n int) []Holding {
	var out []Holding
	for f := range nfacts {
		if t := r.tier[n*nfacts+f]; t != none {
			out = append(out, Holding{Fact: facts[f], Tier: tiers[t]})
		}
	}
	return out
}

// Kept is one reason node Node is live without a reference: a root at tier caller, an
// exemption at tier exemption, a question at tier question, a record at tier mark.
type Kept struct {
	Reason string
	Tier   graph.Tier
	Node   int
}

// Kept is every reason that keeps a declaration by itself, a published API's among
// them, the strongest tier first and then in id order, whether or not a reference keeps
// the declaration too.
func (r *Result) Kept() []Kept {
	c := r.c
	var out []Kept
	add := func(n, reason int, tier uint8) {
		if n < r.nreal {
			out = append(out, Kept{Reason: c.str[reason].Value, Tier: tiers[tier], Node: n})
		}
	}
	for _, rt := range c.roots {
		add(rt.node, rt.reason, rt.tier)
	}
	for i := range r.seeds {
		if s := &r.seeds[i]; s.kind != seedRoot {
			add(s.node, s.reason, s.tier)
		}
	}
	slices.SortStableFunc(out, func(a, b Kept) int {
		return cmp.Or(cmp.Compare(tierOf(a.Tier), tierOf(b.Tier)), cmp.Compare(a.Node, b.Node), strings.Compare(a.Reason, b.Reason))
	})
	return slices.Compact(out)
}

// Step is one link of an explanation: the seed that starts it, or the edge
// from From that gave the fact, with its role where the core made it.
type Step struct {
	Fact   graph.Fact
	Tier   graph.Tier
	Reason string
	Role   graph.Role
	Seed   bool
	From   int
}

// Explain is the path that gives node n its strongest fact, from the node
// back to its seed: each step's fact, tier and reason. A fact production code
// gives in the unmarked view comes before one of test code, which keeps nothing
// from a finding. It is empty for a node that holds no fact.
func (r *Result) Explain(n int) []Step {
	best := r.strongest(n)
	if best < 0 {
		return nil
	}
	var steps []Step
	x := n*nfacts + best
	for range len(r.tier) {
		p := r.pred[x]
		st := Step{Fact: facts[x%nfacts], Tier: tiers[r.tier[x]]}
		if p < len(r.seeds) {
			s := &r.seeds[p]
			if s.via >= 0 {
				e := &r.c.edges[r.csrAttr[s.via]]
				from := r.c.roots[s.index].node
				steps = append(steps, Step{Fact: st.Fact, Tier: st.Tier, Reason: r.c.str[e.reason].Value, Role: e.role, From: from})
				st.Tier = tiers[r.c.roots[s.index].tier]
			}
			st.Seed, st.Reason, st.From = true, r.c.str[s.reason].Value, -1
			if s.kind == seedEdgeSide {
				st.Role = graph.RoleEdgeSide
			}
			return append(steps, st)
		}
		i := p - len(r.seeds)
		src := r.sourceOf(i)
		e := &r.c.edges[r.csrAttr[i]]
		st.Reason, st.Role, st.From = r.c.str[e.reason].Value, e.role, src
		steps = append(steps, st)
		x = r.predItem[x]
	}
	return steps
}

// strongest is the fact node n holds at the strongest tier, one of production
// code's in the unmarked view before a test's, or -1 where it holds none.
func (r *Result) strongest(n int) int {
	best, bt := -1, none
	production := r.production(n, tierQuestion)
	for f := range nfacts {
		if production && (f == factTest || f == factTestWhole) {
			continue
		}
		if t := r.tier[n*nfacts+f]; t < bt {
			best, bt = f, t
		}
	}
	return best
}

// Retainers is the reason of every seed of node n, of every adjacency entry
// into n that fired in the unmarked view, and of every mark binding one of
// n's candidates, sorted and unique: what holds n back, by the exemption,
// convention or reference row that wrote each.
func (r *Result) Retainers(n int) []string {
	var out []string
	for i := range r.seeds {
		if s := &r.seeds[i]; s.node == n {
			out = append(out, r.c.str[s.reason].Value)
		}
	}
	for k, to := range r.csrTo {
		if to == n {
			if src := r.sourceOf(k); r.fired(src, k, tierQuestion) {
				out = append(out, r.c.str[r.c.edges[r.csrAttr[k]].reason].Value)
			}
		}
	}
	for i := range r.c.marks {
		m := &r.c.marks[i]
		if slices.ContainsFunc(r.c.ints[m.candsAt:m.candsAt+m.candsN], func(k int) bool { return r.c.cands[k].node == n }) ||
			slices.Contains(r.c.ints[m.nodesAt:m.nodesAt+m.nodesN], n) {
			out = append(out, r.c.str[m.reason].Value)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
