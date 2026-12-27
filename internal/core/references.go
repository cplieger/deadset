package core

import (
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// refUses is how references use one declaration, whatever the liveness of
// the code that makes them, in the marked view: the counts a predicate with
// References reads (graph.md "Conditions").
type refUses struct {
	dropped map[uint32]int
	sites   []int // every reference, per use
	// reads and writes leave out what test code does to production code.
	// deadReads are the reads of unreferenced dead readers, which are no
	// reads, and liveWrites the writes of any other writer.
	// testReads is what test code reads of production code.
	reads, deadReads   int
	testReads          int
	writes, liveWrites int
	outside            int
	outsideModule      int
}

// refIndex is the references of every declaration a candidate judged by
// references is about: one per place a public ref is declared at, so the
// alternatives two platforms declare are counted apart, and the readings of
// one declaration in several configurations together.
type refIndex struct {
	decls map[declaration]int
	// unseen is every public ref code the analysis does not see may use: one
	// an exemption or a convention holds. A record's hold and a configured
	// root say that a declaration stays, not that anything reads it.
	unseen map[int]bool
	// held is every node a live reference, a root or a record reaches itself,
	// rather than another declaration of its public ref.
	held map[int]bool
	uses []refUses
}

type declaration struct {
	ref int
	at  span
}

// of is the references of node n's declaration.
func (x *refIndex) of(r *Result, n int) *refUses {
	i, ok := x.decls[declaration{r.refOf[n], r.writtenAt(n)}]
	if !ok {
		return &refUses{sites: make([]int, len(uses))}
	}
	return &x.uses[i]
}

// byReferences reports whether candidate k is judged by references.
func (r *Result) byReferences(k *cand) bool {
	return slices.ContainsFunc(r.c.conds[k.condAt:k.condAt+k.condN], func(p graph.Predicate) bool { return p.References })
}

// references counts the references of every declaration a candidate judged by
// them is about.
func (r *Result) references() *refIndex {
	x := &refIndex{decls: map[declaration]int{}}
	for i := range r.c.cands {
		k := &r.c.cands[i]
		if !r.byReferences(k) {
			continue
		}
		if d := (declaration{r.refOf[k.node], r.writtenAt(k.node)}); !has(x.decls, d) {
			x.decls[d] = len(x.uses)
			x.uses = append(x.uses, refUses{sites: make([]int, len(uses))})
		}
	}
	if len(x.uses) == 0 {
		return x
	}
	x.unseen, x.held = map[int]bool{}, map[int]bool{}
	for i := range r.seeds {
		x.held[r.seeds[i].node] = true
		if s := &r.seeds[i]; s.kind != seedMark && s.kind != seedUserRoot && s.gives.has(factUsed) && s.tier <= tierExemption && s.node < r.nreal {
			x.unseen[r.refOf[s.node]] = true
		}
	}
	r.joinShared(x)
	dead := r.deadReaders()
	for src := range r.n() {
		for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
			e, to := &r.c.edges[r.csrAttr[i]], r.csrTo[i]
			if e.synthetic || e.use == "" || to >= r.nreal {
				continue
			}
			at, ok := x.decls[declaration{r.refOf[to], r.writtenAt(to)}]
			if !ok {
				continue
			}
			x.held[to] = x.held[to] || r.fired(src, i, tierMark)
			u := &x.uses[at]
			unread := src < r.nreal && dead[src] && r.refOf[src] != r.refOf[to]
			// What a dead reader holds without naming it, an interface method its
			// implementers, is no reference of it.
			if !unread || e.use != graph.UseOther {
				u.site(e.use, e.discards)
			}
			if src < r.nreal && r.otherPackage(src, to) {
				u.outside++
			}
			if src < r.nreal && r.otherModule(src, to) {
				u.outsideModule++
			}
			if src < r.nreal && r.Test(src) && !r.Test(to) {
				if e.use != graph.UseWrite {
					u.testReads++
				}
				continue
			}
			u.count(e.use, unread)
		}
	}
	for i := range r.c.roots {
		// A loaded consumer's write is a read: deleting the declaration would
		// break code the target does not own.
		if rt := &r.c.roots[i]; rt.use != "" {
			if at, ok := x.decls[declaration{r.refOf[rt.node], r.writtenAt(rt.node)}]; ok {
				u := &x.uses[at]
				u.site(rt.use, rt.discards)
				u.outside++
				u.outsideModule++
				u.reads++
			}
		}
	}
	return x
}

// joinShared counts the declarations of one public ref together where one
// declaration references them: it names another platform's in each
// configuration, and its references are one text, which stands or falls whole.
func (r *Result) joinShared(x *refIndex) {
	type from struct {
		source declaration
		ref    int
	}
	first := map[from]int{}
	for src := range r.nreal {
		for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
			e, to := &r.c.edges[r.csrAttr[i]], r.csrTo[i]
			if e.synthetic || e.use == "" || to >= r.nreal {
				continue
			}
			at, ok := x.decls[declaration{r.refOf[to], r.writtenAt(to)}]
			if !ok {
				continue
			}
			k := from{declaration{r.refOf[src], r.writtenAt(src)}, r.refOf[to]}
			one, seen := first[k]
			if !seen {
				first[k] = at
				continue
			}
			if one != at {
				for d, u := range x.decls {
					if u == at {
						x.decls[d] = one
					}
				}
			}
		}
	}
}

func has[K comparable, V any](m map[K]V, k K) bool {
	_, ok := m[k]
	return ok
}

// site adds one reference with a use, a call dropping the results discards
// names.
func (u *refUses) site(use graph.Use, discards []uint32) {
	u.sites[slices.Index(uses, use)]++
	for _, d := range discards {
		if u.dropped == nil {
			u.dropped = map[uint32]int{}
		}
		u.dropped[d]++
	}
}

// count adds one reference of the target's production code, from a dead
// reader or not.
func (u *refUses) count(use graph.Use, dead bool) {
	switch {
	case use != graph.UseWrite && dead:
		u.deadReads++
	case use != graph.UseWrite:
		u.reads++
	default:
		u.writes++
		if !dead {
			u.liveWrites++
		}
	}
}

// deadReaders is, per declared node, whether it is dead in the marked view
// with nothing referencing it, at the class certain: reference counting finds
// such a declaration dead, so what it reads is not read. One dead at a weaker
// class may be live.
func (r *Result) deadReaders() []bool {
	referenced, g3 := r.referenced(), r.exposure()
	out := make([]bool, r.nreal)
	for i := range r.c.cands {
		k := &r.c.cands[i]
		if k.part == nil && r.deadCode(i) && !referenced[k.node] && r.dead(k.node, tierMark) && r.classOf(k, g3) == vocab.Certain {
			out[k.node] = true
		}
	}
	return out
}

// referencePredicate reports whether p, a predicate over candidate k's
// references in x, holds.
func (r *Result) referencePredicate(k *cand, p *graph.Predicate, x *refIndex) bool {
	u := x.of(r, k.node)
	if p.Op == graph.OpHasUse {
		return u.writes > 0 && (u.deadReads == 0 || u.liveWrites > 0)
	}
	if x.unseen[r.refOf[k.node]] || r.asked(k.node, tierExemption) {
		return false
	}
	switch p.Op {
	case graph.OpNoUse:
		return u.reads == 0 && r.production(r.fate(k.node), tierMark)
	case graph.OpNoOutsideUse:
		if !x.held[k.node] || r.dead(k.node, tierMark) || (!r.Test(k.node) && r.testOnly(k.node, tierMark)) {
			return false
		}
		if p.Module {
			return u.outside > 0 && u.outsideModule == 0
		}
		return u.outside == 0 && slices.ContainsFunc(u.sites, func(n int) bool { return n > 0 })
	default:
		at := func(use graph.Use) int { return u.sites[slices.Index(uses, use)] }
		reads, drops := at(graph.UseCall)+at(graph.UseOther), at(graph.UseDiscardResult)
		if p.Result != nil {
			reads, drops = reads-u.dropped[*p.Result], drops+u.dropped[*p.Result]
		}
		return reads == 0 && drops > 0 && r.detail(k, "signature-free") == "true"
	}
}

// capTestRead lowers a write-only finding about a declaration tests read in a
// unit no production code reaches (confidence.21): only the tests use the unit,
// and they read what it writes.
func (r *Result) capTestRead(out []Finding, refs *refIndex) {
	var reached map[string]bool
	for i := range out {
		f := &out[i]
		if !f.Published || f.Code != string(vocab.WriteOnlySymbol) || !r.byReferences(&r.c.cands[i]) || refs.of(r, f.Node).testReads == 0 {
			continue
		}
		if reached == nil {
			reached = r.reachedUnits()
		}
		if !reached[unitOf(r.Ref(f.Node).Value)] {
			f.Class, f.Confidence = vocab.Possible, vocab.Possible
		}
	}
}

// narrowingYields withholds a narrowing finding judged by references about a
// declaration whose write-only finding holds: deleting it is the change.
func (r *Result) narrowingYields(out []Finding) {
	writeOnly := map[int]bool{}
	for i := range out {
		if out[i].Published && out[i].Code == string(vocab.WriteOnlySymbol) {
			writeOnly[out[i].Node] = true
		}
	}
	for i := range out {
		if code := vocab.Code(out[i].Code); writeOnly[out[i].Node] && (code == vocab.UnnecessaryExport || code == vocab.UnnecessaryExposure) && r.byReferences(&r.c.cands[i]) {
			out[i].Published, out[i].Marked = false, false
		}
	}
}
