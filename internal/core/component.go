package core

import (
	"cmp"
	"slices"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// outside is the subgraph position of a node left out of it.
const outside = -1

// unvisited is the index of a node the component walk has not reached.
const unvisited = -1

// Component is one deletion component: its root members and every dead node
// that falls with them, which is what one deletion removes. A root cycle is
// one no dead node outside it references; a node two root cycles both reach
// is dead only through both, so a component holds every root cycle such a
// node links and every node they reach.
type Component struct {
	// Members are the component's declared nodes, in id order.
	Members []int
	// Roots are the members of its root cycles whose owner is not in the
	// subgraph: the nodes a deletion starts at.
	Roots []int
	// Beneath are the components one of whose unheld nodes references a member
	// of this held one, which is dead only as surely as they are.
	Beneath []int
	// Held reports a component no mechanical edit deletes (heldSet).
	Held bool
	// Deletable is false when a member carries a hazard, or a together edge
	// links a member to a node outside the subgraph.
	Deletable bool
}

// subgraph is the input of one componentsOf run: which nodes it holds, and
// which of them are admitted tests of dead code.
type subgraph struct {
	in, admitted []bool
}

// componentsOf groups the subgraph's nodes into components ordered by their
// first root cycle, and returns each node's component (-1 outside). A held and
// an unheld node share no component, and an unheld dead node shares one with
// each of its dead dependents, a joint that decides no root.
func (r *Result) componentsOf(sg subgraph) (comps []Component, of []int) {
	of = make([]int, r.n())
	for i := range of {
		of[i] = -1
	}
	at, adj, place := r.deadSubgraph(sg)
	if len(at) == 0 {
		return nil, of
	}
	held := r.heldSet(place)
	full := adj
	adj = withinHeld(adj, at, held)
	joints := r.joints(at, place, held)
	cycleOf, cycles := connected(adj)
	edges, into := condense(adj, cycleOf, len(cycles))
	clusterOf, count := clusters(adj, joints, cycleOf, order(edges, cycles), len(cycles))
	comps = make([]Component, count)
	for i := range comps {
		comps[i].Deletable = true
	}
	for position, i := range at {
		k := clusterOf[cycleOf[position]]
		of[i] = k
		r.addMember(&comps[k], i, into[cycleOf[position]] == 0, place, held[i])
	}
	for _, p := range r.together {
		switch a, b := place[p[0]], place[p[1]]; {
		case a != outside && b == outside:
			comps[of[p[0]]].Deletable = false
		case a == outside && b != outside:
			comps[of[p[1]]].Deletable = false
		}
	}
	beneath(comps, full, at, held, func(position int) int { return clusterOf[cycleOf[position]] })
	return comps, of
}

// addMember adds node i to comp: a root when its cycle is a root cycle and
// its owner is not in the subgraph. A synthetic node and a dependency join
// the component and are no member: a dependency's finding names the
// component of the dead code holding it (finding.schema.json component).
func (r *Result) addMember(comp *Component, i int, rootCycle bool, place []int, held bool) {
	comp.Held = comp.Held || held
	if i >= r.nreal || r.dependency(i) {
		return
	}
	comp.Members = append(comp.Members, i)
	owner := r.joinedOwner(i)
	if rootCycle && (owner < 0 || place[owner] == outside) {
		comp.Roots = append(comp.Roots, i)
	}
	if r.c.nodes[i].hazards != 0 {
		comp.Deletable = false
	}
}

// beneath records, for every held component, the components of the unheld
// nodes of the subgraph that reference one of its members.
func beneath(comps []Component, full [][]int, at []int, held []bool, clusterOf func(int) int) {
	for from, targets := range full {
		for _, to := range targets {
			if !held[at[to]] || held[at[from]] {
				continue
			}
			under, over := clusterOf(to), clusterOf(from)
			if !slices.Contains(comps[under].Beneath, over) {
				comps[under].Beneath = append(comps[under].Beneath, over)
			}
		}
	}
}

// dependency reports whether node n is a dependency a manifest declares.
func (r *Result) dependency(n int) bool {
	subject, _ := vocab.SubjectOf(r.c.str[r.c.nodes[n].kind].Value)
	return subject == vocab.SubjectDependency
}

// Test reports whether node n is declared in test code.
func (r *Result) Test(n int) bool { return n < r.nreal && r.c.nodes[n].flags&flagTest != 0 }

// ownerOf is node n's owner, or -1.
func (r *Result) ownerOf(n int) int {
	if n >= r.nreal {
		return -1
	}
	return r.c.nodes[n].owner
}

// joinedOwner is the owner node n is deleted with, or -1: its owner, unless
// that is a node no finding is about, a module, that holds a fact or has a
// member that does in the marked view. Such a module stays while its
// declarations go one by one.
func (r *Result) joinedOwner(n int) int {
	o := r.ownerOf(n)
	if o < 0 || r.c.nodes[o].flags&flagReportable != 0 {
		return o
	}
	if r.keptOwner == nil {
		r.keptOwner = make([]bool, r.nreal)
		for i := range r.nreal {
			if p := r.ownerOf(i); p >= 0 && (r.live(i, tierMark) || r.live(p, tierMark)) {
				r.keptOwner[p] = true
			}
		}
	}
	if r.keptOwner[o] {
		return -1
	}
	return o
}

// depsOf is node n's positional dependents.
func (r *Result) depsOf(n int) []int {
	if n >= r.nreal {
		return nil
	}
	nd := &r.c.nodes[n]
	return r.c.deps[nd.depAt : nd.depAt+nd.depN]
}

// deadSubgraph indexes the subgraph's nodes, each node's place in it, and the
// edges between them: references, both directions between a member and its
// owner and along a together edge, and the edge back from each target of an
// admitted test, which puts a test of dead code in its targets' component. A
// test node that is no admitted test joins nothing by its references to
// production code, so a cluster only tests reach is rooted outside test code.
func (r *Result) deadSubgraph(sg subgraph) (at []int, adj [][]int, place []int) {
	place = make([]int, r.n())
	for i := range place {
		place[i] = outside
		if sg.in[i] {
			place[i] = len(at)
			at = append(at, i)
		}
	}
	adj = make([][]int, len(at))
	link := func(a, b int) {
		if place[a] != outside && place[b] != outside {
			adj[place[a]] = append(adj[place[a]], place[b])
			adj[place[b]] = append(adj[place[b]], place[a])
		}
	}
	for from, i := range at {
		r.referenceEdges(adj, place, from, i, sg)
		if o := r.joinedOwner(i); o >= 0 {
			link(i, o)
		}
	}
	for _, p := range r.together {
		link(p[0], p[1])
	}
	return at, adj, place
}

// referenceEdges adds the references node i, at position from, makes to
// other nodes of the subgraph, and the edge back from every production
// declaration an admitted test references. An edge with no use, a module's
// link to what it exports, is no reference: it joins no component.
func (r *Result) referenceEdges(adj [][]int, place []int, from, i int, sg subgraph) {
	unrefTest := r.Test(i) && !sg.admitted[i]
	for k := r.csrOff[i]; k < r.csrOff[i+1]; k++ {
		t := r.csrTo[k]
		to := place[t]
		if e := &r.c.edges[r.csrAttr[k]]; to == outside || (unrefTest && !r.Test(t)) || (!e.synthetic && e.use == "") {
			continue
		}
		adj[from] = append(adj[from], to)
		if sg.admitted[i] && !r.Test(t) && t < r.nreal && r.c.nodes[t].flags&flagReportable != 0 {
			adj[to] = append(adj[to], from)
		}
	}
}

// heldSet flags the subgraph's nodes no mechanical edit deletes: each node
// with a dependent outside the subgraph, then each node a held one
// references, owns or is owned by, and each node a held one is a dependent
// of, until none joins.
func (r *Result) heldSet(place []int) []bool {
	n := r.n()
	held := make([]bool, n)
	children, dependedOn := r.inverse()
	var queue []int
	hold := func(i int) {
		if place[i] != outside && !held[i] {
			held[i] = true
			queue = append(queue, i)
		}
	}
	for i := range n {
		if place[i] != outside && slices.ContainsFunc(r.depsOf(i), func(j int) bool { return place[j] == outside }) {
			hold(i)
		}
	}
	if len(queue) == 0 {
		return held
	}
	for len(queue) > 0 {
		i := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, j := range r.heldWith(i, children, dependedOn) {
			hold(j)
		}
	}
	return held
}

// inverse is, per node, its members and the nodes it is a positional
// dependent of.
func (r *Result) inverse() (children, dependedOn [][]int) {
	children, dependedOn = make([][]int, r.n()), make([][]int, r.n())
	for i := range r.nreal {
		if o := r.ownerOf(i); o >= 0 {
			children[o] = append(children[o], i)
		}
		for _, d := range r.depsOf(i) {
			dependedOn[d] = append(dependedOn[d], i)
		}
	}
	return children, dependedOn
}

// heldWith is every node a held node holds: each it references, its owner,
// its members, and each node it is a dependent of.
func (r *Result) heldWith(i int, children, dependedOn [][]int) []int {
	var with []int
	for k := r.csrOff[i]; k < r.csrOff[i+1]; k++ {
		if !r.closed(i, k) {
			with = append(with, r.csrTo[k])
		}
	}
	if o := r.ownerOf(i); o >= 0 {
		with = append(with, o)
	}
	with = append(with, children[i]...)
	return append(with, dependedOn[i]...)
}

// withinHeld drops every edge of the subgraph between a held node and one
// that is not held: such a reference joins nothing.
func withinHeld(adj [][]int, at []int, held []bool) [][]int {
	kept := make([][]int, len(adj))
	for from, targets := range adj {
		for _, to := range targets {
			if held[at[from]] == held[at[to]] {
				kept[from] = append(kept[from], to)
			}
		}
	}
	return kept
}

// joints pairs, by subgraph position, each unheld node with each of its
// unheld dependents in the subgraph: deleting the first alone changes the
// second's value, so one component holds both.
func (r *Result) joints(at, place []int, held []bool) [][2]int {
	var pairs [][2]int
	for from, i := range at {
		if held[i] {
			continue
		}
		for _, j := range r.depsOf(i) {
			if place[j] != outside && !held[j] {
				pairs = append(pairs, [2]int{from, place[j]})
			}
		}
	}
	return pairs
}

// clusters numbers the components: two cycles joined by a reference or a
// joint belong to one. A component is numbered by the place its first cycle
// takes in sequence, which puts every root cycle ahead of the cycles it
// reaches.
func clusters(adj [][]int, joints [][2]int, cycleOf, sequence []int, cycles int) (clusterOf []int, count int) {
	parent := make([]int, cycles)
	for c := range parent {
		parent[c] = c
	}
	find := func(c int) int {
		for parent[c] != c {
			parent[c] = parent[parent[c]]
			c = parent[c]
		}
		return c
	}
	for from, targets := range adj {
		for _, to := range targets {
			parent[find(cycleOf[from])] = find(cycleOf[to])
		}
	}
	for _, joint := range joints {
		parent[find(cycleOf[joint[0]])] = find(cycleOf[joint[1]])
	}
	numbered := make(map[int]int, cycles)
	clusterOf = make([]int, cycles)
	for _, c := range sequence {
		root := find(c)
		number, seen := numbered[root]
		if !seen {
			number = len(numbered)
			numbered[root] = number
		}
		clusterOf[c] = number
	}
	return clusterOf, len(numbered)
}

// connected returns each position's cycle and each cycle's positions in
// order, found by Tarjan's algorithm in one pass over the subgraph.
func connected(adj [][]int) (compOf []int, members [][]int) {
	t := &tarjan{adj: adj, index: make([]int, len(adj)), low: make([]int, len(adj)), onStack: make([]bool, len(adj))}
	for i := range t.index {
		t.index[i] = unvisited
	}
	for at := range adj {
		if t.index[at] == unvisited {
			t.connect(at)
		}
	}
	compOf = make([]int, len(adj))
	for c, group := range t.found {
		for _, at := range group {
			compOf[at] = c
		}
	}
	return compOf, t.found
}

// tarjan is one run of Tarjan's algorithm over the subgraph. It closes cycles
// in an order in which every cycle follows the cycles it reaches.
type tarjan struct {
	adj     [][]int
	index   []int
	low     []int
	onStack []bool
	stack   []int
	found   [][]int
	next    int
}

func (t *tarjan) connect(at int) {
	t.index[at], t.low[at] = t.next, t.next
	t.next++
	t.stack = append(t.stack, at)
	t.onStack[at] = true
	for _, to := range t.adj[at] {
		switch {
		case t.index[to] == unvisited:
			t.connect(to)
			t.low[at] = min(t.low[at], t.low[to])
		case t.onStack[to]:
			t.low[at] = min(t.low[at], t.index[to])
		}
	}
	if t.low[at] != t.index[at] {
		return
	}
	var group []int
	for {
		top := t.stack[len(t.stack)-1]
		t.stack = t.stack[:len(t.stack)-1]
		t.onStack[top] = false
		group = append(group, top)
		if top == at {
			break
		}
	}
	slices.Sort(group)
	t.found = append(t.found, group)
}

// condense returns, per cycle, the cycles it reaches in one step, and how
// many cycles reach it, counting each pair once.
func condense(adj [][]int, compOf []int, groups int) (edges [][]int, into []int) {
	edges = make([][]int, groups)
	into = make([]int, groups)
	seen := make(map[[2]int]struct{})
	for from, targets := range adj {
		for _, to := range targets {
			pair := [2]int{compOf[from], compOf[to]}
			if _, dup := seen[pair]; dup || pair[0] == pair[1] {
				continue
			}
			seen[pair] = struct{}{}
			edges[pair[0]] = append(edges[pair[0]], pair[1])
			into[pair[1]]++
		}
	}
	return edges, into
}

// order returns the cycles so each precedes every cycle it reaches, and two
// cycles neither of which reaches the other are ordered by their first
// position, so one graph yields one order.
func order(edges, members [][]int) []int {
	sequence := make([]int, 0, len(edges))
	for c := range slices.Backward(edges) {
		sequence = append(sequence, c)
	}
	// Tarjan closes a cycle after every cycle it reaches, so the reversed
	// sequence meets each cycle after those that reach it: one pass is enough.
	depth := make([]int, len(edges))
	for _, from := range sequence {
		for _, to := range edges[from] {
			depth[to] = max(depth[to], depth[from]+1)
		}
	}
	slices.SortFunc(sequence, func(a, b int) int {
		return cmp.Or(cmp.Compare(depth[a], depth[b]), cmp.Compare(members[a][0], members[b][0]))
	})
	return sequence
}
