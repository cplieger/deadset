package core

import (
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// nameLiteral is the evidence row of a string that spells a declaration's name.
const nameLiteral = "name-literal"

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
		r.place(f, k.node, comps, of)
	}
	r.capComponents(out, shared, comps, of)
	r.capComponents(out, shared, ceiling, ceilingOf)
	keepShared(out, shared)
}

// place names the component finding f's node n falls in, whether n is one
// of its roots and whether the deletion is safe. A component holding only
// dependencies, which no dead code holds, is none: the finding's own.
func (r *Result) place(f *Finding, n int, comps []Component, of []int) {
	if of[n] < 0 || len(comps[of[n]].Members) == 0 {
		return
	}
	f.Component = of[n]
	cp := &comps[f.Component]
	f.Root = slices.Contains(cp.Roots, n)
	f.Deletable = cp.Deletable && !cp.Held && r.c.nodes[n].flags&flagGenerated == 0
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
// test-whole, which says how test code reads it, in the marked view.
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
		if c.str[d.key].Value == detailTarget && slices.ContainsFunc(r.tested(k, d.value), func(n int) bool { return own[n] }) {
			return true
		}
	}
	return false
}

// testUsed is confidence.20 and .21's set: each production node only tests
// use in a unit, a Go package or a TypeScript file, that no production
// declaration of reaches and none of whose declarations is exposed to
// outside programs, and each node of the subgraph a declaration of the set
// reaches or holds as its container. A file's own node and its import bindings are no declaration of
// it, and what a file holds is not reached through it; what its top-level
// code references, an edge with a use, is.
func (r *Result) testUsed(sg subgraph) []bool {
	own := make([]bool, r.n())
	held := map[int][]int{}
	for i := range r.nreal {
		if o := r.ownerOf(i); o >= 0 && sg.in[i] && r.declaration(o) {
			held[o] = append(held[o], i)
		}
	}
	queue := r.namedByTests(sg)
	for _, i := range queue {
		own[i] = sg.in[i]
	}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		for _, t := range slices.Concat(r.testUsedNext(i), held[i]) {
			if sg.in[t] && !r.Test(t) && !own[t] {
				own[t] = true
				queue = append(queue, t)
			}
		}
	}
	return own
}

// namedByTests is each production node of the subgraph test code names in a unit
// no production declaration of reaches, and each such file: one of whose
// declarations an exemption holds is evaluated and in no subgraph, and the test
// that loads it still runs its top level.
func (r *Result) namedByTests(sg subgraph) []int {
	reached := r.reachedUnits()
	var out []int
	for i := range r.n() {
		named := r.tier[i*nfacts+factTest] <= tierExemption || i < r.nreal && r.c.nodes[i].flags&flagTestNamed != 0
		if r.Test(i) || !named || reached[unitOf(r.Ref(i).Value)] {
			continue
		}
		if sg.in[i] || i < r.nreal && !r.declaration(i) {
			out = append(out, i)
		}
	}
	return out
}

// testUsedNext is each node testUsed's set passes on to from node i: every
// successor of a declaration, and what a file's top-level code references.
func (r *Result) testUsedNext(i int) []int {
	if i >= r.nreal {
		return nil
	}
	if r.declaration(i) {
		return r.csrTo[r.csrOff[i]:r.csrOff[i+1]]
	}
	var out []int
	for k := r.csrOff[i]; k < r.csrOff[i+1]; k++ {
		if e := &r.c.edges[r.csrAttr[k]]; !e.synthetic && e.use != "" {
			out = append(out, r.csrTo[k])
		}
	}
	return out
}

// reachedUnits is every unit production code reaches, one it only loads
// among them, or exposes to outside programs, by the unit's ref prefix. A file
// the compiler includes for what it declares to the whole program is loaded by
// no code.
func (r *Result) reachedUnits() map[string]bool {
	reached := map[string]bool{}
	for i := range r.nreal {
		loaded := r.c.str[r.c.nodes[i].kind].Value == "file" && r.seedOf(i*nfacts+factEvaluated) != "held-by-inclusion"
		if !r.Test(i) && (r.declaration(i) || loaded) && (r.reachesUnit(i) || r.exposed[i]) {
			reached[unitOf(r.Ref(i).Value)] = true
		}
	}
	return reached
}

// augmentation is the roots.md class of a global interface merged into one
// outside code declares: the outside declaration it stands for calls
// nothing of the file.
const augmentation = "global-augmentation"

// noCaller is each seed reason whose facts reach no unit: a global
// augmentation, every exemption class, which states a use the run sees no
// caller make, a declaration a type error skips, and what a Go package only
// tests reach runs or states itself.
var noCaller = func() map[string]bool {
	out := map[string]bool{augmentation: true, "type-error": true, "test-reached": true}
	for _, c := range vocab.ExemptionClasses() {
		out[string(c.Name)] = true
	}
	return out
}()

// reachesUnit reports whether node n holds a production fact in the
// unmarked view that a seed with a caller starts.
func (r *Result) reachesUnit(n int) bool {
	for f := range nfacts {
		if f == factTest || f == factTestWhole || r.tier[n*nfacts+f] > tierExemption {
			continue
		}
		if !noCaller[r.seedOf(n*nfacts+f)] {
			return true
		}
	}
	return false
}

// seedOf is the reason of the seed fact item x's predecessor chain starts
// at.
func (r *Result) seedOf(x int) string {
	if at, ok := r.seedAt(x); ok {
		return r.c.str[r.seeds[at].reason].Value
	}
	return ""
}

// seedAt is the seed fact item x's predecessor chain starts at.
func (r *Result) seedAt(x int) (int, bool) {
	return r.origin[x], r.pred[x] >= 0
}

// declaration reports whether node n is a declaration: its kind is one
// the vocabulary names a declaration, or one it does not name.
func (r *Result) declaration(n int) bool {
	subject, known := vocab.SubjectOf(r.c.str[r.c.nodes[n].kind].Value)
	return !known || subject == vocab.SubjectDeclaration
}

// unitOf is the unit a ref's declaration belongs to: its package for Go, its
// file for TypeScript, which is the ref before its fragment.
func unitOf(ref string) string {
	unit, _, _ := strings.Cut(ref, "#")
	return unit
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
		class = r.cappedAt(k, m, class)
	}
	if r.unreadCovers(k.node) {
		class = vocab.Possible
	}
	return class
}

// cappedAt is class lowered by the caps node m carries and those a binds
// endpoint sets on it, for candidate k about m's public ref.
func (r *Result) cappedAt(k *cand, m int, class vocab.Class) vocab.Class {
	c := r.c
	nd := &c.nodes[m]
	for _, cp := range c.caps[nd.capAt : nd.capAt+nd.capN] {
		// The literal is evidence against the finding that names it alone.
		if c.str[cp.row].Value == nameLiteral && k.spelling.details.NameLiteral == nil {
			continue
		}
		class = lower(class, vocab.Class(c.str[cp.class].Value))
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

// referenced is, per node, whether the reachability relation decides it: a
// front-end edge with a use points at it from production code, or from test
// code where it is test code no test reaches (finding.schema.json's
// relation; a requirement a container or a file states is no reference).
func (r *Result) referenced() []bool {
	out := make([]bool, r.n())
	for from := range r.csrOff[:len(r.csrOff)-1] {
		for k := r.csrOff[from]; k < r.csrOff[from+1]; k++ {
			t := r.csrTo[k]
			if e := &r.c.edges[r.csrAttr[k]]; !e.synthetic && e.use != "" && (!r.Test(from) || r.Test(t) && r.tier[t*nfacts+factTest] > tierMark) {
				out[t] = true
			}
		}
	}
	return out
}

// capRoots is confidence.25: a dead declaration, or one only tests use, some dead code references, in
// a language whose roots the analysis cannot see, is probable at most unless
// its roots are complete and no computed load is compiled with it. A
// dependency is found dead through its holders, so one of them some dead
// code references caps it.
func (r *Result) capRoots(k *cand, conf vocab.Class, hasIn []bool) vocab.Class {
	c := r.c
	complete, capped := c.rootsCap[c.frags[c.nodes[k.node].frag].language]
	if !capped || k.part != nil || !r.condHas(k, graph.OpDead) && !r.condHas(k, graph.OpTestOnly) {
		return conf
	}
	if r.dependency(k.node) && !r.heldByReferenced(k.node, hasIn) || !r.dependency(k.node) && !hasIn[k.node] {
		return conf
	}
	if complete && !r.computedLoad(c.nodes[k.node].frag) {
		return conf
	}
	return lower(conf, vocab.Probable)
}

// heldByReferenced reports whether a node with an edge into node n, one of
// its holders, is one some code references.
func (r *Result) heldByReferenced(n int, hasIn []bool) bool {
	for from := range r.nreal {
		if hasIn[from] && slices.Contains(r.csrTo[r.csrOff[from]:r.csrOff[from+1]], n) {
			return true
		}
	}
	return false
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
