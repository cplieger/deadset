package core

import "cmp"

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
}

// fire is what adjacency entry i gives its target when its source src takes
// fact f: the facts and their tier, the weakest of the edge's tier and the
// source's tier for each fact the edge fires on. ok is false when the entry
// does not fire on f.
func (r *Result) fire(src, f, i int) (give factSet, t uint8, ok bool) {
	e := &r.c.edges[r.csrAttr[i]]
	if !e.fires.has(f) || (e.when != 0 && !e.when.has(f)) {
		return 0, none, false
	}
	t = max(e.tier, r.tier[src*nfacts+f])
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
	src, f := x/nfacts, x%nfacts
	for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
		give, t, ok := r.fire(src, f, i)
		if !ok || !r.whenAssigned(src, i) {
			continue
		}
		for g := range nfacts {
			if y := r.csrTo[i]*nfacts + g; give.has(g) && r.tier[y] == t {
				assign(y, len(r.seeds)+i, x)
			}
		}
	}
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
