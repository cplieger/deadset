package core

import (
	"cmp"
	"maps"
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// uses is every use, in graph.md's order; a use count's index is its place here.
var uses = graph.Uses()

// useCounts is how a ref's live in-edges use it, in one view: per use, per
// result index the live call in-edges that drop it while reading another,
// and how many in-edges, from a live source or a dead one, come from
// another package.
type useCounts struct {
	dropped map[uint32]int
	byUse   []int
	// written is byUse less the uses test code makes of production code,
	// which DS1301's no-use and has-use read: write-only is about what
	// production code does (finding.schema.json).
	written       []int
	outside       int
	outsideModule int
}

// useIndex is the use counts of every ref a condition reads, per view, and
// per view the nodes of those refs a live in-edge reaches themselves.
type useIndex struct {
	refs    map[int]*[2]useCounts
	reached [2]map[int]bool
}

// testOfDeadCode is DS1103's code, and detailTarget and detailSupport the
// details its candidate names each tested node and each test-support
// declaration by.
const (
	testOfDeadCode = string(vocab.TestOfDeadCode)
	detailTarget   = "target"
	detailSupport  = "support"
)

// views is the two views a condition is read in: unmarked, then marked.
var views = [2]uint8{tierExemption, tierMark}

// fired reports whether adjacency entry i is a use in the view: the source
// holds, at the view's tier or stronger, a fact the edge fires on other than
// held, and every fact its when names, and each declaration its with names is
// live there. A held source counts no use, so a
// question's hold never makes a candidate look referenced. A library's
// published API uses what it references, as an outside caller reaches it.
func (r *Result) fired(src, i int, limit uint8) bool {
	e := &r.c.edges[r.csrAttr[i]]
	if r.withTier(src, i) > limit {
		return false
	}
	if r.apiReach(src, e) {
		return true
	}
	for w := range nfacts {
		if e.when.has(w) && r.tier[src*nfacts+w] > limit {
			return false
		}
	}
	for f := range nfacts {
		if f != factHeld && e.fires.has(f) && (e.when == 0 || e.when.has(f)) && r.tier[src*nfacts+f] <= limit {
			return true
		}
	}
	return false
}

// apiReach reports whether edge e leaves a node a hypothetical root names
// and fires from what an outside caller of the API gives it.
func (r *Result) apiReach(src int, e *edge) bool {
	return src < r.nreal && r.exposed[src] && !e.synthetic && callerFires(e)
}

// callerFacts are the facts an outside caller of a published API gives what
// it calls: it reaches it and uses its value.
var callerFacts = factSet(1<<factReached | 1<<factUsed)

// callerFires reports whether edge e fires from a node an outside caller
// holds: on reached or used, waiting on no other fact.
func callerFires(e *edge) bool {
	return e.fires&callerFacts != 0 && e.when&^callerFacts == 0
}

// counts is the use counts of every ref in need, per view, from the edges
// the front ends wrote: a synthetic link is no use. Counts are per ref, so
// a use of any occurrence counts for all of them.
func (r *Result) counts(need map[int]bool) *useIndex {
	out := &useIndex{refs: map[int]*[2]useCounts{}, reached: [2]map[int]bool{{}, {}}}
	if len(need) == 0 {
		return out
	}
	for src := range r.n() {
		for i := r.csrOff[src]; i < r.csrOff[src+1]; i++ {
			if !r.closed(src, i) {
				r.countEntry(src, i, need, out)
			}
		}
	}
	return out
}

// countEntry adds adjacency entry i, from src, to its target ref's counts in
// each view it fires in.
func (r *Result) countEntry(src, i int, need map[int]bool, out *useIndex) {
	e := &r.c.edges[r.csrAttr[i]]
	to := r.csrTo[i]
	if e.synthetic || e.use == "" || to >= r.nreal || !need[r.refOf[to]] {
		return
	}
	c := out.refs[r.refOf[to]]
	if c == nil {
		c = &[2]useCounts{{byUse: make([]int, len(uses)), written: make([]int, len(uses))}, {byUse: make([]int, len(uses)), written: make([]int, len(uses))}}
		out.refs[r.refOf[to]] = c
	}
	for v, limit := range views {
		if src < r.nreal && r.otherPackage(src, to) {
			c[v].outside++
		}
		if src < r.nreal && r.otherModule(src, to) {
			c[v].outsideModule++
		}
		if !r.fired(src, i, limit) {
			continue
		}
		out.reached[v][to] = true
		c[v].byUse[slices.Index(uses, e.use)]++
		if src >= r.nreal || !r.Test(src) || r.Test(to) {
			c[v].written[slices.Index(uses, e.use)]++
		}
		c[v].drop(e.discards)
	}
}

// otherPackage reports whether a and b belong to different packages of one
// language, or to different languages.
func (r *Result) otherPackage(a, b int) bool {
	fa, fb := &r.c.frags[r.c.nodes[a].frag], &r.c.frags[r.c.nodes[b].frag]
	return fa.language != fb.language || fa.pkg != fb.pkg
}

// Finding is one candidate and whether each view publishes it.
type Finding struct {
	Part *graph.Span
	Code string
	Path string
	// Class and Confidence are a published finding's reachability class and
	// its confidence after every cap.
	Class, Confidence vocab.Class
	// Shared is the confidence the other members of its component read: its
	// Confidence before a test-only possible of its own (confidence.22).
	Shared vocab.Class
	Ref    graph.Str
	// Spelling is how the candidate's front end spells its finding.
	Spelling  Spelling
	Candidate int
	Node      int
	// Component is the deletion component of a published declaration
	// finding's subject, or -1; Root reports a root member of it.
	Component int
	Line      uint32
	Column    uint32
	// Published is the unmarked view's answer: every predicate holds.
	Published bool
	// Marked is the marked view's answer: a mark binding the candidate, or
	// one holding its subject, withholds it there.
	Marked bool
	Root   bool
	// Falls reports a member whose container's finding stands for its own.
	Falls bool
	// Referenced reports an edge from another node that uses the subject:
	// only dead code or tests reach it, where Published holds.
	Referenced bool
	// TestOnly reports a subject only test code uses in the marked view.
	TestOnly bool
	// Deletable is false for a part, for a generated declaration, and for a
	// member of a held component, of one a hazard vetoes, or of one a together
	// edge links to a live node.
	Deletable bool
	// UnseenReader reports a write-only finding about a field a reader the
	// analysis does not see may read, which no report holds.
	UnseenReader bool
	// Folded reports a candidate another finding stands for: the same code
	// about the same subject at the same site, read in another configuration.
	Folded bool
}

// Spelling is a finding's words as its front end states them (graph.md
// "Findings").
type Spelling struct {
	Exported      *bool
	Kind          string
	Name, Message string
	// Referenced is the sentence about a subject only dead code or tests
	// reference, where it differs from Message.
	Referenced string
	// Parent is the public ref of the declaration the subject is a member
	// of, where the front end states one.
	Parent  string
	Details graph.FindingDetails
	EndLine uint32
}

// Findings decides every candidate in both views, in candidate order.
func (r *Result) Findings() []Finding {
	c := r.c
	counts := r.counts(r.counted())
	complete := r.completeLanguages()
	bound := r.markBound()
	refs := r.references()
	out := make([]Finding, len(c.cands))
	for i := range c.cands {
		k := &c.cands[i]
		f := r.finding(i)
		if r.byReferences(k) {
			// What records keep live is counted before a record withholds the
			// finding, so the one that does is in effect.
			f.Published = r.holdsByReferences(k, refs, complete)
			f.Falls = f.Published && r.fallsWithOwner(k)
			f.Marked = f.Published && !bound[i] && !f.Falls && !r.keptByTest(k.node)
			out[i] = f
			continue
		}
		f.Published = r.holds(k, 0, counts, complete)
		f.Falls = f.Published && r.fallsWithOwner(k)
		f.Marked = f.Published && !bound[i] && r.holds(k, 1, counts, complete) && !f.Falls
		out[i] = f
	}
	referenced := r.referenced()
	for i := range out {
		n := out[i].Node
		out[i].Referenced = referenced[n]
		out[i].TestOnly = r.testOnly(r.fate(n), tierMark)
	}
	r.testsOfDeadCode(out)
	r.usedByDeadTests(out)
	r.narrowingYields(out)
	heads := r.fold(out)
	restore := setAside(out)
	r.confidence(out)
	r.capTestRead(out, refs)
	restore()
	for i, h := range heads {
		if h != i {
			out[h].Class, out[h].Confidence = lower(out[h].Class, out[i].Class), lower(out[h].Confidence, out[i].Confidence)
			out[h].Shared = lower(out[h].Shared, out[i].Shared)
			// A declaration one platform's owner keeps is deleted by itself.
			out[h].Root = out[h].Root || out[i].Root && out[i].Component == out[h].Component
		}
	}
	return out
}

// setAside takes each finding no report holds out of what lowers others'
// confidence, until restore gives it back at the class possible.
func setAside(out []Finding) (restore func()) {
	published := make([]bool, len(out))
	for i := range out {
		if f := &out[i]; f.UnseenReader {
			published[i], f.Published = f.Published, false
		}
	}
	return func() {
		for i := range out {
			if f := &out[i]; f.UnseenReader {
				f.Published, f.Class, f.Confidence = published[i], vocab.Possible, vocab.Possible
			}
		}
	}
}

// counted is every ref a candidate's use predicate reads the counts of, none of one
// judged by references.
func (r *Result) counted() map[int]bool {
	c := r.c
	need := map[int]bool{}
	for i := range c.cands {
		for _, p := range c.conds[c.cands[i].condAt : c.cands[i].condAt+c.cands[i].condN] {
			if !p.References && slices.Contains(useOps, p.Op) {
				need[r.refOf[c.cands[i].node]] = true
			}
		}
	}
	return need
}

// finding is candidate i's finding before either view decides it: its
// subject, site and spelling.
func (r *Result) finding(i int) Finding {
	c := r.c
	k := &c.cands[i]
	f := Finding{
		Candidate: i, Node: k.node, Code: c.str[k.code].Value, Ref: r.Ref(k.node),
		Path: c.str[k.sitePath].Value, Line: k.site.Line, Column: k.site.Column, Part: k.part,
		Spelling: Spelling{
			Exported: k.spelling.exported, Details: k.spelling.details, Kind: k.spelling.kind,
			Name: c.str[k.spelling.name].Value, Message: c.str[k.spelling.message].Value, EndLine: k.spelling.endLine,
		},
	}
	f.UnseenReader = r.flagged(k, "unseen-reader")
	if k.spelling.parent >= 0 {
		f.Spelling.Parent = c.str[k.spelling.parent].Value
	}
	if k.spelling.referenced >= 0 {
		f.Spelling.Referenced = c.str[k.spelling.referenced].Value
	}
	return f
}

// fold makes the first of the candidates of one code about one subject at
// one site, the occurrences of a declaration several configurations read,
// stand for the others: each view publishes it only where it publishes
// every occurrence, at the lowest confidence any of them reads. It returns
// each candidate's head. Two declarations a line directive renders at one
// site are told apart by where their nodes are written.
func (r *Result) fold(out []Finding) []int {
	type site struct {
		code, ref, path string
		line, column    uint32
		written         span
	}
	first := map[site]int{}
	heads := make([]int, len(out))
	for i := range out {
		f := &out[i]
		key := site{f.Code, cmp.Or(r.PartRef(f.Candidate), f.Ref.Value), f.Path, f.Line, f.Column, r.writtenAt(r.c.cands[f.Candidate].node)}
		h, ok := first[key]
		if !ok {
			first[key], heads[i] = i, i
			continue
		}
		heads[i], f.Folded = h, true
		out[h].Published = out[h].Published && f.Published
		out[h].Marked = out[h].Marked && f.Marked
	}
	return heads
}

// writtenAt is node n's first span, where its declaration is written, and
// the zero span for a node with none.
func (r *Result) writtenAt(n int) span {
	if nd := &r.c.nodes[n]; nd.spanN > 0 {
		return r.c.spans[nd.spanAt]
	}
	return span{}
}

// testsOfDeadCode withholds, in each view that publishes a DS1103 finding,
// the node's dead-code findings and its parts' findings: the test of dead
// code stands for them. A test one of whose targets a question or a lost
// reading holds waits on that answer, so the view withholds the same.
func (r *Result) testsOfDeadCode(out []Finding) {
	published, marked := map[int]bool{}, map[int]bool{}
	for i := range out {
		if out[i].Code == testOfDeadCode {
			k := &r.c.cands[out[i].Candidate]
			published[out[i].Node] = published[out[i].Node] || out[i].Published || r.targetAsked(k, tierExemption)
			marked[out[i].Node] = marked[out[i].Node] || out[i].Marked || r.targetAsked(k, tierMark)
		}
	}
	for i := range out {
		f := &out[i]
		if f.Code == testOfDeadCode || (f.Part == nil && !r.deadCode(f.Candidate)) {
			continue
		}
		f.Published = f.Published && !published[f.Node]
		f.Marked = f.Marked && !marked[f.Node]
	}
}

// usedByDeadTests moves a test-only finding to the code its declaration has
// where nothing uses it: a deprecated one's always (kinds.json's DS1104), and
// one's dead production code references, unless a test that is no test of dead
// code references it too (DS1102), since the tests that do fall with it.
func (r *Result) usedByDeadTests(out []Finding) {
	dead, ofDead := map[int]int{}, map[int]bool{}
	for i := range out {
		switch {
		case out[i].Code == testOfDeadCode:
			ofDead[out[i].Node] = ofDead[out[i].Node] || out[i].Published
		case r.deadCode(i):
			dead[out[i].Node] = i
		}
	}
	byCode, byTests := r.referencedBy(ofDead)
	for i := range out {
		f := &out[i]
		at, ok := dead[f.Node]
		if !ok || !f.Published || f.Code != string(vocab.TestOnlyUse) {
			continue
		}
		if out[at].Code != string(vocab.DeprecatedUnused) && (!byCode[f.Node] || byTests[f.Node]) {
			continue
		}
		out[at].Published, out[at].Marked = f.Published, f.Marked
		f.Published, f.Marked = false, false
	}
}

// referencedBy is every declaration production code references, and every one
// test code outside tests does that a test reaches, each apart from what a
// declaration references of its own.
func (r *Result) referencedBy(tests map[int]bool) (byCode, byTests []bool) {
	byCode, byTests = make([]bool, r.n()), make([]bool, r.n())
	for src := range r.n() {
		if tests[src] || r.Test(src) && r.tier[src*nfacts+factTest] == none {
			continue
		}
		by := byCode
		if r.Test(src) {
			by = byTests
		}
		for k := r.csrOff[src]; k < r.csrOff[src+1]; k++ {
			if e, to := &r.c.edges[r.csrAttr[k]], r.csrTo[k]; !e.synthetic && e.use != "" && r.refOf[src] != r.refOf[to] && !r.closed(src, k) {
				by[to] = true
			}
		}
	}
	return r.perDeclaration(byCode), r.perDeclaration(byTests)
}

// deadCode reports whether candidate i's condition is dead alone.
func (r *Result) deadCode(i int) bool {
	k := &r.c.cands[i]
	return k.condN == 1 && r.c.conds[k.condAt].Op == graph.OpDead
}

// fallsWithOwner reports whether a declaration candidate's node has a
// reportable owner that, in the marked view, is dead or, outside test code,
// holds no production fact: the member falls with its container, whose
// finding stands for it. The unmarked view judges it alone, so a record
// that binds it is not stale. A declaration several configurations read falls
// where each of its nodes does.
func (r *Result) fallsWithOwner(k *cand) bool {
	return k.part == nil && !slices.ContainsFunc(r.standFor(k.node), func(n int) bool {
		o := r.ownerOf(n)
		return o < 0 || r.c.nodes[o].flags&flagReportable == 0 ||
			!r.dead(o, tierMark) && (r.Test(o) || r.production(r.fate(o), tierMark))
	})
}

// perDeclaration is set with every node of a declaration in it where one is.
func (r *Result) perDeclaration(set []bool) []bool {
	out := slices.Clone(set)
	for n, rn := range r.refNode {
		if rn >= 0 && set[n] {
			out[rn] = true
		}
	}
	for n, rn := range r.refNode {
		out[n] = out[n] || rn >= 0 && out[rn]
	}
	return out
}

// standFor is every node that stands for node n's declaration.
func (r *Result) standFor(n int) []int {
	if r.refNode[n] < 0 {
		return []int{n}
	}
	var out []int
	for _, m := range r.refIndex[r.refOf[n]] {
		if r.refNode[m] == r.refNode[n] {
			out = append(out, m)
		}
	}
	return out
}

// markBound is every candidate a mark withholds in the marked view: the
// candidates a part mark binds, and each candidate of a code an exact mark
// names (every code when it names none) whose subject the mark binds or
// whose finding the ref of a node it binds names: a declaration a function
// body makes is reported under its enclosing declaration's ref.
func (r *Result) markBound() map[int]bool {
	bound := map[int]bool{}
	for _, each := range r.boundByMark() {
		for _, k := range each {
			bound[k] = true
		}
	}
	return bound
}

// boundByMark is, per mark in mark order, the candidates it withholds in the
// marked view ([Result.markBound]), in candidate order.
func (r *Result) boundByMark() [][]int {
	c := r.c
	byNode, named := map[int][]int{}, map[int][]int{}
	for i := range c.cands {
		byNode[c.cands[i].node] = append(byNode[c.cands[i].node], i)
		if k := &c.cands[i]; k.part == nil {
			for _, d := range c.details[k.detailAt : k.detailAt+k.detailN] {
				if c.str[d.key].Value == detailRef {
					named[d.value] = append(named[d.value], i)
				}
			}
		}
	}
	out := make([][]int, len(c.marks))
	for i := range c.marks {
		m := &c.marks[i]
		bound := map[int]bool{}
		for _, k := range c.ints[m.candsAt : m.candsAt+m.candsN] {
			bound[k] = true
		}
		if m.exact {
			r.bindExact(m, byNode, named, bound)
		}
		out[i] = slices.Sorted(maps.Keys(bound))
	}
	return out
}

// bindExact adds to bound each candidate of exact mark m's codes on the
// nodes it binds, or, for a front end's mark, named by its ref detail by one
// of their refs; a host record names those by its path ([Result.recordNamed]).
func (r *Result) bindExact(m *mark, byNode, named map[int][]int, bound map[int]bool) {
	c := r.c
	codes := c.ints[m.codesAt : m.codesAt+m.codesN]
	for _, n := range c.ints[m.nodesAt : m.nodesAt+m.nodesN] {
		byRef := named[c.nodes[n].ref]
		if m.record >= 0 {
			byRef = nil
		}
		for _, k := range slices.Concat(byNode[n], byRef) {
			if len(codes) == 0 || slices.Contains(codes, c.cands[k].code) {
				bound[k] = true
			}
		}
	}
}

// completeLanguages is each language every reading of which, declared
// consumers included, was loaded or complete and empty.
func (r *Result) completeLanguages() map[int]bool {
	out := map[int]bool{}
	for _, f := range r.c.frags {
		out[f.language] = true
	}
	for _, rd := range r.readings() {
		if rd.state != graph.StateLoaded && rd.state != graph.StateEmpty {
			out[rd.language] = false
		}
	}
	return out
}

// otherModule reports whether a and b belong to different modules of one
// language, or to different languages; a fragment that names no module is a
// module of its own package.
func (r *Result) otherModule(a, b int) bool {
	fa, fb := &r.c.frags[r.c.nodes[a].frag], &r.c.frags[r.c.nodes[b].frag]
	if fa.language != fb.language {
		return true
	}
	if r.c.str[fa.module].Value == "" || r.c.str[fb.module].Value == "" {
		return fa.pkg != fb.pkg
	}
	return fa.module != fb.module
}

// useOps is every predicate over a subject's uses.
var useOps = []graph.Op{graph.OpNoUse, graph.OpHasUse, graph.OpNoOutsideUse, graph.OpResultsDiscarded}

// pairedSide reports whether n or a container of it is an edges-file side.
// The other language uses the pair and its members by names the core cannot
// match across languages, so no use predicate holds of them.
func (r *Result) pairedSide(n int) bool {
	for at := n; at >= 0; at = r.ownerOf(at) {
		if r.paired[at] {
			return true
		}
	}
	return false
}

// holds reports whether every predicate of candidate k's condition holds in
// view v.
func (r *Result) holds(k *cand, v int, counts *useIndex, complete map[int]bool) bool {
	uc := useCounts{byUse: make([]int, len(uses)), written: make([]int, len(uses))}
	if p := counts.refs[r.refOf[k.node]]; p != nil {
		uc = p[v]
	}
	paired := r.pairedSide(k.node)
	for _, p := range r.c.conds[k.condAt : k.condAt+k.condN] {
		if paired && p.Op != graph.OpHasUse && slices.Contains(useOps, p.Op) {
			return false
		}
		if !r.predicate(k, &p, views[v], &uc, complete) {
			return false
		}
		if p.Op == graph.OpNoOutsideUse && !counts.reached[v][k.node] {
			return false
		}
	}
	return true
}

// holdsByReferences reports whether every predicate of candidate k, judged by
// references, holds.
func (r *Result) holdsByReferences(k *cand, refs *refIndex, complete map[int]bool) bool {
	paired := r.pairedSide(k.node)
	for _, p := range r.c.conds[k.condAt : k.condAt+k.condN] {
		switch {
		case p.Op == graph.OpCallersComplete:
			// The front end sends no such candidate where a program it does not
			// see may call the function.
			if !complete[r.c.frags[r.c.nodes[k.node].frag].language] {
				return false
			}
			continue
		case !slices.Contains(useOps, p.Op):
			if !r.predicate(k, &p, tierMark, nil, complete) {
				return false
			}
			continue
		}
		if paired && p.Op != graph.OpHasUse || !r.referencePredicate(k, &p, refs) {
			return false
		}
	}
	return true
}

// predicate reports whether p holds for candidate k in the view of limit,
// with uc the subject ref's use counts in that view.
func (r *Result) predicate(k *cand, p *graph.Predicate, limit uint8, uc *useCounts, complete map[int]bool) bool {
	c := r.c
	switch p.Op {
	case graph.OpDead:
		if c.str[k.code].Value == testOfDeadCode {
			return r.targetsDead(k, limit)
		}
		return r.dead(k.node, limit)
	case graph.OpTestOnly:
		if c.str[k.code].Value == testOfDeadCode {
			return !r.production(k.node, limit)
		}
		return !r.Test(k.node) && r.testOnly(k.node, limit)
	case graph.OpNoUse, graph.OpHasUse, graph.OpNoOutsideUse, graph.OpResultsDiscarded:
		return r.usePredicate(k, p, limit, uc)
	case graph.OpCallersComplete:
		return !r.exposedRef(k.node) && complete[c.frags[c.nodes[k.node].frag].language]
	case graph.OpAlways:
		return !r.Test(k.node) || !r.dead(k.node, limit)
	default:
		return true
	}
}

// usePredicate reports whether a predicate over the subject's uses holds.
// Code the analysis does not see may use the subject in any way, so only
// has-use holds of a subject that holds used.
func (r *Result) usePredicate(k *cand, p *graph.Predicate, limit uint8, uc *useCounts) bool {
	if p.Op == graph.OpHasUse {
		return uc.writes(p.Uses) > 0
	}
	if r.unseenUse(k.node, limit) || r.asked(k.node, limit) {
		return false
	}
	switch p.Op {
	case graph.OpNoUse:
		return uc.writes(p.Uses) == 0 && r.production(r.fate(k.node), limit)
	case graph.OpNoOutsideUse:
		outside := uc.outside
		if p.Module {
			// At module scope another package of the module uses the node;
			// one only its own package uses is package scope's.
			if uc.outside == 0 {
				return false
			}
			outside = uc.outsideModule
		}
		// Test code that tests reach is live in the run counting test references.
		return outside == 0 && !r.dead(k.node, limit) && (r.Test(k.node) || !r.testOnly(k.node, limit))
	default:
		reads, drops := uc.count([]graph.Use{graph.UseCall, graph.UseOther}), uc.count([]graph.Use{graph.UseDiscardResult})
		if p.Result != nil {
			reads, drops = reads-uc.dropped[*p.Result], drops+uc.dropped[*p.Result]
		}
		return reads == 0 && drops > 0 && r.flagged(k, "signature-free")
	}
}

// unseenUse reports whether n's ref holds used in the view: code the
// analysis does not see uses it, in any way and from anywhere.
func (r *Result) unseenUse(n int, limit uint8) bool {
	return r.tier[r.fate(n)*nfacts+factUsed] <= limit
}

// asked reports whether a question or a lost reading holds n's ref in the
// view: its answer could be a use, so no use predicate but has-use holds.
func (r *Result) asked(n int, limit uint8) bool {
	return r.tier[r.fate(n)*nfacts+factHeld] <= limit
}

// drop counts one live call in-edge dropping each result index of discards.
func (uc *useCounts) drop(discards []uint32) {
	for _, d := range discards {
		if uc.dropped == nil {
			uc.dropped = map[uint32]int{}
		}
		uc.dropped[d]++
	}
}

// count is the number of live in-edges with a use in us.
func (uc *useCounts) count(us []graph.Use) int {
	var n int
	for _, u := range us {
		n += uc.byUse[slices.Index(uses, u)]
	}
	return n
}

// writes is count over the uses DS1301 reads.
func (uc *useCounts) writes(us []graph.Use) int {
	var n int
	for _, u := range us {
		n += uc.written[slices.Index(uses, u)]
	}
	return n
}

// targetsDead reports whether a DS1103 candidate's test tests a target, none
// of its targets is live and no test-support declaration it names counts as one.
func (r *Result) targetsDead(k *cand, limit uint8) bool {
	if r.liveTarget(k, limit) {
		return false
	}
	c := r.c
	found := false
	for _, d := range c.details[k.detailAt : k.detailAt+k.detailN] {
		switch c.str[d.key].Value {
		case detailTarget:
			found = true
		case detailSupport:
			// Test-support code holds a production fact only from a configured root,
			// which takes it out of test-support code (tests.1): it is a live target.
			if r.anyProduction(r.tested(k, d.value), limit) || r.liveSupport(limit)[d.value] {
				return false
			}
		}
	}
	return found
}

// tested is every node of ref DS1103 candidate k's test tests: each one the
// test's declaration references, since a platform's test calls the declaration
// its own platform compiles, and every node of ref where it references none.
func (r *Result) tested(k *cand, ref int) []int {
	var out []int
	for _, n := range r.standFor(k.node) {
		for _, to := range r.csrTo[r.csrOff[n]:r.csrOff[n+1]] {
			if to < r.nreal && r.refOf[to] == ref {
				out = append(out, to)
			}
		}
	}
	if out == nil {
		return r.refIndex[ref]
	}
	return out
}

// anyProduction reports whether the declaration of one of ns holds a
// production fact in the view.
func (r *Result) anyProduction(ns []int, limit uint8) bool {
	return slices.ContainsFunc(ns, func(n int) bool { return r.production(r.fate(n), limit) })
}

// targetAsked reports whether a question or a lost reading holds, in the
// view, a node one of DS1103 candidate k's targets names.
func (r *Result) targetAsked(k *cand, limit uint8) bool {
	c := r.c
	for _, d := range c.details[k.detailAt : k.detailAt+k.detailN] {
		if c.str[d.key].Value != detailTarget {
			continue
		}
		for _, n := range r.tested(k, d.value) {
			if r.asked(n, limit) {
				return true
			}
		}
	}
	return false
}

// liveSupport is the ref of each test-support declaration a test with a live target
// names, in the view: the shared declaration then counts as a live target of every
// test naming it.
func (r *Result) liveSupport(limit uint8) map[int]bool {
	refs, known := r.supported[limit]
	if known {
		return refs
	}
	c := r.c
	refs = map[int]bool{}
	for i := range c.cands {
		k := &c.cands[i]
		if c.str[k.code].Value != testOfDeadCode || !r.liveTarget(k, limit) {
			continue
		}
		for _, d := range c.details[k.detailAt : k.detailAt+k.detailN] {
			if c.str[d.key].Value == detailSupport {
				refs[d.value] = true
			}
		}
	}
	r.supported[limit] = refs
	return refs
}

// hasDetail reports whether candidate k carries the detail key with value.
func (r *Result) hasDetail(k *cand, key string, value int) bool {
	c := r.c
	for _, d := range c.details[k.detailAt : k.detailAt+k.detailN] {
		if c.str[d.key].Value == key && d.value == value {
			return true
		}
	}
	return false
}

// liveTarget reports whether a DS1103 candidate names a live target: one that
// holds a production fact in the view, or a library's exposed surface, which
// outside programs may call. A target no node carries is not known dead.
func (r *Result) liveTarget(k *cand, limit uint8) bool {
	c := r.c
	return slices.ContainsFunc(c.details[k.detailAt:k.detailAt+k.detailN], func(d detail) bool {
		if c.str[d.key].Value != detailTarget {
			return false
		}
		ns := r.tested(k, d.value)
		return len(ns) == 0 || r.anyProduction(ns, limit) || r.exposedRef(ns[0])
	})
}

// detail is the value of candidate k's detail key, or the empty string.
func (r *Result) detail(k *cand, key string) string {
	c := r.c
	for _, d := range c.details[k.detailAt : k.detailAt+k.detailN] {
		if c.str[d.key].Value == key {
			return c.str[d.value].Value
		}
	}
	return ""
}

// exposedRef reports whether a library root names any node carrying n's ref.
func (r *Result) exposedRef(n int) bool {
	for _, m := range r.refIndex[r.refOf[n]] {
		if r.exposed[m] {
			return true
		}
	}
	return false
}
