package core

import (
	"cmp"
	"slices"
)

// pass runs the worklist of (node, fact) items to its fixpoint, then records
// each held fact's predecessor. Tiers only strengthen, so the result does not
// depend on the order items are taken in; reverse takes them in the opposite
// order, for the test that shows it.
func (r *Result) pass() {
	r.tier = make([]uint8, r.n()*nfacts)
	for i := range r.tier {
		r.tier[i] = none
	}
	r.supported = map[uint8]map[int]bool{}
	w := worklist{r: r, queued: make([]bool, len(r.tier))}
	for i := range r.seeds {
		s := &r.seeds[i]
		if r.reverse {
			s = &r.seeds[len(r.seeds)-1-i]
		}
		w.offerSet(s.node, s.gives, s.tier)
	}
	for len(w.queue) > 0 {
		w.take()
	}
	r.predecessors()
}

// worklist is the pass's queue of (node, fact) items whose tier improved.
type worklist struct {
	r      *Result
	queued []bool
	queue  []int
}

// offerSet gives node every fact of set at tier t, queueing each improved one.
func (w *worklist) offerSet(node int, set factSet, t uint8) {
	for f := range nfacts {
		if !set.has(f) {
			continue
		}
		x := node*nfacts + f
		if t >= w.r.tier[x] {
			continue
		}
		w.r.tier[x] = t
		if !w.queued[x] {
			w.queued[x] = true
			w.queue = append(w.queue, x)
		}
	}
}

// take takes one item and fires each of its source's adjacency entries on it.
func (w *worklist) take() {
	r := w.r
	var x int
	if r.reverse {
		x, w.queue = w.queue[len(w.queue)-1], w.queue[:len(w.queue)-1]
	} else {
		x, w.queue = w.queue[0], w.queue[1:]
	}
	w.queued[x] = false
	src, f := x/nfacts, x%nfacts
	lo, hi := r.csrOff[src], r.csrOff[src+1]
	for k := lo; k < hi; k++ {
		i := k
		if r.reverse {
			i = hi - 1 - (k - lo)
		}
		if give, t, ok := r.fire(src, f, i); ok {
			w.offerSet(r.csrTo[i], give, t)
		}
	}
	for _, i := range r.waiting[src] {
		w.wake(i)
	}
}

// wake fires entry i again, whose edge waits on a declaration that took a fact, from
// each fact its source holds and from an outside caller of a published source.
func (w *worklist) wake(i int) {
	r := w.r
	src := r.sourceOf(i)
	for f := range nfacts {
		if give, t, ok := r.fire(src, f, i); ok && r.tier[src*nfacts+f] != none {
			w.offerSet(r.csrTo[i], give, t)
		}
	}
	if give, t, ok := r.fireForCaller(src, i); ok {
		w.offerSet(r.csrTo[i], give, t)
	}
}

// fireForCaller is what entry i, whose edge waits on further declarations, gives its
// target where an outside caller of the published API reaches its source src.
func (r *Result) fireForCaller(src, i int) (give factSet, t uint8, ok bool) {
	e := &r.c.edges[r.csrAttr[i]]
	if len(e.with) == 0 || !r.apiReach(src, e) || r.closed(src, i) {
		return 0, none, false
	}
	return e.givenByCaller(), max(e.tier, r.withTier(src, i)), true
}

// closed reports whether entry i's edge waits on a declaration that is dead.
func (r *Result) closed(src, i int) bool { return r.withTier(src, i) == none }

// fire is what adjacency entry i gives its target when its source src takes
// fact f: the facts and their tier, the weakest of the edge's tier and the
// source's tier for each fact the edge fires on. ok is false when the entry
// does not fire on f.
func (r *Result) fire(src, f, i int) (give factSet, t uint8, ok bool) {
	e := &r.c.edges[r.csrAttr[i]]
	if !e.fires.has(f) || (e.when != 0 && !e.when.has(f)) {
		return 0, none, false
	}
	t = max(e.tier, r.tier[src*nfacts+f], r.withTier(src, i))
	if t == none {
		return 0, none, false
	}
	give = e.gives
	if e.when != 0 {
		if t = r.whenTier(src, e.when, t); t == none {
			return 0, none, false
		}
	}
	if give == 0 {
		give = cmp.Or(e.when, 1<<f)
		// Code the analysis does not see uses the source, not what the
		// source references: that is reached as production code reaches it.
		if give.has(factUsed) && !e.synthetic {
			give = give&^(1<<factUsed) | 1<<factReached
		}
	}
	return give, t, true
}

// whenTier is tier t weakened by the tier at which source src holds each
// fact of when, or none where it lacks one.
func (r *Result) whenTier(src int, when factSet, t uint8) uint8 {
	for w := range nfacts {
		if !when.has(w) {
			continue
		}
		tw := r.tier[src*nfacts+w]
		if tw == none {
			return none
		}
		t = max(t, tw)
	}
	return t
}

// withTier is the weakest tier at which the declarations entry i's edge waits on
// beside its source src are live, each at the strongest its nodes hold, and none
// where one is dead.
func (r *Result) withTier(src, i int) uint8 {
	weakest := tierCaller
	if len(r.c.edges[r.csrAttr[i]].with) == 0 {
		return weakest
	}
	for _, nodes := range r.with[r.csrAttr[i]] {
		strongest := none
		for _, n := range nodes {
			strongest = min(strongest, r.liveTier(n, r.Test(src)))
		}
		weakest = max(weakest, strongest)
	}
	return weakest
}

// liveTier is the strongest tier at which node n is live, and none where it is dead.
// What only test code reaches is live for test code alone, and a library's published API
// is live.
func (r *Result) liveTier(n int, forTest bool) uint8 {
	if n < r.nreal && r.exposed[n] {
		return tierCaller
	}
	strongest := none
	for f := range nfacts {
		if f != factTest || forTest || r.Test(n) {
			strongest = min(strongest, r.tier[n*nfacts+f])
		}
	}
	return strongest
}

// predecessors records, for each held (node, fact), the seed or adjacency
// entry that gives it at its final tier: a breadth-first walk from the seeds
// in their order, each item's entries in adjacency order, which assigns each
// item once and only from an item assigned before it, so every explanation
// path ends at a seed.
func (r *Result) predecessors() {
	r.pred = make([]int, len(r.tier))
	r.predItem = make([]int, len(r.tier))
	r.origin = make([]int, len(r.tier))
	for i := range r.pred {
		r.pred[i] = -1
	}
	var queue []int
	assign := func(x, key, from int) {
		if r.pred[x] < 0 {
			r.pred[x], r.predItem[x], r.origin[x] = key, from, key
			if from >= 0 {
				r.origin[x] = r.origin[from]
			}
			queue = append(queue, x)
		}
	}
	for si, s := range r.seeds {
		for f := range nfacts {
			if x := s.node*nfacts + f; s.gives.has(f) && r.tier[x] == s.tier {
				assign(x, si, -1)
			}
		}
	}
	// The queue grows while it is walked, so it is read until empty.
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		r.assignFrom(x, assign)
	}
}

// assignFrom offers each target fact that item x's adjacency entries give at
// its final tier to assign, keyed by the entry.
func (r *Result) assignFrom(x int, assign func(x, key, from int)) {
	src := x / nfacts
	for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
		r.assignEntry(x, i, assign)
	}
	for _, i := range r.waiting[src] {
		from := r.sourceOf(i)
		for f := range nfacts {
			if y := from*nfacts + f; r.pred[y] >= 0 {
				r.assignEntry(y, i, assign)
			}
		}
		if give, t, ok := r.fireForCaller(from, i); ok && r.withAssigned(i) {
			r.assignGiven(x, i, give, t, assign)
		}
	}
}

// assignEntry is [Result.assignFrom] for one adjacency entry of x's node.
func (r *Result) assignEntry(x, i int, assign func(x, key, from int)) {
	src, f := x/nfacts, x%nfacts
	give, t, ok := r.fire(src, f, i)
	if !ok || r.tier[x] == none || !r.whenAssigned(src, i) || !r.withAssigned(i) {
		return
	}
	r.assignGiven(x, i, give, t, assign)
}

// assignGiven offers each fact entry i gives at its target's final tier to assign.
func (r *Result) assignGiven(x, i int, give factSet, t uint8, assign func(x, key, from int)) {
	for g := range nfacts {
		if y := r.csrTo[i]*nfacts + g; give.has(g) && r.tier[y] == t {
			assign(y, len(r.seeds)+i, x)
		}
	}
}

// withAssigned reports whether a fact of every declaration entry i's edge waits on
// beside its source already has a predecessor, or needs none.
func (r *Result) withAssigned(i int) bool {
	for _, nodes := range r.with[r.csrAttr[i]] {
		if !slices.ContainsFunc(nodes, func(n int) bool {
			if n < r.nreal && r.exposed[n] {
				return true
			}
			return slices.ContainsFunc(r.pred[n*nfacts:(n+1)*nfacts], func(p int) bool { return p >= 0 })
		}) {
			return false
		}
	}
	return true
}

// whenAssigned reports whether every fact entry i's edge waits on already has
// its source's predecessor.
func (r *Result) whenAssigned(src, i int) bool {
	e := &r.c.edges[r.csrAttr[i]]
	for w := range nfacts {
		if e.when.has(w) && r.pred[src*nfacts+w] < 0 {
			return false
		}
	}
	return true
}
