package core

import (
	"cmp"
	"errors"
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Seed kinds: why a seed gives its facts.
const (
	seedRoot uint8 = iota
	seedQuestion
	seedMark
	seedLostReading
	seedEdgeSide
	seedUserRoot
	seedEligible
)

// seed gives facts to a node with no predecessor: a root, a question's hold,
// a mark, a lost reading's hold, an edges-file hold, a configured
// root or an eligibility round's hold.
type seed struct {
	node   int
	reason int
	index  int
	// via is the adjacency entry a hypothetical root's seed stands for, or -1.
	via   int
	gives factSet
	tier  uint8
	kind  uint8
}

// Result is a solved run: every node's facts with their tiers and
// predecessors, read by the candidates, components and confidence.
type Result struct {
	c    *Core
	lost map[int]bool
	// supported is [Result.liveSupport] of each view of this pass.
	supported map[uint8]map[int]bool
	byKey     map[[3]int]int
	refIndex  map[int][]int
	stale     []int
	// paired is each node an edges-file entry names as a side.
	paired    map[int]bool
	unmatched []int
	predItem  []int
	// origin is the seed each held fact item's predecessor chain starts at.
	origin   []int
	tier     []uint8
	pred     []int
	seeds    []seed
	refNode  []int
	together [][2]int
	csrAttr  []int
	refOf    []int
	exposed  []bool
	// asked marks each node a question or a lost reading names, and undecided each an
	// answer could change; built on first use.
	asked     []bool
	undecided []bool
	csrTo     []int
	csrOff    []int
	// with is, per edge that waits on further declarations, the nodes that
	// stand for each, and waiting is, per node among them, the adjacency
	// entries of those edges.
	with    map[int][][]int
	waiting map[int][]int
	// keptOwner marks each owner that holds a fact, or has a member that
	// does, in the marked view; built on first use.
	keptOwner []bool
	nreal     int
	reverse   bool
}

// n is the number of nodes the pass labels, synthetic ref nodes included.
func (r *Result) n() int { return len(r.refOf) }

// Solve links the folded fragments and runs the pass. A core is solved once.
func (c *Core) Solve() (*Result, error) { return c.solve(false) }

func (c *Core) solve(reverse bool) (*Result, error) {
	if c.solved {
		return nil, errors.New("core: solved twice")
	}
	c.solved = true
	c.order()
	r := &Result{c: c, nreal: len(c.nodes), reverse: reverse}
	r.index()
	r.resolveRecords()
	var pairs [][3]int
	r.refNodes(&pairs)
	r.linkEntries(&pairs)
	r.linkEdges(&pairs)
	r.csr(pairs)
	r.seed()
	r.pass()
	r.eligibility()
	return r, nil
}

// index builds the fragment key, ref and exposed-surface indexes.
func (r *Result) index() {
	c := r.c
	r.byKey, r.refIndex, r.paired = map[[3]int]int{}, map[int][]int{}, map[int]bool{}
	for i, f := range c.frags {
		r.byKey[[3]int{f.language, f.pkg, f.reading}] = i
	}
	r.refOf = make([]int, len(c.nodes))
	for i := range c.nodes {
		r.refOf[i] = c.nodes[i].ref
		r.refIndex[c.nodes[i].ref] = append(r.refIndex[c.nodes[i].ref], i)
	}
	r.exposed, r.asked = make([]bool, len(c.nodes)), make([]bool, len(c.nodes))
	for _, rt := range c.roots {
		if rt.hypothetical {
			r.exposed[rt.node] = true
		}
	}
}

// linkEdges resolves every front-end edge's ends into adjacency pairs.
func (r *Result) linkEdges(pairs *[][3]int) {
	r.with = map[int][][]int{}
	for i := range r.c.edges {
		e := &r.c.edges[i]
		if e.synthetic {
			continue
		}
		for _, end := range e.with {
			r.with[i] = append(r.with[i], r.resolve(end))
		}
		froms, tos := r.resolve(e.from), r.resolve(e.to)
		if !slices.ContainsFunc(froms, r.Test) {
			e.fires &^= 1 << factTest
		}
		for _, f := range froms {
			for _, t := range tos {
				r.link(pairs, f, t, i)
			}
		}
	}
}

// link adds edge i between two nodes, a together edge apart: it propagates nothing.
func (r *Result) link(pairs *[][3]int, from, to, i int) {
	if r.c.edges[i].kind == graph.EdgeTogether {
		r.together = append(r.together, [2]int{from, to})
		return
	}
	*pairs = append(*pairs, [3]int{from, to, i})
}

// order sorts the fragments by key and renumbers every node and candidate so
// a node's global id is its fragment's place in that order plus its local id,
// whatever order the fragments arrived in; every record list follows the same
// order, so seeds and adjacency are in it too.
func (c *Core) order() {
	idx := make([]int, len(c.frags))
	for i := range idx {
		idx[i] = i
	}
	slices.SortFunc(idx, func(a, b int) int { return c.compareFrags(&c.frags[a], &c.frags[b]) })
	rank := make([]int, len(c.frags))
	for r, i := range idx {
		rank[i] = r
	}
	nodeAt, candAt := make([]int, len(c.frags)), make([]int, len(c.frags))
	var next, nextCand int
	for _, i := range idx {
		nodeAt[i], candAt[i] = next, nextCand
		next += c.frags[i].nodes
		nextCand += c.frags[i].cands
	}
	nodeOf, candOf := c.renumbering(nodeAt, candAt)
	c.renumber(nodeOf, candOf)
	c.permute(nodeOf, candOf, rank)
	frags := make([]frag, len(c.frags))
	for old, f := range c.frags {
		f.firstNode, f.firstCand = nodeAt[old], candAt[old]
		frags[rank[old]] = f
	}
	c.frags = frags
	c.sortRecords(rank)
}

// compareFrags orders fragments by key: language, package, reading.
func (c *Core) compareFrags(a, b *frag) int {
	return cmp.Or(compareStr(c.str[a.language], c.str[b.language]), compareStr(c.str[a.pkg], c.str[b.pkg]), compareStr(c.str[a.reading], c.str[b.reading]))
}

// renumbering is the map from each node's and candidate's arrival id to its
// id in fragment-key order; a negative node index (an endpoint) is kept.
func (c *Core) renumbering(nodeAt, candAt []int) (nodeOf, candOf func(int) int) {
	newNode, newCand := make([]int, len(c.nodes)), make([]int, len(c.cands))
	for i := range c.nodes {
		f := c.nodes[i].frag
		newNode[i] = nodeAt[f] + i - c.frags[f].firstNode
	}
	for i := range c.cands {
		f := c.cands[i].frag
		newCand[i] = candAt[f] + i - c.frags[f].firstCand
	}
	nodeOf = func(old int) int {
		if old < 0 {
			return old
		}
		return newNode[old]
	}
	return nodeOf, func(old int) int { return newCand[old] }
}

// renumber rewrites every node and candidate index the records hold.
func (c *Core) renumber(nodeOf, candOf func(int) int) {
	for i := range c.edges {
		c.edges[i].from, c.edges[i].to = nodeOf(c.edges[i].from), nodeOf(c.edges[i].to)
		for j := range c.edges[i].with {
			c.edges[i].with[j] = nodeOf(c.edges[i].with[j])
		}
	}
	for i := range c.roots {
		c.roots[i].node = nodeOf(c.roots[i].node)
	}
	for i := range c.deps {
		c.deps[i] = nodeOf(c.deps[i])
	}
	remap := func(at, n int, of func(int) int) {
		for j := at; j < at+n; j++ {
			c.ints[j] = of(c.ints[j])
		}
	}
	for _, q := range c.questions {
		remap(q.nodesAt, q.nodesN, nodeOf)
	}
	for _, m := range c.marks {
		remap(m.nodesAt, m.nodesN, nodeOf)
		remap(m.candsAt, m.candsN, candOf)
	}
}

// permute moves the nodes and candidates to their new ids.
func (c *Core) permute(nodeOf, candOf func(int) int, rank []int) {
	nodes := make([]node, len(c.nodes))
	for old := range c.nodes {
		n := c.nodes[old]
		n.owner = nodeOf(n.owner)
		n.frag = rank[n.frag]
		nodes[nodeOf(old)] = n
	}
	c.nodes = nodes
	cands := make([]cand, len(c.cands))
	for old := range c.cands {
		k := c.cands[old]
		k.node = nodeOf(k.node)
		k.frag = rank[k.frag]
		cands[candOf(old)] = k
	}
	c.cands = cands
}

// sortRecords puts every per-fragment record list in fragment-key order and
// rewrites each record's fragment to its rank.
func (c *Core) sortRecords(rank []int) {
	sortBy(c.edges, func(e *edge) *int { return &e.frag }, rank)
	sortBy(c.questions, func(q *question) *int { return &q.frag }, rank)
	sortBy(c.unread, func(u *unread) *int { return &u.frag }, rank)
	sortBy(c.marks, func(m *mark) *int { return &m.frag }, rank)
	sortBy(c.notes, func(n *note) *int { return &n.frag }, rank)
	slices.SortStableFunc(c.roots, func(a, b root) int { return cmp.Compare(c.nodes[a.node].frag, c.nodes[b.node].frag) })
}

// sortBy rewrites each item's fragment to its rank, then stably sorts the
// items by it.
func sortBy[T any](items []T, frag func(*T) *int, rank []int) {
	for i := range items {
		p := frag(&items[i])
		*p = rank[*p]
	}
	slices.SortStableFunc(items, func(a, b T) int { return cmp.Compare(*frag(&a), *frag(&b)) })
}

// resolve is the nodes an edge end names: a local node, or every node of the
// named fragment carrying the remote ref.
func (r *Result) resolve(end int) []int {
	if end >= 0 {
		return []int{end}
	}
	ep := &r.c.ends[-end-1]
	f, ok := r.byKey[[3]int{ep.language, ep.pkg, ep.reading}]
	if !ok {
		return nil
	}
	var out []int
	for _, n := range r.refIndex[ep.ref] {
		if r.c.nodes[n].frag == f {
			out = append(out, n)
		}
	}
	return out
}

// synthetic appends one synthetic edge record, the attribute of every
// adjacency entry the core links for one reason, and returns its index.
func (r *Result) synthetic(reason string, fires factSet) int {
	return r.syntheticAt(reason, fires, tierCaller)
}

// syntheticAt is synthetic at tier t.
func (r *Result) syntheticAt(reason string, fires factSet, t uint8) int {
	r.c.edges = append(r.c.edges, edge{reason: r.c.intern(graph.Text(reason)), kind: graph.EdgeRuntime, fires: fires, tier: t, synthetic: true, from: -1, to: -1, frag: -1})
	return len(r.c.edges) - 1
}

// node appends a synthetic node carrying ref and returns its id.
func (r *Result) node(ref int) int {
	r.refOf = append(r.refOf, ref)
	return len(r.refOf) - 1
}

// refNodes adds one ref node per declaration several nodes stand for, linked
// both ways to each of them: one declaration, one fate. A declaration one
// node stands for needs none, since its node's fate is its own.
func (r *Result) refNodes(pairs *[][3]int) {
	r.refNode = make([]int, r.nreal)
	for i := range r.refNode {
		r.refNode[i] = -1
	}
	attr := r.synthetic("shared-ref", allFacts)
	groups, at := [][]int{}, map[declaration]int{}
	for n := range r.nreal {
		d := declaration{ref: r.refOf[n]}
		// Go compiles one of the declarations two platforms write under one
		// ref, where TypeScript merges every one of a ref.
		if r.c.str[r.c.frags[r.c.nodes[n].frag].language].Value == string(vocab.Go) {
			d.at = r.writtenAt(n)
		}
		i, ok := at[d]
		if !ok {
			i = len(groups)
			at[d], groups = i, append(groups, nil)
		}
		groups[i] = append(groups[i], n)
	}
	for _, ns := range groups {
		if len(ns) < 2 {
			continue
		}
		rn := r.node(r.refOf[ns[0]])
		for _, n := range ns {
			r.refNode[n] = rn
			*pairs = append(*pairs, [3]int{n, rn, attr}, [3]int{rn, n, attr})
		}
	}
}

// csr builds the adjacency from the (from, to, attribute) pairs, each
// source's entries ordered by target, then by the edge's tier, reason, use,
// kind, the facts and declarations it waits on, the facts it fires on and
// gives, and its discards, so a predecessor never depends on the order a front
// end sent its edges in.
func (r *Result) csr(pairs [][3]int) {
	c := r.c
	slices.SortStableFunc(pairs, func(a, b [3]int) int {
		ea, eb := &c.edges[a[2]], &c.edges[b[2]]
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]), cmp.Compare(ea.tier, eb.tier),
			compareStr(c.str[ea.reason], c.str[eb.reason]), cmp.Compare(ea.use, eb.use), cmp.Compare(ea.kind, eb.kind),
			cmp.Compare(ea.when, eb.when), cmp.Compare(ea.fires, eb.fires), cmp.Compare(ea.gives, eb.gives),
			slices.Compare(ea.discards, eb.discards), cmp.Compare(ea.role, eb.role),
			slices.CompareFunc(r.with[a[2]], r.with[b[2]], slices.Compare))
	})
	n := r.n()
	r.csrOff = make([]int, n+1)
	for _, p := range pairs {
		r.csrOff[p[0]+1]++
	}
	for i := range n {
		r.csrOff[i+1] += r.csrOff[i]
	}
	r.csrTo, r.csrAttr = make([]int, len(pairs)), make([]int, len(pairs))
	fill := slices.Clone(r.csrOff[:n])
	for _, p := range pairs {
		at := fill[p[0]]
		r.csrTo[at], r.csrAttr[at] = p[1], p[2]
		fill[p[0]]++
	}
	r.waiting = map[int][]int{}
	for i, attr := range r.csrAttr {
		for _, nodes := range r.with[attr] {
			for _, n := range nodes {
				r.waiting[n] = append(r.waiting[n], i)
			}
		}
	}
}

// sourceOf is the node whose adjacency holds entry i.
func (r *Result) sourceOf(i int) int {
	at, _ := slices.BinarySearch(r.csrOff, i+1)
	return at - 1
}

// compareStr orders strings as graph.Str.Less does.
func compareStr(a, b graph.Str) int {
	switch {
	case a.Less(b):
		return -1
	case b.Less(a):
		return 1
	}
	return 0
}

// addSeed appends a seed for node n.
func (r *Result) addSeed(n int, gives factSet, tier uint8, reason int, kind uint8, index int) {
	r.seeds = append(r.seeds, seed{node: n, gives: gives, tier: tier, reason: reason, kind: kind, index: index, via: -1})
}

// seedReach seeds what a hypothetical root's node references: an outside
// caller of the published API reaches and uses what it reaches, as
// production code would, though the node itself holds no fact. Its links to the other nodes
// of its own ref are not followed, so they do not hand the node a fact back, and an edge
// that waits on a declaration outside the published API is the pass's to fire
// ([worklist.wake]).
func (r *Result) seedReach(rt root, index int) {
	for k := r.csrOff[rt.node]; k < r.csrOff[rt.node+1]; k++ {
		e := &r.c.edges[r.csrAttr[k]]
		if e.synthetic || !callerFires(e) || !r.published(k) {
			continue
		}
		r.addSeed(r.csrTo[k], e.givenByCaller(), max(e.tier, rt.tier), rt.reason, seedRoot, index)
		r.seeds[len(r.seeds)-1].via = k
	}
}

// givenByCaller is what an edge gives from a node an outside caller of the published
// API reaches.
func (e *edge) givenByCaller() factSet {
	if e.gives == 0 {
		return 1 << factReached
	}
	return e.gives
}

// published reports whether every declaration entry i's edge waits on beside its source
// is published API.
func (r *Result) published(i int) bool {
	for _, nodes := range r.with[r.csrAttr[i]] {
		if !slices.ContainsFunc(nodes, func(n int) bool { return r.exposed[n] }) {
			return false
		}
	}
	return true
}

// seedRoots seeds every root: an observed one gives its facts, a
// hypothetical one what its node reaches.
func (r *Result) seedRoots() {
	named := r.namedByProduction()
	sides := r.edgeSideNodes()
	generated := r.c.lookup(graph.Text(string(vocab.GeneratedFile)))
	for i, rt := range r.c.roots {
		// An edges-file side stands for a use only the other side's
		// language decides, so the generated-file class holds none
		// (exemptions.json, generated-file): its references judge it.
		if rt.reason == generated && sides[rt.node] {
			continue
		}
		if !rt.hypothetical {
			r.addSeed(rt.node, rt.gives, rt.tier, rt.reason, seedRoot, i)
			continue
		}
		r.seedReach(rt, i)
		if named[rt.node] {
			r.addSeed(rt.node, 1<<factReached, rt.tier, rt.reason, seedRoot, i)
		}
	}
}

// seed lists every seed: the observed roots, what the questions' answers could use,
// the exact marks, what the lost readings could, the edges-file holds and the
// configured roots, in the fixed order.
func (r *Result) seed() {
	c := r.c
	r.seedRoots()
	for i, q := range c.questions {
		for _, n := range r.questionNodes(&q) {
			r.asked[n] = true
			r.addSeed(n, callerFacts, tierQuestion, q.reason, seedQuestion, i)
		}
	}
	// A mark makes its symbol live under both relations (suppression.md
	// "Before the sweep"): used, and reached for the edges that fire on reach alone.
	marked := factSet(1<<factUsed | 1<<factReached)
	for i, m := range c.marks {
		if !m.exact {
			continue
		}
		for _, n := range c.ints[m.nodesAt : m.nodesAt+m.nodesN] {
			r.addSeed(n, marked, tierMark, m.reason, seedMark, i)
		}
	}
	r.lostReadings()
	r.userRootSeeds()
	r.sortSeeds()
}

// namedByProduction is, per node, whether a reference from a production
// declaration of another public ref names it, live or dead: an edge with a
// use from a reportable node, never a module or package node's own link. Such a reference keeps a
// library's published API: it is a candidate only once nothing in the run
// names it, so a dead chain into the API is reported one link at a time.
func (r *Result) namedByProduction() []bool {
	out := make([]bool, r.n())
	for src := range r.nreal {
		if r.Test(src) || r.c.nodes[src].flags&flagReportable == 0 {
			continue
		}
		for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
			to, e := r.csrTo[i], &r.c.edges[r.csrAttr[i]]
			if to < r.nreal && r.exposed[to] && !e.synthetic && e.use != "" && r.refOf[src] != r.refOf[to] {
				out[to] = true
			}
		}
	}
	return out
}

// sortSeeds puts the seeds in the fixed order: tier, node, kind, reason, what each
// gives, and the adjacency entry a hypothetical root's stands for.
func (r *Result) sortSeeds() {
	c := r.c
	slices.SortStableFunc(r.seeds, func(a, b seed) int {
		return cmp.Or(cmp.Compare(a.tier, b.tier), cmp.Compare(a.node, b.node), cmp.Compare(a.kind, b.kind), compareStr(c.str[a.reason], c.str[b.reason]), cmp.Compare(a.gives, b.gives), cmp.Compare(a.via, b.via))
	})
}

// questionNodes is every node a question's answer could use.
func (r *Result) questionNodes(q *question) []int {
	c := r.c
	if q.scope == graph.ScopeNodes {
		return c.ints[q.nodesAt : q.nodesAt+q.nodesN]
	}
	var out []int
	for i := range c.frags {
		if f := &c.frags[i]; covers(q.scope, &c.frags[q.frag], f) {
			for n := range f.nodes {
				out = append(out, f.firstNode+n)
			}
		}
	}
	return out
}

// covers reports whether a scope wider than nodes, stated in fragment from, holds
// fragment to.
func covers(scope graph.Scope, from, to *frag) bool {
	return scope == graph.ScopeRun || from.language == to.language &&
		(scope == graph.ScopeTarget || scope == graph.ScopePackage && from.pkg == to.pkg)
}

// lostReadings holds the whole target of each language with a target reading
// that failed or is missing: the core cannot bound what such a reading could
// call, so it holds everything a reading of that language could reach.
func (r *Result) lostReadings() {
	c := r.c
	r.lost = map[int]bool{}
	for _, cv := range r.readings() {
		if !cv.consumer && (cv.state == graph.StateFailed || cv.state == graph.StateMissing) {
			r.lost[cv.language] = true
		}
	}
	reason := c.intern(graph.Text("lost-reading"))
	for i := range c.nodes {
		if r.lost[c.frags[c.nodes[i].frag].language] {
			r.asked[i] = true
			r.addSeed(i, callerFacts, tierQuestion, reason, seedLostReading, 0)
		}
	}
}

// readings is every reading the front ends' coverage states: its state and
// whether it is a declared consumer's.
func (r *Result) readings() []coverage { return r.c.coverage }
