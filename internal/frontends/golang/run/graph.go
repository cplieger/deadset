package run

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/exempt"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/exhaust"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/findings"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/matrix"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/graph"
	core "github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// The strings the Go front end's graph names its reasons and rows by.
const (
	goLanguage       = "go"
	frontEndName     = "deadset-go"
	reasonReference  = "reference"
	reasonConsumer   = "consumer"
	reasonUncalled   = "uncalled-interface-method"
	reasonSuppressed = "inline-suppression"
	rowUnseen        = "unseen"
	rowFilled        = "filled"
	rowNameLiteral   = "name-literal"
	generatedClass   = "generated-file"
	reasonBinding    = "binding"
	reasonSchemaRead = "schema-read"
	protoProtocol    = "proto"
	classObscured    = "obscured"
	classLeftOut     = "left-out"
	reasonTypeError  = "type-error"
	reasonAssertion  = "satisfaction-assertion"
	// reasonTestReference roots what test code names outside a test file
	// with test, whether or not a test reaches the declaration naming it, so
	// test-support code any test code references stays live.
	reasonTestReference = "test-reference"
	// reasonTestReached is the reason of what a package only tests reach runs
	// or states itself, an init or a blank declaration.
	reasonTestReached = "test-reached"
)

// Emit writes the run's graph to sink beside the report: one fragment per
// package under each configuration that compiles it, one empty fragment per
// loaded consumer, then the coverage and End.
func (f *Findings) Emit(sink graph.Sink) error {
	return refused(f.mark, f.emit(sink))
}

func (f *Findings) emit(sink graph.Sink) error {
	e := newEmission(f)
	if err := e.readModules(); err != nil {
		return err
	}
	if err := e.collect(); err != nil {
		return err
	}
	for _, k := range e.order() {
		if err := e.fragment(sink, e.frags[k]); err != nil {
			return err
		}
	}
	coverage := e.coverage()
	sent, err := e.artifacts(sink)
	if err != nil {
		return err
	}
	if sent {
		coverage = append(coverage, graph.CoverageEntry{Subject: graph.Text(artifactsPackage), Configuration: graph.Bytes(e.f.Configurations[0].ID), State: graph.StateLoaded})
	}
	if err := sink.Coverage(0, 1, coverage); err != nil {
		return err
	}
	return f.report(sink)
}

// report sends the front end's report items, then End.
func (f *Findings) report(sink graph.Sink) error {
	items, err := f.reportItems()
	if err != nil {
		return err
	}
	for i := range items {
		if err := sink.Report(&items[i]); err != nil {
			return err
		}
	}
	return sink.End()
}

// fragKey is one fragment: a package, or a loaded consumer, under one
// configuration.
type fragKey struct {
	pkg      string
	config   int
	consumer bool
}

// fragOut is one fragment's records before they are sent.
type fragOut struct {
	local   map[int]uint32
	caps    map[int][]graph.Cap
	seen    map[string]bool
	names   names
	symbols []int // places in Merged.Symbols, in local id order once sorted
	edges   []graph.Edge
	roots   []graph.Root
	marks   []graph.Mark
	parts   []partMark
	asserts []assertMark
	unread  []graph.Unread
	asked   []graph.Question
	key     fragKey
}

// names is one fragment's string table.
type names struct {
	at    map[graph.Str]graph.Name
	table []graph.Str
}

func (n *names) of(s string) graph.Name {
	str := graph.Bytes(s)
	if i, ok := n.at[str]; ok {
		return i
	}
	if n.at == nil {
		n.at = map[graph.Str]graph.Name{}
	}
	n.table = append(n.table, str)
	n.at[str] = graph.Name(len(n.table) - 1) //nolint:gosec // a table never nears 2^31 strings
	return n.at[str]
}

// emission is one run's graph as it is assembled. Its m is the merged
// matrix with the constants and types function bodies declare added to its
// declarations.
type emission struct {
	f *Findings
	m *matrix.Merged
	// localMessage is the message of each local declaration's finding.
	localMessage map[inventory.SymbolID]string
	frags        map[fragKey]*fragOut
	generated    map[string]bool
	digests      map[string]string
	listings     map[string]string
	ids          map[inventory.SymbolID]int
	tested       map[inventory.SymbolID][]string
	supports     map[inventory.SymbolID][]string
	bound        [][]facts.Binding
	capped       []map[inventory.SymbolID]facts.Cap
	reads        [][]facts.SchemaRead
	unseenBy     []unseenCode
	modules      []string
	nconfig      int
}

// readModules reads the path of every module of the target.
func (e *emission) readModules() error {
	modules, err := e.f.moduleFiles()
	for i := range modules {
		e.modules = append(e.modules, modules[i].Path)
	}
	return err
}

// moduleOf is the path of the module of the target that holds package pkg:
// the longest module path pkg is or lies below, empty for none.
func (e *emission) moduleOf(pkg string) string {
	held := ""
	for _, m := range e.modules {
		if _, under := scope.UnderName(m, pkg); under && len(m) > len(held) {
			held = m
		}
	}
	return held
}

// unseenCode is the code one configuration's load does not read, by
// target-relative directory: directories it sees only part of and the
// packages of the target a package it leaves out reaches. A command it cannot
// list writes no unread record: the class of each declaration that command
// may name is possible already ([findings.Unseen]), and the rest keep theirs.
type unseenCode struct {
	obscured []string
	reached  []load.PackageID
}

func newEmission(f *Findings) *emission {
	m := *f.Merged
	m.Symbols = slices.Clip(m.Symbols)
	local := make(map[inventory.SymbolID]string, len(f.Result.Locals))
	for i := range f.Result.Locals {
		m.Symbols = append(m.Symbols, f.Result.Locals[i].Symbol)
		local[f.Result.Locals[i].Symbol.ID] = f.Result.Locals[i].Message
	}
	e := &emission{
		f: f, m: &m, localMessage: local, frags: map[fragKey]*fragOut{}, generated: map[string]bool{}, digests: map[string]string{}, listings: map[string]string{},
		ids: make(map[inventory.SymbolID]int, len(m.Symbols)), nconfig: len(f.Configurations),
	}
	for i := range m.Symbols {
		e.ids[m.Symbols[i].ID] = i
	}
	return e
}

// pkgOf is the package a symbol's fragment is keyed by.
func pkgOf(s *inventory.Symbol) string { return cmp.Or(s.PkgPath, ".") }

// refOf is the public ref a symbol's node carries. A blank declaration
// and a declaration a function body makes share their container's ref, so
// each carries its own identity instead: one ref, one fate would otherwise
// hold the container live through it.
func refOf(s *inventory.Symbol) string {
	if s.Blank || s.Local {
		return string(s.ID)
	}
	return s.Ref
}

// configs is every configuration of the matrix a symbol exists in.
func (e *emission) configs(s *inventory.Symbol) []int {
	var out []int
	for _, c := range s.Configs.Indexes() {
		if c < e.nconfig {
			out = append(out, c)
		}
	}
	return out
}

func (e *emission) frag(k fragKey) *fragOut {
	fo := e.frags[k]
	if fo == nil {
		fo = &fragOut{key: k, local: map[int]uint32{}, caps: map[int][]graph.Cap{}, seen: map[string]bool{}}
		e.frags[k] = fo
	}
	return fo
}

// at is the fragment and place of a symbol under configuration c, or nil.
func (e *emission) at(id inventory.SymbolID, c int) (fo *fragOut, place int) {
	i, ok := e.ids[id]
	if !ok || !e.m.Symbols[i].Configs.Has(c) {
		return nil, 0
	}
	return e.frags[fragKey{pkg: pkgOf(&e.m.Symbols[i]), config: c}], i
}

func (e *emission) collect() error {
	for i := range e.f.loads.Len() {
		one, err := e.f.loads.At(i)
		if err != nil {
			return err
		}
		generated := one.Facts.Generated()
		for i := range generated {
			e.generated[generated[i].Path] = true
		}
		e.bound = append(e.bound, one.Facts.Bindings())
		e.capped = append(e.capped, one.Facts.Caps())
		e.reads = append(e.reads, one.Facts.SchemaReads())
		e.unseenBy = append(e.unseenBy, unseenOf(one.Result, scope.RootOf(e.f.Root)))
	}
	m := e.m
	for i := range m.Symbols {
		for _, c := range e.configs(&m.Symbols[i]) {
			fo := e.frag(fragKey{pkg: pkgOf(&m.Symbols[i]), config: c})
			fo.symbols = append(fo.symbols, i)
		}
	}
	for _, consumer := range e.f.consumers().Loaded {
		for c := range e.nconfig {
			e.frag(fragKey{pkg: consumer, config: c, consumer: true})
		}
	}
	for _, fo := range e.frags {
		e.number(fo)
	}
	e.references()
	e.schemaReads()
	e.rootsOf()
	e.exemptions()
	e.capsOf()
	e.marksOf()
	e.bindings()
	e.unreadOf()
	e.testedBy()
	e.typeErrors()
	e.packageFiles()
	e.localUses()
	return nil
}

// localUses writes, for each constant and type a function body declares
// that the body names outside its own specification, an edge from the
// enclosing declaration, and, for one an exemption class retains, an edge
// at tier exemption: reference counting inside the body decides it, so one
// only another unnamed one names is named.
func (e *emission) localUses() {
	for i := range e.f.Result.Locals {
		l := &e.f.Result.Locals[i]
		if !l.Used && l.Retained == "" {
			continue
		}
		use, tier, reason := graph.UseRead, graph.TierCaller, reasonReference
		if l.Symbol.Kind == inventory.KindType {
			use = graph.UseType
		}
		if !l.Used {
			use, tier, reason = graph.UseOther, graph.TierExemption, l.Retained
		}
		for _, c := range e.configs(&l.Symbol) {
			to, ti := e.at(l.Symbol.ID, c)
			from, fi := e.at(l.Symbol.Parents[0], c)
			if to == nil || from != to {
				continue
			}
			from.add(&graph.Edge{
				From: graph.Local(from.local[fi]), To: graph.Local(to.local[ti]), Kind: graph.EdgeRuntime, Use: use, Tier: tier,
				Reason: from.names.of(reason), Test: l.Symbol.InTestFile,
			})
		}
	}
}

// packageFiles links every declaration of a package no import reaches to
// each of the package's files: a file falls with its package only when no
// declaration of the package is live.
func (e *emission) packageFiles() {
	m := e.m
	for _, fo := range e.frags {
		var files, decls []uint32
		for _, i := range fo.symbols {
			switch s := &m.Symbols[i]; {
			case s.Kind == inventory.KindFile && e.f.Result.Unimported[s.ID]:
				files = append(files, fo.local[i])
			case s.Kind != inventory.KindFile && s.Kind != inventory.KindPackage && !s.Local:
				decls = append(decls, fo.local[i])
			}
		}
		if len(files) == 0 {
			continue
		}
		reason := fo.names.of(reasonPackageFile)
		for _, d := range decls {
			for _, f := range files {
				fo.add(&graph.Edge{From: graph.Local(d), To: graph.Local(f), Kind: graph.EdgeRequires, Use: graph.UseOther, Tier: graph.TierCaller, Reason: reason})
			}
		}
	}
}

// reasonPackageFile is the reason of the edge from a declaration to a file of
// its package.
const reasonPackageFile = "package-file"

// typeErrors writes a question over the declarations each type error skips,
// in every fragment declaring them: what a type error skipped is never
// reported, and what it may call is held with it.
func (e *emission) typeErrors() {
	for i := range e.f.TypeErrorSkips {
		for c := range e.nconfig {
			e.typeError(&e.f.TypeErrorSkips[i], c)
		}
	}
	for _, fo := range e.frags {
		slices.SortFunc(fo.asked, compareQuestions)
		fo.asked = slices.CompactFunc(fo.asked, func(a, b graph.Question) bool { return compareQuestions(a, b) == 0 })
	}
}

// typeError writes skip's question under configuration c, over the
// declarations it skips and each field, interface method and type parameter
// declared inside one.
func (e *emission) typeError(skip *roots.TypeErrorSkip, c int) {
	at := map[*fragOut][]uint32{}
	for _, id := range e.withMembers(skip.Declarations) {
		if fo, place := e.at(id, c); fo != nil {
			at[fo] = append(at[fo], fo.local[place])
		}
	}
	for fo, nodes := range at {
		if site := siteOf(fo, skip.Path, max(skip.Line, 1), 1); site != nil {
			slices.Sort(nodes)
			fo.asked = append(fo.asked, graph.Question{Scope: graph.ScopeNodes, Nodes: slices.Compact(nodes), Site: *site, Reason: fo.names.of(reasonTypeError)})
		}
	}
}

// withMembers is ids and every field, interface method and type parameter
// whose chain of single containers through such members reaches one of them.
func (e *emission) withMembers(ids []inventory.SymbolID) []inventory.SymbolID {
	skipped := map[inventory.SymbolID]bool{}
	for _, id := range ids {
		skipped[id] = true
	}
	out := slices.Clone(ids)
	for i := range e.m.Symbols {
		s := &e.m.Symbols[i]
		for m := s; m != nil && innerMember(m.Kind) && len(m.Parents) == 1 && !skipped[s.ID]; {
			if skipped[m.Parents[0]] {
				out = append(out, s.ID)
				break
			}
			j, ok := e.ids[m.Parents[0]]
			if !ok {
				break
			}
			m = &e.m.Symbols[j]
		}
	}
	return out
}

// innerMember reports whether a kind is declared inside another declaration
// and skipped with it.
func innerMember(k inventory.SymbolKind) bool {
	return k == inventory.KindField || k == inventory.KindInterfaceMethod || k == inventory.KindTypeParam
}

func compareQuestions(a, b graph.Question) int {
	return cmp.Or(cmp.Compare(a.Site.Line, b.Site.Line), cmp.Compare(uint32(a.Site.Path), uint32(b.Site.Path)), slices.Compare(a.Nodes, b.Nodes))
}

// testedBy is, for each declaration of test code, the refs of the
// production declarations it references, which its DS1103 candidate names
// as targets, and of the test-support declarations outside test files it
// references, which it names as support.
func (e *emission) testedBy() {
	e.tested, e.supports = map[inventory.SymbolID][]string{}, map[inventory.SymbolID][]string{}
	for ri := range e.m.References {
		r := &e.m.References[ri]
		i, ok := e.ids[r.To]
		f, from := e.ids[r.From]
		if !ok || !from || (!e.m.Symbols[f].InTestFile && !e.m.Symbols[f].TestSupport) {
			continue
		}
		s := &e.m.Symbols[i]
		switch {
		case !s.InTestFile && !s.TestSupport && !slices.Contains(e.tested[r.From], refOf(s)):
			e.tested[r.From] = append(e.tested[r.From], refOf(s))
		case !s.InTestFile && s.TestSupport && !slices.Contains(e.supports[r.From], refOf(s)):
			e.supports[r.From] = append(e.supports[r.From], refOf(s))
		}
	}
	for id := range e.supports {
		slices.Sort(e.supports[id])
	}
	for id := range e.tested {
		slices.Sort(e.tested[id])
	}
}

// unseenOf is what load r does not read, placed under root.
func unseenOf(r *load.Result, root scope.Root) unseenCode {
	var u unseenCode
	if r == nil {
		return u
	}
	for _, o := range r.Obscured {
		if rel, inside := root.Place(o.Dir); inside {
			u.obscured = append(u.obscured, rel)
		}
	}
	for i := range r.LeftOut {
		for _, id := range r.LeftOut[i].Reaches {
			if rel, inside := root.Place(id.Dir); inside {
				u.reached = append(u.reached, load.PackageID{Path: id.Path, Dir: rel})
			}
		}
	}
	return u
}

// unreadOf writes an unread record wherever a configuration's load leaves
// code unread that may name the target's declarations: a package whose
// directory it sees only part of and a package of the target a left-out
// package reaches.
func (e *emission) unreadOf() {
	pkgAt := map[string]string{}
	for i := range e.m.Symbols {
		if s := &e.m.Symbols[i]; s.File != "" {
			pkgAt[dirOf(s.File)] = pkgOf(s)
		}
	}
	for c := range min(len(e.unseenBy), e.nconfig) {
		e.unreadIn(c, &e.unseenBy[c], pkgAt)
	}
	for _, fo := range e.frags {
		slices.SortFunc(fo.unread, func(a, b graph.Unread) int { return compareUnread(&fo.names, &a, &b) })
		fo.unread = slices.CompactFunc(fo.unread, func(a, b graph.Unread) bool { return compareUnread(&fo.names, &a, &b) == 0 })
	}
}

// unreadIn writes configuration c's unread records; pkgAt is the package
// each target-relative directory declares.
func (e *emission) unreadIn(c int, u *unseenCode, pkgAt map[string]string) {
	for _, dir := range u.obscured {
		if pkg, ok := pkgAt[dir]; ok {
			e.addUnread(fragKey{pkg: pkg, config: c}, graph.ScopePackage, classObscured, []string{dir})
		}
	}
	for _, id := range u.reached {
		e.addUnread(fragKey{pkg: cmp.Or(id.Path, pkgAt[id.Dir]), config: c}, graph.ScopePackage, classLeftOut, []string{cmp.Or(id.Dir, ".")})
	}
}

// addUnread adds an unread record to fragment k, where the run emits it.
func (e *emission) addUnread(k fragKey, sc graph.Scope, class string, paths []string) {
	fo := e.frags[k]
	if fo == nil {
		return
	}
	u := graph.Unread{Scope: sc, Class: fo.names.of(class)}
	for _, p := range paths {
		u.Paths = append(u.Paths, fo.names.of(p))
	}
	fo.unread = append(fo.unread, u)
}

// dirOf is the directory of a target-relative, slash-separated file.
func dirOf(file string) string {
	if dir, _, found := strings.CutLast(file, "/"); found {
		return dir
	}
	return "."
}

func compareUnread(n *names, a, b *graph.Unread) int {
	if d := cmp.Or(cmp.Compare(a.Scope, b.Scope), compareStr(n.table[a.Class], n.table[b.Class])); d != 0 {
		return d
	}
	return slices.CompareFunc(a.Paths, b.Paths, func(x, y graph.Name) int { return compareStr(n.table[x], n.table[y]) })
}

// number sorts a fragment's symbols into the canonical order and gives
// each its local id; two symbols with one key share a node.
func (e *emission) number(fo *fragOut) {
	m := e.m
	key := func(i int) (string, int, string, string) {
		s := &m.Symbols[i]
		if s.Pos.Line == 0 {
			return "", 0, s.Kind.String(), refOf(s)
		}
		return s.File, s.Pos.Offset, s.Kind.String(), refOf(s)
	}
	slices.SortStableFunc(fo.symbols, func(a, b int) int {
		pa, oa, ka, ra := key(a)
		pb, ob, kb, rb := key(b)
		return cmp.Or(compareStr(graph.Bytes(pa), graph.Bytes(pb)), cmp.Compare(oa, ob), cmp.Compare(ka, kb), cmp.Compare(ra, rb))
	})
	kept := fo.symbols[:0]
	for _, i := range fo.symbols {
		if n := len(kept); n > 0 {
			pa, oa, ka, ra := key(kept[n-1])
			pb, ob, kb, rb := key(i)
			if pa == pb && oa == ob && ka == kb && ra == rb {
				fo.local[i] = fo.local[kept[n-1]]
				continue
			}
		}
		fo.local[i] = uint32(len(kept)) //nolint:gosec // a fragment never nears 2^31 nodes
		kept = append(kept, i)
	}
	fo.symbols = kept
}

// endpoint is the endpoint from fragment from names symbol i of fragment to
// by: local within one fragment, remote by ref across two.
func (e *emission) endpoint(from, to *fragOut, i int) graph.Endpoint {
	if from == to {
		return graph.Local(to.local[i])
	}
	return graph.Endpoint{Remote: &graph.Remote{
		Language: from.names.of(goLanguage), Package: from.names.of(to.key.pkg),
		Reading: from.names.of(e.f.Configurations[to.key.config].ID), Ref: from.names.of(refOf(&e.m.Symbols[i])),
	}}
}

// edgeOf is the kind and use a reference of kind k makes.
func edgeOf(k facts.RefKind) (graph.EdgeKind, graph.Use) {
	switch k {
	case facts.RefWrite:
		return graph.EdgeRuntime, graph.UseWrite
	case facts.RefCall:
		return graph.EdgeRuntime, graph.UseCall
	case facts.RefTypeUse, facts.RefEmbed:
		return graph.EdgeRequires, graph.UseType
	case facts.RefConversion:
		return graph.EdgeRuntime, graph.UseOther
	case facts.RefAssert:
		return graph.EdgeRuntime, graph.UseAssert
	default:
		return graph.EdgeRuntime, graph.UseRead
	}
}

// add appends an edge to fo once.
func (fo *fragOut) add(ed *graph.Edge) {
	k := edgeKey(ed)
	if fo.seen[k] {
		return
	}
	fo.seen[k] = true
	fo.edges = append(fo.edges, *ed)
}

func edgeKey(ed *graph.Edge) string {
	end := func(p graph.Endpoint) string {
		if p.Node != nil {
			return "n" + strconv.Itoa(int(*p.Node))
		}
		if bd := p.Boundary; bd != nil {
			return "b" + string(bd.Role) + "/" + strconv.Itoa(int(bd.Namespace)) + "/" + strconv.Itoa(int(bd.Name)) + "/" + strconv.Itoa(int(bd.File)) +
				"/" + optName(bd.Scope) + "/" + optName(bd.Cap)
		}
		r := p.Remote
		return "r" + strconv.Itoa(int(r.Package)) + "/" + strconv.Itoa(int(r.Reading)) + "/" + strconv.Itoa(int(r.Ref))
	}
	site := ""
	if ed.Site != nil {
		site = strconv.Itoa(int(ed.Site.Path)) + ":" + strconv.Itoa(int(ed.Site.Line)) + ":" + strconv.Itoa(int(ed.Site.Column))
	}
	return end(ed.From) + ">" + end(ed.To) + "|" + string(ed.Kind) + string(ed.Use) + string(ed.Tier) + strconv.Itoa(int(ed.Reason)) + "|" + site + strconv.FormatBool(ed.Test) + fmt.Sprint(ed.Discards)
}

func optName(n *graph.Name) string {
	if n == nil {
		return "-"
	}
	return strconv.Itoa(int(*n))
}

// siteOf is a position as a site of fo, or nil where it names no line.
func siteOf(fo *fragOut, path string, line, column int) *graph.Site {
	if path == "" || line <= 0 {
		return nil
	}
	return &graph.Site{Path: fo.names.of(path), Line: uint32(line), Column: uint32(max(column, 1))} //nolint:gosec // positions fit
}

// references writes every reference: an edge from the declaration that makes
// it, or, for a loaded consumer's, a root on its target.
func (e *emission) references() {
	for ri := range e.m.References {
		r := &e.m.References[ri]
		for _, c := range r.Configs.Indexes() {
			e.reference(r, c)
		}
	}
	for _, use := range e.m.Uncalled.Uses {
		for c := range e.nconfig {
			from, fi := e.at(use.From, c)
			to, ti := e.at(use.To, c)
			if from != nil && to != nil {
				from.add(&graph.Edge{From: graph.Local(from.local[fi]), To: e.endpoint(from, to, ti), Kind: graph.EdgeRuntime, Use: graph.UseOther, Tier: graph.TierCaller, Reason: from.names.of(reasonUncalled)})
			}
		}
	}
}

// schemaReads writes each read a hand-written serializer call, enum name
// conversion or oneof read telling no member apart makes without naming the
// declaration it reads (bindings.14, bindings.15): an edge from the
// production declaration holding the call, or a root where a loaded
// consumer's production code makes it. A test file's read holds nothing.
func (e *emission) schemaReads() {
	for c := range min(len(e.reads), e.nconfig) {
		for _, r := range e.reads[c] {
			to, ti := e.at(r.To, c)
			if to == nil {
				continue
			}
			if r.From == "" {
				to.roots = append(to.roots, graph.Root{Node: to.local[ti], Tier: graph.TierCaller, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactReached}, Reason: to.names.of(reasonConsumer)})
				continue
			}
			from, fi := e.at(r.From, c)
			if from == nil || e.m.Symbols[fi].InTestFile {
				continue
			}
			from.add(&graph.Edge{From: graph.Local(from.local[fi]), To: e.endpoint(from, to, ti), Kind: graph.EdgeRuntime, Use: graph.UseRead, Tier: graph.TierCaller, Reason: from.names.of(reasonSchemaRead)})
		}
	}
}

// reference writes reference r under configuration c. A reference from a
// satisfaction assertion DS1203 judges roots its target as the assertion's
// own root did, so the assertion's node is dead and what it names is not.
func (e *emission) reference(r *facts.Reference, c int) {
	to, ti := e.at(r.To, c)
	if to == nil {
		return
	}
	test := e.f.Mode.TestReference(r)
	if r.From == "" {
		root := graph.Root{Node: to.local[ti], Tier: graph.TierCaller, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactReached}, Reason: to.names.of(reasonConsumer)}
		if test {
			root.Gives = []graph.Fact{graph.FactTest}
		}
		_, root.Use, _ = e.usedBy(r)
		to.roots = append(to.roots, root)
		return
	}
	from, fi := e.at(r.From, c)
	if from == nil {
		return
	}
	if e.f.Result.Shapes[r.From].Assertion {
		to.roots = append(to.roots, graph.Root{Node: to.local[ti], Tier: graph.TierCaller, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactReached}, Reason: to.names.of(reasonAssertion)})
		return
	}
	if fs, ts := &e.m.Symbols[e.ids[r.From]], &e.m.Symbols[e.ids[r.To]]; test && (fs.InTestFile || fs.TestSupport) && !ts.InTestFile {
		to.roots = append(to.roots, graph.Root{Node: to.local[ti], Tier: graph.TierCaller, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactTest}, Reason: to.names.of(reasonTestReference)})
	}
	kind, use, dropped := e.usedBy(r)
	from.add(&graph.Edge{
		From: graph.Local(from.local[fi]), To: e.endpoint(from, to, ti), Kind: kind, Use: use, Tier: graph.TierCaller,
		Reason: from.names.of(reasonReference), Test: test, Site: siteOf(from, r.Pos.Filename, r.Pos.Line, r.Pos.Column), Discards: dropped,
	})
}

// usedBy is the kind and use reference r makes, and the results its call's
// assignment drops.
func (e *emission) usedBy(r *facts.Reference) (graph.EdgeKind, graph.Use, []uint32) {
	kind, use := edgeOf(r.Kind)
	if use != graph.UseCall {
		return kind, use, nil
	}
	if e.f.Result.Discarded[r.Site] {
		return kind, graph.UseDiscardResult, nil
	}
	return kind, use, e.f.Result.Dropped[r.Site]
}

// rootsOf writes every root the matrix detected: a library's published API
// as a hypothetical caller, a test as test code, every other as production.
// A blank root an exemption's holder holds is that holder's to give.
func (e *emission) rootsOf() {
	yielded := map[inventory.SymbolID]bool{}
	for i := range e.f.Exemptions {
		if e.f.Exemptions[i].Holder != "" {
			yielded[e.f.Exemptions[i].ID] = true
		}
	}
	for _, r := range e.m.Roots {
		if r.Kind == roots.RootBlank && (yielded[r.ID] || e.f.Result.Shapes[r.ID].Assertion) {
			continue
		}
		fo, i := e.at(r.ID, r.Config)
		if fo == nil {
			continue
		}
		fo.roots = append(fo.roots, e.rootOf(r.Kind, &e.m.Symbols[e.ids[r.ID]], fo, fo.local[i]))
	}
}

// rootOf is the root of kind the matrix detected at declaration s, node id of
// fo.
func (e *emission) rootOf(kind roots.RootKind, s *inventory.Symbol, fo *fragOut, id uint32) graph.Root {
	root := graph.Root{Node: id, Tier: graph.TierCaller, Caller: graph.CallerObserved, Gives: []graph.Fact{graph.FactReached}, Reason: fo.names.of(kind.String())}
	switch kind {
	case roots.RootPublishedAPI:
		root.Caller, root.Gives = graph.CallerHypothetical, nil
	case roots.RootTest:
		root.Gives = []graph.Fact{graph.FactTest}
	default:
		// A test file's blank declaration or init runs with its tests alone.
		if s.InTestFile {
			root.Gives = []graph.Fact{graph.FactTest}
		}
		if e.m.Tests.Reached[s.Package] {
			root.Reason = fo.names.of(reasonTestReached)
		}
	}
	return root
}

// exemptions writes every exemption under each configuration its symbol
// exists in: a root at tier exemption, or an edge from each holder, and a
// test file's evidence as test code's. Evidence a generated file of the
// target writes about a generated declaration gives only generated, which binds
// no boundary (bindings.11). A holder with co-holders is an edge
// from each, which holds at least what the gate on all of them held. A
// satisfaction assertion DS1203 judges takes none: its targets are rooted
// in its place.
func (e *emission) exemptions() {
	for i := range e.f.Exemptions {
		e.exemption(&e.f.Exemptions[i], false)
	}
	for i := range e.f.testEvidence {
		e.exemption(&e.f.testEvidence[i], true)
	}
}

func (e *emission) exemption(x *exempt.Exemption, evidence bool) {
	i, ok := e.ids[x.ID]
	if !ok || e.f.Result.Shapes[x.ID].Assertion {
		return
	}
	give := graph.FactUsed
	switch {
	case evidence:
		give = graph.FactTest
	case x.Class == generatedClass, x.Build == load.TargetBuild && e.generated[x.File] && e.generated[e.m.Symbols[i].File]:
		give = graph.FactGenerated
	}
	for _, c := range e.configs(&e.m.Symbols[i]) {
		to, ti := e.at(x.ID, c)
		if x.Confidence == vocab.Possible {
			to.caps[ti] = append(to.caps[ti], graph.Cap{Class: to.names.of(string(vocab.Possible)), Row: to.names.of(x.Class)})
			continue
		}
		if x.Holder == "" {
			to.roots = append(to.roots, graph.Root{Node: to.local[ti], Tier: graph.TierExemption, Caller: graph.CallerObserved, Gives: []graph.Fact{give}, Reason: to.names.of(x.Class)})
			continue
		}
		for _, holder := range append([]inventory.SymbolID{x.Holder}, x.CoHolders...) {
			from, fi := e.at(holder, c)
			if from == nil {
				continue
			}
			from.add(&graph.Edge{
				From: graph.Local(from.local[fi]), To: e.endpoint(from, to, ti), Kind: graph.EdgeRuntime, Use: graph.UseOther,
				Tier: graph.TierExemption, Reason: from.names.of(x.Class), Test: e.m.Symbols[fi].InTestFile,
			})
		}
	}
}

// capsOf writes the evidence rows that lower a declaration's class: the
// declarations outside programs may call, the fields only a callee outside
// the program fills, and a name literal spelling the subject.
func (e *emission) capsOf() {
	add := func(id inventory.SymbolID, row string) {
		i, ok := e.ids[id]
		if !ok {
			return
		}
		for _, c := range e.configs(&e.m.Symbols[i]) {
			fo, at := e.at(id, c)
			fo.caps[at] = append(fo.caps[at], graph.Cap{Class: fo.names.of(string(vocab.Possible)), Row: fo.names.of(row)})
		}
	}
	for id := range e.f.unseen {
		add(id, rowUnseen)
	}
	for id := range e.f.filled {
		add(id, rowFilled)
	}
	for id, sh := range e.f.Result.Shapes {
		if sh.AssertionUnseen {
			add(id, rowUnseen)
		}
	}
	for id, of := range e.f.Result.Spellings {
		for i := range of {
			if of[i].Details.NameLiteral != nil {
				add(id, rowNameLiteral)
				break
			}
		}
	}
}

// partMark is a bound record of a part code, which binds the part
// candidates of its code on its declaration's node once their ids are known;
// an inline one only those in its own file.
type partMark struct {
	mark   graph.Mark
	node   uint32
	inline bool
}

// assertMark is a DS1203 directive written on an interface, which names the
// interface and binds the assertions of it written in the directive's file.
type assertMark struct {
	iface string
	file  string
	mark  graph.Mark
}

// marksOf writes each inline directive that marks a declaration live as an
// exact mark on its node in every configuration, and keeps each bound
// directive of a part code for the part mark its fragment writes. The host
// hands the core the ignore entries and baseline rows itself.
func (e *emission) marksOf() {
	for ri := range e.f.Marks {
		rec := &e.f.Marks[ri]
		part, marks := marking(rec)
		named := mechanismOf(rec) == core.Inline && rec.Bound != "" && !marks
		if !marks && !named {
			continue
		}
		id := inventory.SymbolID(rec.Bound)
		i, ok := e.ids[id]
		if !ok {
			continue
		}
		for _, c := range e.configs(&e.m.Symbols[i]) {
			fo, at := e.at(id, c)
			site := siteOf(fo, cmp.Or(rec.Site.Path, e.m.Symbols[i].Pos.Filename), max(rec.Site.Line, 1), 1)
			if site != nil {
				placeMark(fo, at, rec, &e.m.Symbols[i], *site, part, named)
			}
		}
	}
}

// placeMark keeps rec's mark on the node at in fo: a mark binding nothing
// where its code is about no declaration, a part mark, an interface's
// assertion mark, or an exact mark.
func placeMark(fo *fragOut, at int, rec *core.Record, symbol *inventory.Symbol, site graph.Site, part, named bool) {
	m := graph.Mark{
		Codes: []graph.Name{fo.names.of(string(rec.Code))}, Nodes: []uint32{fo.local[at]}, Record: site,
		Text: fo.names.of(rec.Symbol), Mechanism: fo.names.of(string(mechanismOf(rec))), Reason: fo.names.of(cmp.Or(rec.Reason, reasonSuppressed)), Exact: !part,
		Written: writtenOf(&fo.names, rec.Site),
	}
	switch {
	case named:
		m.Exact = false
		fo.marks = append(fo.marks, m)
	case part:
		m.Nodes = nil
		fo.parts = append(fo.parts, partMark{mark: m, node: fo.local[at], inline: mechanismOf(rec) == core.Inline})
	case rec.Code == vocab.UnusedSatisfactionAssertion && symbol.Kind == inventory.KindInterface:
		m.Exact = false
		fo.asserts = append(fo.asserts, assertMark{mark: m, iface: refOf(symbol), file: rec.Site.File})
	default:
		fo.marks = append(fo.marks, m)
	}
}

func mechanismOf(rec *core.Record) core.Mechanism { return cmp.Or(rec.Mechanism, core.Inline) }

// writtenOf is a directive's mark member written: where the directive is
// written, in n's table, or nil where the reader names no such place.
func writtenOf(n *names, at core.Site) *graph.Name {
	if at.Written == "" {
		return nil
	}
	w := n.of(at.Written)
	return &w
}

// marking reports whether rec is an inline directive the graph writes as a
// mark, and whether that mark is a part mark: a bound directive of a part
// code.
func marking(rec *core.Record) (part, marks bool) {
	part = rec.Bound != "" && rec.Code.Subject() == vocab.SubjectPart
	return part, mechanismOf(rec) == core.Inline && (rec.MarksLive() || part)
}

// assertionsIn is am's mark binding every DS1203 candidate of fo that is
// reported under am's interface and whose assertion is written in am's file.
func (e *emission) assertionsIn(fo *fragOut, cands []graph.Candidate, am *assertMark) graph.Mark {
	m := am.mark
	code, ref, iface := fo.names.of(string(vocab.UnusedSatisfactionAssertion)), fo.names.of("ref"), fo.names.of(am.iface)
	for i := range cands {
		c := &cands[i]
		if c.Code != code || c.Subject.Part != nil || !scope.SameName(e.m.Symbols[fo.symbols[c.Subject.Node]].File, am.file) {
			continue
		}
		if slices.ContainsFunc(c.Details, func(d graph.Detail) bool { return d.Key == ref && d.Value == iface }) {
			m.Candidates = append(m.Candidates, c.ID)
		}
	}
	return m
}

// order is every fragment key, consumers last, then by package and
// configuration.
func (e *emission) order() []fragKey {
	keys := make([]fragKey, 0, len(e.frags))
	for k := range e.frags {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b fragKey) int {
		return cmp.Or(compareBool(a.consumer, b.consumer), cmp.Compare(a.pkg, b.pkg), cmp.Compare(a.config, b.config))
	})
	return keys
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// fragment sends one fragment.
func (e *emission) fragment(sink graph.Sink, fo *fragOut) error {
	cfg := e.f.Configurations[fo.key.config]
	nodes, cands, err := e.nodes(fo)
	if err != nil {
		return err
	}
	for _, pm := range fo.parts {
		m := pm.mark
		m.Nodes = []uint32{pm.node}
		for i := range cands {
			c := &cands[i]
			if c.Subject.Node == pm.node && c.Subject.Part != nil && c.Code == m.Codes[0] && (!pm.inline || uint32(c.Site.Path) == uint32(m.Record.Path)) {
				m.Candidates = append(m.Candidates, c.ID)
			}
		}
		fo.marks = append(fo.marks, m)
	}
	for i := range fo.asserts {
		fo.marks = append(fo.marks, e.assertionsIn(fo, cands, &fo.asserts[i]))
	}
	slices.SortStableFunc(fo.roots, func(a, b graph.Root) int { return cmp.Compare(a.Node, b.Node) })
	fo.roots = dedupe(fo.roots, func(r graph.Root) string {
		return strconv.Itoa(int(r.Node)) + string(r.Tier) + string(r.Caller) + strconv.Itoa(int(r.Reason)) + factsKey(r.Gives) + string(r.Use)
	})
	inputs := e.inputs(fo, &cfg)
	fb, err := sink.Fragment(&graph.Fragment{
		Key:            graph.FragmentKey{Language: graph.Text(goLanguage), Package: graph.Bytes(fo.key.pkg), Reading: graph.Bytes(cfg.ID)},
		Configurations: []graph.Str{graph.Bytes(cfg.ID)},
		Inputs:         inputs,
		Module:         graph.Bytes(e.moduleOf(fo.key.pkg)),
	})
	if err != nil {
		return err
	}
	if err := fb.Names(0, fo.names.table); err != nil {
		return err
	}
	for _, send := range []func() error{
		func() error { return each(nodes, fb.Node) }, func() error { return each(fo.edges, fb.Edge) },
		func() error { return each(fo.roots, fb.Root) }, func() error { return each(cands, fb.Candidate) },
		func() error { return each(fo.asked, fb.Question) }, func() error { return each(fo.unread, fb.Unread) },
		func() error { return each(fo.marks, fb.Mark) },
	} {
		if err := send(); err != nil {
			return err
		}
	}
	return fb.Complete(graph.Counts{
		Names: 1, Nodes: count(nodes), Edges: count(fo.edges), Roots: count(fo.roots), Candidates: count(cands), Questions: count(fo.asked), Unread: count(fo.unread), Marks: count(fo.marks),
	})
}

// each sends every record of xs, stopping at the first refusal.
func each[T any](xs []T, send func(*T) error) error {
	for i := range xs {
		if err := send(&xs[i]); err != nil {
			return err
		}
	}
	return nil
}

func count[T any](xs []T) uint32 { return uint32(len(xs)) } //nolint:gosec // a fragment never nears 2^31 records

func factsKey(fs []graph.Fact) string {
	var s strings.Builder
	for _, f := range fs {
		s.WriteString(string(f) + ",")
	}
	return s.String()
}

func dedupe[T any](xs []T, key func(T) string) []T {
	seen := map[string]bool{}
	out := xs[:0]
	for _, x := range xs {
		if k := key(x); !seen[k] {
			seen[k] = true
			out = append(out, x)
		}
	}
	return out
}

// nodes is a fragment's nodes and candidates, in local id order. All its
// names are taken before the table is sent.
func (e *emission) nodes(fo *fragOut) (nodes []graph.Node, cands []graph.Candidate, err error) {
	nodes = make([]graph.Node, 0, len(fo.symbols))
	for id, i := range fo.symbols {
		s := &e.m.Symbols[i]
		n := e.node(fo, i, uint32(id))
		nodes = append(nodes, n)
		site := siteOf(fo, s.Pos.Filename, s.Pos.Line, s.Pos.Column)
		if !n.Reportable || site == nil {
			continue
		}
		of, err := e.candidatesOf(fo, s, n.ID, *site, n.Test)
		if err != nil {
			return nil, nil, err
		}
		cands = append(cands, of...)
	}
	cands = append(cands, e.partsIn(fo)...)
	slices.SortStableFunc(cands, func(a, b graph.Candidate) int { return compareCandidates(&fo.names, &a, &b) })
	cands = slices.CompactFunc(cands, func(a, b graph.Candidate) bool { return compareCandidates(&fo.names, &a, &b) == 0 })
	for i := range cands {
		cands[i].ID = count(cands[:i])
	}
	return nodes, cands, nil
}

// candidatesOf is the candidates of declaration s, node id of fo, at site:
// its dead code, DS1103 for a test that references production code, and for
// production code DS1102, DS1301 for a variable or a field and DS1501 for a
// narrowable export.
func (e *emission) candidatesOf(fo *fragOut, s *inventory.Symbol, id uint32, site graph.Site, test bool) ([]graph.Candidate, error) {
	var out []graph.Candidate
	var failed error
	cand := func(code vocab.Code, details []graph.Detail, condition ...graph.Predicate) {
		spelling, ref, err := e.spelling(fo, s, code)
		failed = cmp.Or(failed, err)
		if ref != "" && ref != refOf(s) {
			details = append(details, graph.Detail{Key: fo.names.of("ref"), Value: fo.names.of(ref)})
		}
		out = append(out, graph.Candidate{Subject: graph.Subject{Node: id}, Code: fo.names.of(string(code)), Site: site, Details: details, Condition: condition, Finding: spelling})
	}
	if s.Kind == inventory.KindFile {
		cand(vocab.FileNeverImported, nil, graph.Predicate{Op: graph.OpDead})
		return out, failed
	}
	if s.Local {
		details := []graph.Detail{{Key: fo.names.of("ref"), Value: fo.names.of(s.Ref)}, {Key: fo.names.of("name"), Value: fo.names.of(s.Name)}}
		cand(vocab.UnusedUnexported, details, graph.Predicate{Op: graph.OpDead})
		return out, failed
	}
	sh := e.f.Result.Shapes[s.ID]
	cand(sh.Code, nil, graph.Predicate{Op: graph.OpDead})
	if s.Blank {
		return out, failed
	}
	if targets := e.tested[s.ID]; len(targets) > 0 {
		details := make([]graph.Detail, 0, len(targets))
		for _, ref := range targets {
			details = append(details, graph.Detail{Key: fo.names.of("target"), Value: fo.names.of(ref)})
		}
		for _, ref := range e.supports[s.ID] {
			details = append(details, graph.Detail{Key: fo.names.of("support"), Value: fo.names.of(ref)})
		}
		cand(vocab.TestOfDeadCode, details, graph.Predicate{Op: graph.OpTestOnly}, graph.Predicate{Op: graph.OpDead})
	}
	if test {
		return out, failed
	}
	cand(vocab.TestOnlyUse, nil, graph.Predicate{Op: graph.OpTestOnly})
	if findings.Writable(s) {
		cand(vocab.WriteOnlySymbol, e.unseenReader(fo, s), graph.Predicate{Op: graph.OpNoUse, Uses: readUses, References: true}, graph.Predicate{Op: graph.OpHasUse, Uses: []graph.Use{graph.UseWrite}, References: true})
	}
	if sh.Narrowable {
		cand(vocab.UnnecessaryExport, nil, graph.Predicate{Op: graph.OpNoOutsideUse, References: true})
	}
	if sh.Exposable {
		cand(vocab.UnnecessaryExposure, nil, graph.Predicate{Op: graph.OpNoOutsideUse, Module: true, References: true})
	}
	return out, failed
}

// unseenReader is the detail of a DS1301 candidate about a field a reader the
// reference graph does not see may read ([exempt.MayRead]).
func (e *emission) unseenReader(fo *fragOut, s *inventory.Symbol) []graph.Detail {
	if !e.f.mayRead[s.ID] {
		return nil
	}
	return []graph.Detail{{Key: fo.names.of("unseen-reader"), Value: fo.names.of("true")}}
}

// readUses is every use but a write: any of them reads a variable or a
// field, a call through one included.
var readUses = []graph.Use{graph.UseCall, graph.UseRead, graph.UseType, graph.UseAssert, graph.UseDiscardResult, graph.UseOther}

// compareCandidates orders candidates as the builder's canonical order does:
// subject node, part range, site, then code.
func compareCandidates(n *names, a, b *graph.Candidate) int {
	part := func(c *graph.Candidate) (bool, uint32, uint32) {
		if p := c.Subject.Part; p != nil {
			return true, p.Start, p.End
		}
		return false, 0, 0
	}
	pa, sa, ea := part(a)
	pb, sb, eb := part(b)
	return cmp.Or(cmp.Compare(a.Subject.Node, b.Subject.Node), compareBool(pa, pb), cmp.Compare(sa, sb), cmp.Compare(ea, eb),
		compareStr(n.table[a.Site.Path], n.table[b.Site.Path]), cmp.Compare(a.Site.Line, b.Site.Line), cmp.Compare(a.Site.Column, b.Site.Column),
		compareStr(n.table[a.Code], n.table[b.Code]))
}

// partsIn is a fragment's part candidates: every part finding whose owner
// the fragment holds, under a configuration the finding names. An unused
// result is the findings pass's only where its signature is free, and the
// core holds it to every live call discarding every result.
func (e *emission) partsIn(fo *fragOut) []graph.Candidate {
	if fo.key.consumer {
		return nil
	}
	id := e.f.Configurations[fo.key.config].ID
	var out []graph.Candidate
	for i := range e.f.Result.Parts {
		p := &e.f.Result.Parts[i]
		if len(p.Configurations) > 0 && !slices.Contains(p.Configurations, id) {
			continue
		}
		to, at := e.at(p.Owner(), fo.key.config)
		site := siteOf(fo, p.Position.Path, p.Position.Line, p.Position.Column)
		if to != fo || site == nil {
			continue
		}
		details := []graph.Detail{{Key: fo.names.of("ref"), Value: fo.names.of(p.Symbol.Ref)}, {Key: fo.names.of("name"), Value: fo.names.of(p.Symbol.Name)}}
		condition := []graph.Predicate{{Op: graph.OpAlways}}
		if p.Code == vocab.UnusedResult {
			details = append(details, graph.Detail{Key: fo.names.of("signature-free"), Value: fo.names.of("true")})
			discarded := graph.Predicate{Op: graph.OpResultsDiscarded, References: true}
			if index, ok := p.ResultIndex(); ok {
				discarded.Result = &index
			}
			condition = []graph.Predicate{discarded, {Op: graph.OpCallersComplete}}
		}
		span := graph.Span{Path: site.Path, Line: site.Line, EndLine: uint32(max(p.Position.EndLine, p.Position.Line)), Column: site.Column} //nolint:gosec // positions fit
		out = append(out, graph.Candidate{
			Subject: graph.Subject{Node: fo.local[at], Part: &span}, Code: fo.names.of(string(p.Code)), Site: *site,
			Details: details, Condition: condition, Finding: spelled(&fo.names, p),
		})
	}
	return out
}

// node is the node of symbol i in fo, with local id id.
func (e *emission) node(fo *fragOut, i int, id uint32) graph.Node {
	s := &e.m.Symbols[i]
	n := graph.Node{ID: id, Ref: fo.names.of(refOf(s)), Kind: fo.names.of(s.Kind.String()), Generated: e.generated[s.File], Test: s.InTestFile || s.TestSupport}
	if s.Pos.Line > 0 {
		line := cmp.Or(s.Line, s.Pos.Line)
		n.Spans = []graph.Span{{
			Path: fo.names.of(s.File), Start: uint32(s.Pos.Offset), End: uint32(s.Pos.Offset), //nolint:gosec // positions fit
			Line: uint32(line), EndLine: uint32(max(line, line+s.EndLine-s.Pos.Line)), Column: uint32(max(s.Pos.Column, 1)), //nolint:gosec // positions fit
		}}
	}
	n.Owner = e.owner(fo, s)
	for _, d := range s.Dependents {
		if j, ok := e.ids[d]; ok && pkgOf(&e.m.Symbols[j]) == fo.key.pkg {
			if l, ok := fo.local[j]; ok {
				n.Dependents = append(n.Dependents, l)
			}
		}
	}
	slices.Sort(n.Dependents)
	n.Dependents = slices.Compact(n.Dependents)
	n.Caps = slices.Compact(sortedCaps(fo.caps[i], &fo.names))
	n.Reportable = (e.f.Result.Shapes[s.ID].Code != "" || s.Local || e.f.Result.Unimported[s.ID]) && (!n.Generated || e.f.req.Config.Analysis.IncludeGenerated)
	return n
}

// owner is the local id of the first declaration containing s that fo
// holds. A package or a file owns nothing: deleting a member never deletes
// it, and as the old components read it a member is a deletion site of its
// own unless its container falls with it.
func (e *emission) owner(fo *fragOut, s *inventory.Symbol) *uint32 {
	for _, p := range s.Parents {
		j, ok := e.ids[p]
		if !ok {
			continue
		}
		if k := e.m.Symbols[j].Kind; k == inventory.KindPackage || k == inventory.KindFile {
			continue
		}
		if l, held := fo.local[j]; held && e.m.Symbols[j].Configs.Has(fo.key.config) && pkgOf(&e.m.Symbols[j]) == fo.key.pkg {
			return &l
		}
	}
	return nil
}

func sortedCaps(caps []graph.Cap, n *names) []graph.Cap {
	out := slices.Clone(caps)
	slices.SortFunc(out, func(a, b graph.Cap) int {
		return cmp.Or(compareStr(n.table[a.Class], n.table[b.Class]), compareStr(n.table[a.Row], n.table[b.Row]))
	})
	return out
}

// inputs is a fragment's input record: the files its nodes are written in
// with their digests, the listing of each directory holding one, and the
// configuration's platform and tags. GOFLAGS is no input: the front end
// replaces it for every go command it runs.
func (e *emission) inputs(fo *fragOut, cfg *load.Configuration) graph.Inputs {
	in := graph.Inputs{FrontEnd: graph.Text(frontEndName), Conventions: graph.Text("1"), Reusable: true}
	var files []string
	for _, i := range fo.symbols {
		if f := e.m.Symbols[i].File; f != "" && !scope.Listed(files, f) {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, scope.Order)
	for _, f := range files {
		in.Files = append(in.Files, graph.FileDigest{Path: graph.Bytes(f), SHA256: e.digest(f)})
	}
	var dirs []string
	for _, f := range files {
		if d := filepath.ToSlash(filepath.Dir(filepath.FromSlash(f))); !scope.Listed(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	for _, d := range dirs {
		in.Lookups = append(in.Lookups, graph.Lookup{Kind: graph.Text("listing"), Path: graph.Bytes(d), Outcome: graph.Text(e.listing(d))})
	}
	in.Settings = []graph.Setting{{Key: graph.Text("GOARCH"), Value: graph.Bytes(cfg.Arch)}, {Key: graph.Text("GOOS"), Value: graph.Bytes(cfg.OS)}}
	for _, t := range cfg.Tags {
		in.Settings = append(in.Settings, graph.Setting{Key: graph.Text("tag"), Value: graph.Bytes(t)})
	}
	return in
}

// digest is the hex sha256 of a target-relative file, or of nothing where
// it cannot be read.
func (e *emission) digest(path string) string {
	if d, ok := e.digests[path]; ok {
		return d
	}
	data, _ := exhaust.ReadFile(filepath.Join(e.f.Root, filepath.FromSlash(path)))
	sum := sha256.Sum256(data)
	e.digests[path] = hex.EncodeToString(sum[:])
	return e.digests[path]
}

// listing is the hex sha256 of a target-relative directory's entry names,
// one per line in order, or of nothing where it cannot be read, so a file
// added beside the package's files changes it.
func (e *emission) listing(dir string) string {
	if l, ok := e.listings[dir]; ok {
		return l
	}
	entries, _ := exhaust.ReadDir(filepath.Join(e.f.Root, filepath.FromSlash(dir)))
	h := sha256.New()
	for _, entry := range entries {
		h.Write([]byte(entry.Name() + "\n"))
	}
	e.listings[dir] = hex.EncodeToString(h.Sum(nil))
	return e.listings[dir]
}

// coverage is one loaded entry per fragment, a loaded consumer's marked
// consumer. A declared consumer that does not load ends the run before any
// graph, as the missing-consumer setup failure.
func (e *emission) coverage() []graph.CoverageEntry {
	keys := e.order()
	entries := make([]graph.CoverageEntry, 0, len(keys))
	for _, k := range keys {
		id := e.f.Configurations[k.config].ID
		entries = append(entries, graph.CoverageEntry{Subject: graph.Bytes(k.pkg), Configuration: graph.Bytes(id), State: graph.StateLoaded, Consumer: k.consumer})
	}
	return entries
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

// bindings writes each binding identity a configuration's generated files
// publish (contract/grammar/boundary.md): binds from each generated
// declaration, capped where the target is a library or the binding's row
// states a cap, fallback from each fallback generated file, registers from
// each registration function, and provides to each hand-written method that
// answers a served RPC.
func (e *emission) bindings() {
	files := map[string]inventory.SymbolID{}
	for i := range e.m.Symbols {
		if s := &e.m.Symbols[i]; s.Kind == inventory.KindFile {
			files[s.File] = s.ID
		}
	}
	served := map[inventory.SymbolID][]facts.Binding{}
	for _, list := range e.bound {
		for _, b := range list {
			if b.Role == facts.Served && !slices.Contains(served[b.Symbol], b) {
				served[b.Symbol] = append(served[b.Symbol], b)
			}
		}
	}
	implementers := e.f.implementers(served, e.generated)
	library := e.f.req.Config.Target.Kind == report.TargetKindLibrary
	for c, list := range e.bound {
		for i := range list {
			e.binding(&list[i], c, files, implementers[list[i].Symbol], library)
		}
	}
}

// binding writes one binding identity b of configuration c.
func (e *emission) binding(b *facts.Binding, c int, files map[string]inventory.SymbolID, implementers []inventory.SymbolID, library bool) {
	switch b.Role {
	case facts.Served:
		for _, m := range implementers {
			e.provides(b, m, c)
		}
	case facts.Fallback:
		e.bindsFrom(files[b.GeneratedFile], c, func(fo *fragOut) *graph.Boundary {
			all := fo.names.of("all")
			return &graph.Boundary{
				Role: graph.RoleFallback, Scope: &all, Protocol: fo.names.of(protoProtocol),
				Namespace: fo.names.of("message"), Name: fo.names.of(""), File: fo.names.of(b.SchemaFile),
			}
		})
	case facts.Registration:
		e.bindsFrom(b.Symbol, c, func(fo *fragOut) *graph.Boundary { return identityOf(fo, graph.RoleRegisters, b) })
	default:
		e.bindsFrom(b.Symbol, c, func(fo *fragOut) *graph.Boundary {
			bd := identityOf(fo, graph.RoleBinds, b)
			if library || e.capped[c][b.Symbol] != 0 {
				capped := fo.names.of(string(vocab.Possible))
				bd.Cap = &capped
			}
			return bd
		})
	}
}

// bindsFrom writes an edge from declaration id under configuration c to the
// boundary endpoint of its fragment.
func (e *emission) bindsFrom(id inventory.SymbolID, c int, endpoint func(*fragOut) *graph.Boundary) {
	from, fi := e.at(id, c)
	if from == nil {
		return
	}
	from.add(&graph.Edge{
		From: graph.Local(from.local[fi]), To: graph.Endpoint{Boundary: endpoint(from)},
		Kind: graph.EdgeRuntime, Use: graph.UseOther, Tier: graph.TierCaller, Reason: from.names.of(reasonBinding),
	})
}

// provides writes the edge from a served RPC's identity to the hand-written
// method m that answers it, under configuration c.
func (e *emission) provides(b *facts.Binding, m inventory.SymbolID, c int) {
	to, ti := e.at(m, c)
	if to == nil {
		return
	}
	to.add(&graph.Edge{
		From: graph.Endpoint{Boundary: identityOf(to, graph.RoleProvides, b)}, To: graph.Local(to.local[ti]),
		Kind: graph.EdgeRuntime, Use: graph.UseOther, Tier: graph.TierCaller, Reason: to.names.of(reasonBinding),
	})
}

// identityOf is binding b's proto identity in role, named in fo.
func identityOf(fo *fragOut, role graph.Role, b *facts.Binding) *graph.Boundary {
	return &graph.Boundary{
		Role: role, Protocol: fo.names.of(protoProtocol), Namespace: fo.names.of(b.Namespace),
		Name: fo.names.of(protoName(b.Namespace, b.Schema)), File: fo.names.of(b.SchemaFile),
	}
}

// protoName is the proto full name a proto:// reference of namespace ns
// spells: the package and the fragment, and pkg.Svc/Method for an RPC.
func protoName(ns, ref string) string {
	_, ref, _ = strings.Cut(ref, "://")
	pkg, fragment, _ := strings.Cut(ref, "#")
	if i := strings.LastIndexByte(fragment, '.'); ns == "rpc" && i >= 0 {
		fragment = fragment[:i] + "/" + fragment[i+1:]
	}
	if pkg == "." {
		return fragment
	}
	return pkg + "." + fragment
}

// artifactsPackage keys the fragment of the module-file artifacts: no import
// path is a module file's name.
const artifactsPackage = "go.mod"

// artifacts sends one fragment holding a dead node, with its candidate, per
// file no configuration builds, unused requirement and unused directive the
// front end found, under the first configuration, and reports whether it
// sent one.
func (e *emission) artifacts(sink graph.Sink) (bool, error) {
	found := slices.Clone(e.f.Result.Artifacts)
	if e.nconfig == 0 || len(found) == 0 && !e.loose() {
		return false, nil
	}
	slices.SortStableFunc(found, func(a, b findings.Finding) int {
		return cmp.Or(compareStr(graph.Bytes(a.Position.Path), graph.Bytes(b.Position.Path)), cmp.Compare(a.Position.Line, b.Position.Line),
			cmp.Compare(a.Symbol.Kind, b.Symbol.Kind), cmp.Compare(a.Symbol.Ref, b.Symbol.Ref))
	})
	found = slices.CompactFunc(found, func(a, b findings.Finding) bool { return a.Symbol.Ref == b.Symbol.Ref && a.Code == b.Code })
	cfg := e.f.Configurations[0]
	var n names
	nodes := make([]graph.Node, 0, len(found))
	cands := make([]graph.Candidate, 0, len(found))
	files := []graph.FileDigest{}
	for i := range found {
		f := &found[i]
		path := n.of(f.Position.Path)
		line := uint32(max(f.Position.Line, 1))                    //nolint:gosec // positions fit
		end := uint32(max(f.Position.EndLine, f.Position.Line, 1)) //nolint:gosec // positions fit
		id := uint32(i)
		// The line stands for the offset, so the nodes of one file keep the
		// canonical order.
		offset := line << 16
		nodes = append(nodes, graph.Node{
			ID: id, Ref: n.of(f.Symbol.Ref), Kind: n.of(f.Symbol.Kind), Reportable: true,
			Spans: []graph.Span{{Path: path, Start: offset, End: offset, Line: line, EndLine: end, Column: uint32(max(f.Position.Column, 1))}}, //nolint:gosec // positions fit
		})
		cands = append(cands, graph.Candidate{
			ID: id, Subject: graph.Subject{Node: id}, Code: n.of(string(f.Code)),
			Site:      graph.Site{Path: path, Line: line, Column: uint32(max(f.Position.Column, 1))}, //nolint:gosec // positions fit
			Condition: []graph.Predicate{{Op: graph.OpDead}}, Finding: spelled(&n, f),
		})
		if !slices.ContainsFunc(files, func(d graph.FileDigest) bool { return d.Path.Value == f.Position.Path }) {
			files = append(files, graph.FileDigest{Path: graph.Bytes(f.Position.Path), SHA256: e.digest(f.Position.Path)})
		}
	}
	marks, bound := e.artifactMarks(&n, found)
	marks = append(marks, e.looseMarks(&n, bound)...)
	fb, err := sink.Fragment(&graph.Fragment{
		Key:            graph.FragmentKey{Language: graph.Text(goLanguage), Package: graph.Text(artifactsPackage), Reading: graph.Bytes(cfg.ID)},
		Configurations: []graph.Str{graph.Bytes(cfg.ID)},
		Inputs:         graph.Inputs{FrontEnd: graph.Text(frontEndName), Conventions: graph.Text("1"), Reusable: true, Files: files},
	})
	if err != nil {
		return false, err
	}
	if err := fb.Names(0, n.table); err != nil {
		return false, err
	}
	if err := each(nodes, fb.Node); err != nil {
		return false, err
	}
	if err := each(cands, fb.Candidate); err != nil {
		return false, err
	}
	if err := each(marks, fb.Mark); err != nil {
		return false, err
	}
	return true, fb.Complete(graph.Counts{Names: 1, Nodes: count(nodes), Candidates: count(cands), Marks: count(marks)})
}

// artifactMarks is a part mark per inline directive whose code, reference
// and path name an artifact candidate, binding that candidate, and the
// places in the marks of the directives it bound.
func (e *emission) artifactMarks(n *names, found []findings.Finding) (out []graph.Mark, bound map[int]bool) {
	bound = map[int]bool{}
	for ri := range e.f.Marks {
		rec := &e.f.Marks[ri]
		if mechanismOf(rec) != core.Inline {
			continue
		}
		for i := range found {
			if f := &found[i]; rec.Code == f.Code && rec.Symbol == f.Symbol.Ref && scope.SameName(rec.Path, f.Position.Path) {
				bound[ri] = true
				out = append(out, graph.Mark{
					Codes: []graph.Name{n.of(string(rec.Code))}, Nodes: []uint32{uint32(i)}, Candidates: []uint32{uint32(i)},
					Record: graph.Site{Path: n.of(rec.Site.Path), Line: uint32(max(rec.Site.Line, 1)), Column: uint32(max(rec.Site.Column, 1))}, //nolint:gosec // positions fit
					Text:   n.of(rec.Symbol), Mechanism: n.of(string(mechanismOf(rec))), Reason: n.of(cmp.Or(rec.Reason, reasonSuppressed)),
					Written: writtenOf(n, rec.Site),
				})
			}
		}
	}
	return out, bound
}

// loose reports an inline directive that binds nothing or lacks its reason,
// which the artifacts fragment carries.
func (e *emission) loose() bool {
	return slices.ContainsFunc(e.f.Marks, func(rec core.Record) bool { return mechanismOf(&rec) == core.Inline && rec.Bound == "" }) ||
		slices.ContainsFunc(e.f.refusals, func(r core.Refusal) bool { return r.Mechanism == core.Inline })
}

// looseMarks is a mark binding nothing per inline directive that binds no
// declaration and no artifact, and one with no reason per code of a
// directive that lacks its reason (graph.md "mark"): the host reads the
// first stale and refuses the second.
func (e *emission) looseMarks(n *names, bound map[int]bool) []graph.Mark {
	var out []graph.Mark
	site := func(s core.Site) graph.Site {
		return graph.Site{Path: n.of(s.Path), Line: uint32(max(s.Line, 1)), Column: uint32(max(s.Column, 1))} //nolint:gosec // positions fit
	}
	for ri := range e.f.Marks {
		if rec := &e.f.Marks[ri]; mechanismOf(rec) == core.Inline && rec.Bound == "" && !bound[ri] {
			out = append(out, graph.Mark{
				Codes: []graph.Name{n.of(string(rec.Code))}, Record: site(rec.Site), Text: n.of(rec.Symbol),
				Mechanism: n.of(string(core.Inline)), Reason: n.of(cmp.Or(rec.Reason, reasonSuppressed)), Written: writtenOf(n, rec.Site),
			})
		}
	}
	for i := range e.f.refusals {
		if r := &e.f.refusals[i]; r.Mechanism == core.Inline {
			out = append(out, graph.Mark{
				Codes: []graph.Name{n.of(string(r.Code))}, Record: site(r.Site), Text: n.of(r.Symbol),
				Mechanism: n.of(string(core.Inline)), Reason: n.of(""), Written: writtenOf(n, r.Site),
			})
		}
	}
	return out
}

// spelling is how candidate code of declaration s reads (graph.md
// "Findings"), its strings in fo's table, and the ref its finding is
// reported under: a local's message is its own, every other declaration's
// the findings pass spells from the facts.
func (e *emission) spelling(fo *fragOut, s *inventory.Symbol, code vocab.Code) (graph.Spelling, string, error) {
	if s.Local {
		kind := "type"
		if s.Kind == inventory.KindConst {
			kind = "constant"
		}
		return graph.Spelling{Kind: kind, Name: fo.names.of(s.Name), EndLine: uint32(max(s.EndLine, s.Pos.Line)), Message: fo.names.of(e.localMessage[s.ID])}, "", nil //nolint:gosec // positions fit
	}
	sp, ok := e.f.Result.Spellings[s.ID][code]
	if !ok {
		return graph.Spelling{}, "", fmt.Errorf("the Go front end spells no %s finding about %s", code, s.Ref)
	}
	out := graph.Spelling{
		Kind: sp.Subject.Kind, Name: fo.names.of(sp.Subject.Name), EndLine: uint32(max(sp.EndLine, s.Pos.Line)), //nolint:gosec // positions fit
		Message: fo.names.of(sp.Message), Details: findingDetails(&sp.Details),
	}
	out.Details.RemovesLastUseOf = e.f.Result.LastUses[s.ID]
	if sp.Referenced != "" {
		referenced := fo.names.of(sp.Referenced)
		out.Referenced = &referenced
	}
	return out, sp.Subject.Ref, nil
}

// spelled is how a finding the findings pass wrote reads, its strings in n.
func spelled(n *names, f *findings.Finding) graph.Spelling {
	details := f.Written()
	return graph.Spelling{
		Kind: f.Symbol.Kind, Name: n.of(f.Symbol.Name), EndLine: uint32(max(f.Position.EndLine, f.Position.Line, 1)), //nolint:gosec // positions fit
		Message: n.of(f.Message), Details: findingDetails(&details),
	}
}

// findingDetails is the part of a finding's details the graph carries.
func findingDetails(d *report.Details) graph.FindingDetails {
	return graph.FindingDetails{
		NameLiteral: d.NameLiteral, NarrowerVisibility: d.NarrowerVisibility, ExcludedBy: d.ExcludedBy, DependencyClass: d.DependencyClass,
		Replacement: d.Replacement, Implementations: d.Implementations, WritePositions: d.WritePositions,
	}
}
