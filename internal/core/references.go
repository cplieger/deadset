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
	// reads and liveWrites leave out what test code does to production code.
	// deadReads are the reads of unreferenced dead readers, which are no
	// reads, and liveWrites the writes of any other writer.
	// testReads is what test code reads of production code.
	reads, deadReads int
	testReads        int
	liveWrites       int
	outside          int
	outsideModule    int
}

// refIndex is the references of every declaration a candidate judged by
// references is about: one per place a public ref is declared at, so the
// alternatives two platforms declare are counted apart, and the readings of
// one declaration in several configurations together.
type refIndex struct {
	decls map[declaration]int
	// unseen is every public ref code the analysis does not see may use: one
	// an exemption, a convention or a question holds. A record's hold and a configured
	// root say that a declaration stays, not that anything reads it.
	unseen map[int]bool
	// held is every declaration a live reference, a root or a record reaches
	// itself in some configuration, rather than another one of its public ref.
	held map[declaration]bool
	// written is every declaration production code writes itself, whatever it
	// shares its references with: a write-only finding names the writes.
	written map[declaration]bool
	uses    []refUses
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
	x := r.judged()
	if len(x.uses) == 0 {
		return x
	}
	for i := range r.seeds {
		s := &r.seeds[i]
		if s.node >= r.nreal {
			continue
		}
		x.held[declaration{r.refOf[s.node], r.writtenAt(s.node)}] = true
		if s.kind != seedMark && s.kind != seedUserRoot && s.gives.has(factUsed) && s.tier <= tierQuestion {
			x.unseen[r.refOf[s.node]] = true
		}
	}
	r.joinShared(x)
	dead, tested := r.uncountedReaders()
	r.eachReference(x, func(src, i, at int) {
		to, by := r.csrTo[i], productionReader
		d := declaration{r.refOf[to], r.writtenAt(to)}
		x.held[d] = x.held[d] || r.fired(src, i, tierMark)
		if src < r.nreal {
			by = r.readerOf(src, to, dead, tested)
		}
		if by != testCode && r.c.edges[r.csrAttr[i]].use == graph.UseWrite {
			x.written[d] = true
		}
		r.countReference(&x.uses[at], src, i, by)
	})
	r.countConsumers(x)
	return x
}

// judged is the index of every declaration of each public ref a candidate
// judged by references is about, one no candidate is about included: a
// reference another platform's declaration takes counts where one declaration
// references both ([Result.joinShared]).
func (r *Result) judged() *refIndex {
	x := &refIndex{decls: map[declaration]int{}, unseen: map[int]bool{}, held: map[declaration]bool{}, written: map[declaration]bool{}}
	refs := map[int]bool{}
	for i := range r.c.cands {
		if k := &r.c.cands[i]; r.byReferences(k) {
			refs[r.refOf[k.node]] = true
		}
	}
	for n := range r.nreal {
		if d := (declaration{r.refOf[n], r.writtenAt(n)}); refs[d.ref] && !has(x.decls, d) {
			x.decls[d] = len(x.uses)
			x.uses = append(x.uses, refUses{sites: make([]int, len(uses))})
		}
	}
	return x
}

// eachReference calls visit with the source and the edge of every reference of
// a declaration x holds, and the declaration's place in x. An edge that waits on
// a declaration that is dead is no reference.
func (r *Result) eachReference(x *refIndex, visit func(src, i, at int)) {
	for src := range r.n() {
		for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
			e, to := &r.c.edges[r.csrAttr[i]], r.csrTo[i]
			if e.synthetic || e.use == "" || to >= r.nreal || r.closed(src, i) {
				continue
			}
			if at, ok := x.decls[declaration{r.refOf[to], r.writtenAt(to)}]; ok {
				visit(src, i, at)
			}
		}
	}
}

// reader is who makes a reference.
type reader uint8

const (
	productionReader reader = iota
	// deadReader is a declaration reference counting finds dead.
	deadReader
	// testedReader is a production declaration only test code uses.
	testedReader
	// testCode references production code from test code.
	testCode
)

// readerOf is who node src is as a reader of node to.
func (r *Result) readerOf(src, to int, dead, tested []bool) reader {
	switch {
	case r.Test(src) && !r.Test(to):
		return testCode
	case r.refOf[src] == r.refOf[to]:
		return productionReader
	case dead[src]:
		return deadReader
	case tested[src]:
		return testedReader
	}
	return productionReader
}

// countReference adds edge i of src, a reference of the declaration u counts.
func (r *Result) countReference(u *refUses, src, i int, by reader) {
	e, to := &r.c.edges[r.csrAttr[i]], r.csrTo[i]
	// What a dead reader holds without naming it, an interface method its
	// implementers, is no reference of it.
	if by != deadReader || e.use != graph.UseOther {
		u.site(e.use, e.discards)
	}
	if src < r.nreal && r.otherPackage(src, to) {
		u.outside++
	}
	if src < r.nreal && r.otherModule(src, to) {
		u.outsideModule++
	}
	if by >= testedReader && e.use != graph.UseWrite {
		u.testReads++
	}
	if by != testCode {
		u.count(e.use, by != productionReader)
	}
}

// countConsumers adds what loaded consumers reference. A consumer's write is
// a read, and its call that assigns the results keeps every one: the change
// would break code the target does not own. Its tests read as test code does.
func (r *Result) countConsumers(x *refIndex) {
	for i := range r.c.roots {
		rt := &r.c.roots[i]
		if rt.use == "" {
			continue
		}
		if at, ok := x.decls[declaration{r.refOf[rt.node], r.writtenAt(rt.node)}]; ok {
			u := &x.uses[at]
			u.site(rt.use, nil)
			u.outside++
			if !rt.gives.has(factTest) {
				u.reads++
			} else if rt.use != graph.UseWrite {
				u.testReads++
			}
		}
	}
}

// joinShared counts the declarations of one public ref together where one
// declaration references them: it names another platform's in each
// configuration, and its references are one text, which stands or falls whole.
func (r *Result) joinShared(x *refIndex) {
	type from struct {
		source declaration
		ref    int
	}
	first, group := map[from]int{}, make([]int, len(x.uses))
	for i := range group {
		group[i] = i
	}
	of := func(i int) int {
		for group[i] != i {
			group[i] = group[group[i]]
			i = group[i]
		}
		return i
	}
	r.eachReference(x, func(src, i, at int) {
		if src >= r.nreal {
			return
		}
		k := from{declaration{r.refOf[src], r.writtenAt(src)}, r.refOf[r.csrTo[i]]}
		if one, seen := first[k]; seen {
			group[of(at)] = of(one)
		} else {
			first[k] = at
		}
	})
	for d, at := range x.decls {
		x.decls[d] = of(at)
	}
}

// flagged reports whether candidate k carries the detail key with the value
// true.
func (r *Result) flagged(k *cand, key string) bool { return r.detail(k, key) == "true" }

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
	case !dead:
		u.liveWrites++
	}
}

// uncountedReaders is, per declared node, whether what it reads is not read,
// because no production code references it and its own finding has the class
// certain: dead is whether it is dead in the marked view, tested whether test
// code alone uses it there, a kept test's too. One found so at a weaker class
// may be live.
func (r *Result) uncountedReaders() (dead, tested []bool) {
	referenced, g3 := r.referenced(), r.exposure()
	dead, tested = make([]bool, r.nreal), make([]bool, r.nreal)
	for i := range r.c.cands {
		k := &r.c.cands[i]
		if k.part != nil || k.condN != 1 || referenced[k.node] {
			continue
		}
		switch r.c.conds[k.condAt].Op {
		case graph.OpDead:
			dead[k.node] = dead[k.node] || r.dead(k.node, tierMark) && r.classOf(k, g3) == vocab.Certain
		case graph.OpTestOnly:
			tested[k.node] = tested[k.node] || (r.testOnly(k.node, tierMark) || r.keptByTest(k.node)) && r.classOf(k, g3) == vocab.Certain
		}
	}
	return dead, tested
}

// referencePredicate reports whether p, a predicate over candidate k's
// references in x, holds.
func (r *Result) referencePredicate(k *cand, p *graph.Predicate, x *refIndex) bool {
	u := x.of(r, k.node)
	if p.Op == graph.OpHasUse {
		return x.written[declaration{r.refOf[k.node], r.writtenAt(k.node)}] && (u.deadReads == 0 || u.liveWrites > 0)
	}
	if x.unseen[r.refOf[k.node]] {
		return false
	}
	switch p.Op {
	case graph.OpNoUse:
		return u.reads == 0 && r.kept(k.node, false)
	case graph.OpNoOutsideUse:
		return r.usedInside(k.node, x) && u.inside(p.Module)
	default:
		return u.resultDropped(p.Result) && r.flagged(k, "signature-free")
	}
}

// usedInside reports whether node n is live in the marked view through a
// reference of its own, one of production code where n is.
func (r *Result) usedInside(n int, x *refIndex) bool {
	return x.held[declaration{r.refOf[n], r.writtenAt(n)}] && r.kept(n, r.Test(n))
}

// kept reports whether node n's declaration holds in the marked view, whatever the
// answers to the run's questions are, a production fact, or test where byTests counts it.
// A fact held at question may be a mark's as well, which its tier no longer says, so it
// counts as an answer's.
func (r *Result) kept(n int, byTests bool) bool {
	at := r.fate(n) * nfacts
	for f := range nfacts {
		if t := r.tier[at+f]; t <= tierMark && t != tierQuestion && (f != factTest && f != factTestWhole || f == factTest && byTests) {
			return true
		}
	}
	return false
}

// keptByTest reports whether every production fact node n holds starts at a
// mark on test code: a kept test needs it and nothing else does.
func (r *Result) keptByTest(n int) bool {
	kept := false
	for f := range nfacts {
		if f == factTest || f == factTestWhole || r.tier[n*nfacts+f] > tierMark {
			continue
		}
		at, ok := r.seedAt(n*nfacts + f)
		if !ok || r.seeds[at].kind != seedMark || !r.Test(r.seeds[at].node) {
			return false
		}
		kept = true
	}
	return kept
}

// inside reports whether no reference comes from outside the declaration's
// package, or, where module is set, whether one does and none from outside its
// module.
func (u *refUses) inside(module bool) bool {
	if module {
		return u.outside > 0 && u.outsideModule == 0
	}
	return u.outside == 0 && slices.ContainsFunc(u.sites, func(n int) bool { return n > 0 })
}

// resultDropped reports whether a call drops the result at index result, or
// every result where it is nil, and nothing reads it.
func (u *refUses) resultDropped(result *uint32) bool {
	at := func(use graph.Use) int { return u.sites[slices.Index(uses, use)] }
	reads, drops := at(graph.UseCall)+at(graph.UseOther), at(graph.UseDiscardResult)
	if result != nil {
		reads, drops = reads-u.dropped[*result], drops+u.dropped[*result]
	}
	return reads == 0 && drops > 0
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
