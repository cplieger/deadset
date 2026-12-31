package exempt

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// InterfaceSatisfactionDetector retains every method that satisfies an interface
// a value of the method's receiver type reaches, as types.Implements decides at each
// conversion site of the target or of a loaded consumer, and what code outside the
// program can assert on the value ([outsideAssertions]). Each retention is a use by
// the declaration holding the site, and an assertion's is a use by the asserted
// type, so the assertion and the methods fall with a type only dead code builds. A
// method satisfying two interfaces at two sites is retained once per site.
func InterfaceSatisfactionDetector(in *Program) ([]Exemption, error) {
	sites := slices.Concat(in.conversions, in.published)
	scan := &satisfactionScan{outside: newOutsideAssertions(in), hiders: make(map[string][]answer)}

	var retained []Exemption
	var err error
	for i := range sites {
		retained, err = scan.retain(in, &sites[i], retained)
		if err != nil {
			return nil, err
		}
	}

	slices.SortFunc(retained, byHeldSymbol)
	return slices.CompactFunc(retained, sameExemption), nil
}

// span is one satisfaction assertion's value range and the blank variable the
// inventory holds for it.
type span struct {
	id       inventory.SymbolID
	from, to token.Pos
}

// satisfactionAssertions is the value range of every satisfaction assertion of the
// configuration's files: a blank variable declared with a type and one value.
func satisfactionAssertions(in *Program) []span {
	var held []span
	for _, p := range in.Facts.Packages() {
		for _, f := range in.Facts.Files(p) {
			for _, one := range valueSpecs(f) {
				if len(one.Names) != 1 || one.Names[0].Name != "_" || one.Type == nil || len(one.Values) != 1 {
					continue
				}
				if id, ok := in.Resolve.At(one.Names[0].Pos()); ok {
					held = append(held, span{from: one.Values[0].Pos(), to: one.Values[0].End(), id: id})
				}
			}
		}
	}
	return held
}

// valueSpecs is every value specification of one file's top-level declarations.
func valueSpecs(f *ast.File) []*ast.ValueSpec {
	var held []*ast.ValueSpec
	for _, decl := range f.Decls {
		if group, isGroup := decl.(*ast.GenDecl); isGroup {
			for _, spec := range group.Specs {
				if one, isValue := spec.(*ast.ValueSpec); isValue {
					held = append(held, one)
				}
			}
		}
	}
	return held
}

// satisfactionScan is the interface-satisfaction class over one configuration.
type satisfactionScan struct {
	outside *outsideAssertions
	hiders  map[string][]answer // [methodHiders], by type
}

// hiding is what [methodHiders] answers of the type one site converts.
func (s *satisfactionScan) hiding(in *Program, t types.Type) []answer {
	if types.IsInterface(t) {
		return nil
	}
	key := in.Resolve.TypeKey(t)
	found, known := s.hiders[key]
	if !known {
		found = methodHiders(t, make(map[*types.Struct]bool))
		s.hiders[key] = found
	}
	return found
}

// holderOf is the declaration whose use one conversion is: the asserted type for a
// satisfaction assertion, with the assertion itself, and otherwise the declaration
// that holds the site ([resolve.Resolver.Holder]). A site derived from others is
// held by the declaration of each [facts.Conversion.Held] position
// ([Program.holdersAt]). Empty where no declaration of the inventory does.
func (in *Program) holderOf(c *facts.Conversion) (holder inventory.SymbolID, coHolders []inventory.SymbolID, asserted inventory.SymbolID) {
	if len(c.Held) == 0 {
		holder, asserted = in.declarationAt(c, c.Site)
		return holder, nil, asserted
	}
	holder, coHolders = in.holdersAt(c, c.Held)
	return holder, coHolders, ""
}

// holdersAt is the declaration holding each of several positions of one conversion,
// each once: the first the holder, the rest its co-holders, sorted.
func (in *Program) holdersAt(c *facts.Conversion, positions []token.Pos) (holder inventory.SymbolID, coHolders []inventory.SymbolID) {
	for _, at := range positions {
		one, _ := in.declarationAt(c, at)
		switch {
		case one == "", one == holder, slices.Contains(coHolders, one):
		case holder == "":
			holder = one
		default:
			coHolders = append(coHolders, one)
		}
	}
	slices.Sort(coHolders)
	return holder, coHolders
}

// declarationAt is the declaration holding one position of a conversion, and the
// satisfaction assertion where the position is in one.
func (in *Program) declarationAt(c *facts.Conversion, at token.Pos) (holder, asserted inventory.SymbolID) {
	for _, a := range in.assertions {
		if a.from <= at && at < a.to {
			return typeDeclaration(in, c.From), a.id
		}
	}
	holder, _ = in.Resolve.Holder(at)
	return holder, ""
}

// retain appends what one conversion site retains: the methods of the concrete type
// that answer the interface, the satisfaction assertion the site is, if it is one, the
// methods that code outside the program may call on the value
// ([satisfactionScan.outsideAnswers]), and each member that keeps the value from having
// a method, which whoever holds the interface value may ask it for.
func (s *satisfactionScan) retain(in *Program, c *facts.Conversion, retained []Exemption) ([]Exemption, error) {
	if !facts.Satisfies(c.From, c.To) {
		return retained, nil
	}
	methods := satisfying(c.From, c.To)
	taken := s.outsideAnswers(in, c, methods)
	hiding := s.hiding(in, c.From)
	if len(methods) == 0 && len(taken) == 0 && len(hiding) == 0 {
		return retained, nil
	}
	held, err := in.evidence(c.Site)
	if err != nil {
		return nil, err
	}
	holder, coHolders, assertion := in.holderOf(c)
	held.Class, held.Holder, held.CoHolders = string(vocab.InterfaceSatisfaction), holder, coHolders
	if assertion != "" && holder != "" && len(methods) > 0 {
		one := held
		one.ID, one.Detail, one.CoHolders = assertion, "asserts "+c.Name, nil
		retained = append(retained, one)
	}
	held.Detail = "satisfies " + c.Name
	for i := range methods {
		retained = retainAnswer(in, &methods[i], &held, retained)
	}
	hides := held
	hides.Detail = "hides a method from " + c.Name
	for i := range hiding {
		retained = retainAnswer(in, &hiding[i], &hides, retained)
	}
	for i := range taken {
		one, err := in.handedOver(c, &held, taken[i].site)
		if err != nil {
			return nil, err
		}
		one.Detail = "satisfies what " + taken[i].by + " asserts through " + c.Name + taken[i].as
		retained = retainAnswer(in, &taken[i].answer, &one, retained)
	}
	return retained, nil
}

// handedOver is held, the evidence of one conversion site, for a value that the site
// at another position hands to a package: held by the declarations of both, and a
// test's evidence where the second one is in test code.
func (in *Program) handedOver(c *facts.Conversion, held *Exemption, at token.Pos) (Exemption, error) {
	if !at.IsValid() {
		return *held, nil
	}
	one := *held
	if in.testCode(at) && !in.testCode(c.Site) {
		site, err := in.evidence(at)
		if err != nil {
			return one, err
		}
		site.Class = held.Class
		one = site
	}
	positions := c.Held
	if len(positions) == 0 {
		positions = []token.Pos{c.Site}
	}
	one.Holder, one.CoHolders = in.holdersAt(c, append(slices.Clone(positions), at))
	return one, nil
}

// takenAnswer is one method code outside the program can call on a value, and where the
// program hands the value over, as [taking] tells it.
type takenAnswer struct {
	answer
	site token.Pos
}

// outsideAnswers is each method, besides the ones the interface converted to retains,
// that code outside the program can call on the value of one site: by which the type
// implements an interface the source of a package that takes the value asserts, or an
// interface another package declares and asserts that the value may reach, which is any
// package for an error and for a value of a library's published API, and otherwise the
// ones a package that hands it on imports.
func (s *satisfactionScan) outsideAnswers(in *Program, c *facts.Conversion, methods []answer) []takenAnswer {
	if types.IsInterface(c.From) || facts.Uninstantiated(c.From) || readByValue(in, c) {
		return nil
	}
	var found []takenAnswer
	add := func(answers []answer, site token.Pos) {
		for _, one := range answers {
			told := func(m takenAnswer) bool { return m.method == one.method && (m.site == site || !m.site.IsValid()) }
			if !slices.ContainsFunc(methods, func(m answer) bool { return m.method == one.method }) && !slices.ContainsFunc(found, told) {
				found = append(found, takenAnswer{answer: one, site: site})
			}
		}
	}
	if types.Identical(c.To, errorInterface) || in.Options.PublishedAPI {
		add(s.outside.anywhere(c.From), token.NoPos)
	}
	for _, one := range s.takings(in, c) {
		add(s.outside.askedBy(one.pkg, c.From), one.site)
	}
	return found
}

// readByValue reports whether the encoding-reflection and format-verb classes read the
// call one site is an argument of.
func readByValue(in *Program, c *facts.Conversion) bool {
	return in.interfaces.outside(c.Callee) && c.Callee != facts.Runtime && isEmptyInterface(c.To) && (followed(c.Callee) || carriesStruct(c.From))
}

// takings are the packages outside the program that take the value of one site: the
// interface's own, and the one whose code takes the value there; or where the program
// keeps the value, each one that takes a value the program holds as that interface.
func (s *satisfactionScan) takings(in *Program, c *facts.Conversion) []taking {
	var found []taking
	if pkg, outside := s.outside.of(c.Interface); outside {
		found = append(found, taking{pkg: pkg})
	}
	if in.interfaces.outside(c.Callee) {
		return append(found, taking{pkg: c.Callee})
	}
	return append(found, in.interfaces.takers(c.Interface)...)
}

// retainAnswer appends what one answering method retains as base states it: the
// method, and each embedded field it is promoted through.
func retainAnswer(in *Program, m *answer, base *Exemption, retained []Exemption) []Exemption {
	held := *base
	if m.answers != nil {
		held.Via, _ = in.Resolve.Object(m.answers)
	}
	for _, member := range append([]types.Object{m.method}, fieldObjects(m.through)...) {
		if id, inventoried := in.Resolve.Object(member); inventoried {
			held.ID = id
			retained = append(retained, held)
		}
	}
	return retained
}

// fieldObjects is each field as an object.
func fieldObjects(fields []*types.Var) []types.Object {
	objects := make([]types.Object, len(fields))
	for i, field := range fields {
		objects[i] = field
	}
	return objects
}

// errorInterface is the method set of the predeclared error type.
var errorInterface, _ = types.Universe.Lookup("error").Type().Underlying().(*types.Interface)

// stringer is fmt.Stringer, which the runtime also declares and asserts.
var stringer = types.NewInterfaceType([]*types.Func{types.NewFunc(token.NoPos, nil, stringMethod, types.NewSignatureType(nil, nil, nil, nil,
	types.NewTuple(types.NewVar(token.NoPos, nil, "", types.Typ[types.String])), false))}, nil).Complete()

// outsideAssertions answers what code outside the program asserts on a value it
// takes: every interface a type assertion or a type switch case of one package's
// source names ([assertable.asserted]), and every interface a package declares and
// asserts itself, on a value any of them may come to hold
// ([outsideAssertions.anywhere]).
type outsideAssertions struct {
	resolve   *resolve.Resolver
	program   map[string]bool
	assert    *assertable
	methodsOf map[outsideKey][]answer          // the methods retained, by type and package
	ids       map[*types.Named]map[string]bool // [declaredMethodIDs], by type
	knownOf   map[heldType][]answer            // [outsideAssertions.anywhere], by type
	declared  *[]*types.Named                  // [outsideAssertions.interfaces], on first use
	importsOf map[string]map[string]bool       // [outsideAssertions.imports], by path
}

// outsideKey is one converted type and one package outside the program holding it.
type outsideKey struct {
	t   string
	pkg string
}

// heldType is a defined type and whether a value holds it rather than a pointer to it.
type heldType struct {
	named *types.Named
	value bool
}

// newOutsideAssertions answers over one program.
func newOutsideAssertions(in *Program) *outsideAssertions {
	return &outsideAssertions{
		resolve:   in.Resolve,
		program:   programPaths(in),
		assert:    in.assert,
		methodsOf: make(map[outsideKey][]answer),
		ids:       make(map[*types.Named]map[string]bool),
		knownOf:   make(map[heldType][]answer),
		importsOf: make(map[string]map[string]bool),
	}
}

// askedBy is each method that code of one package taking a value of t, or of a package
// it hands the value on to, can call on the value.
func (o *outsideAssertions) askedBy(pkg *types.Package, t types.Type) []answer {
	switch {
	case pkg == facts.Runtime:
		return o.panicked(t)
	case standardLibrary(pkg.Path()):
		return o.methods(t, pkg)
	}
	imported := o.imports(pkg)
	found := slices.Clone(o.methods(t, pkg))
	for _, one := range o.anywhere(t) {
		if imported[one.by] {
			found = append(found, one)
		}
	}
	return found
}

// panicked is the method by which the runtime prints a value of t given to panic.
func (o *outsideAssertions) panicked(t types.Type) []answer {
	named, isNamed := definedType(t)
	if !isNamed {
		return nil
	}
	if found := o.answers(t, named, errorInterface, facts.Runtime.Path(), "error"); len(found) > 0 {
		return found
	}
	return o.answers(t, named, stringer, facts.Runtime.Path(), "stringer")
}

// anywhere is each method by which a value of t, or a value printing it reaches
// ([membersPrinted]), implements an interface that a package outside the program
// declares and asserts in its own source. Only the source of a package declaring such
// an interface is read. What an encoder asserts the encoding-reflection class decides.
func (o *outsideAssertions) anywhere(t types.Type) []answer {
	var found []answer
	for _, named := range namedTypesReached(t) {
		key := heldType{named: named, value: types.Unalias(t) == types.Type(named)}
		held, known := o.knownOf[key]
		if !known {
			held = o.implemented(key)
			for _, beneath := range membersPrinted(o.assert.in.stores(), named, anyVerb, false, true).called {
				if one, isNamed := definedType(beneath.t); isNamed && one != named {
					held = append(held, o.implemented(heldType{named: one, value: types.Unalias(beneath.t) == types.Type(one)})...)
				}
			}
			o.knownOf[key] = held
		}
		found = append(found, held...)
	}
	return found
}

// implemented is [outsideAssertions.anywhere] for the methods of one type alone.
func (o *outsideAssertions) implemented(h heldType) []answer {
	if pkg := h.named.Obj().Pkg(); pkg == nil || !o.program[pkg.Path()] || types.IsInterface(h.named) {
		return nil
	}
	var t types.Type = h.named
	if !h.value {
		t = types.NewPointer(h.named)
	}
	found := o.answers(t, h.named, errorInterface, fmtPackage, "error")
	isError := len(found) > 0
	for _, one := range o.interfaces() {
		iface, _ := one.Underlying().(*types.Interface)
		if isError && types.Identical(iface, stringer) { // whoever prints an error asserts error first
			continue
		}
		if answers := o.answers(t, h.named, iface, one.Obj().Pkg().Path(), one.Obj().Name()); len(answers) > 0 && o.assert.assertsOwn(one) {
			found = append(found, answers...)
		}
	}
	return found
}

// imports is the path of every package one package imports at any depth, its own among
// them.
func (o *outsideAssertions) imports(pkg *types.Package) map[string]bool {
	held, known := o.importsOf[pkg.Path()]
	if !known {
		held = map[string]bool{pkg.Path(): true}
		for queue := []*types.Package{pkg}; len(queue) > 0; queue = queue[1:] {
			for _, one := range queue[0].Imports() {
				if !held[one.Path()] {
					held[one.Path()] = true
					queue = append(queue, one)
				}
			}
		}
		o.importsOf[pkg.Path()] = held
	}
	return held
}

// answers is each method by which t, the defined type named or a pointer to it,
// implements one interface, and none where it does not: the package by asserts the
// interface, under the name as where that package declares it.
func (o *outsideAssertions) answers(t types.Type, named *types.Named, iface *types.Interface, by, as string) []answer {
	ids, known := o.ids[named]
	if !known {
		ids = declaredMethodIDs(named)
		o.ids[named] = ids
	}
	readings := o.assert.in.Facts.Readings()
	if !declaresEvery(ids, iface) || !readings.Implements(t, iface) ||
		by == fmtPackage && types.Identical(iface, stringer) && readings.Implements(t, errorInterface) { // fmt asserts error first
		return nil
	}
	found := satisfying(t, iface)
	if as != "" {
		as = " as " + as
	}
	for i := range found {
		found[i].by, found[i].as = by, as
	}
	return found
}

// interfaces is every non-generic defined interface with a method that a package of
// the program's import closure outside the program declares, an encoder's excepted, by
// package path and name.
func (o *outsideAssertions) interfaces() []*types.Named {
	if o.declared == nil {
		o.declared = new([]*types.Named)
		for _, pkg := range o.assert.in.outside {
			if destinations[pkg.Path()].methods != 0 {
				continue
			}
			for _, named := range facts.DeclaredInterfaces(pkg) {
				if iface, _ := named.Underlying().(*types.Interface); facts.HoldsValues(iface) {
					*o.declared = append(*o.declared, named)
				}
			}
		}
	}
	return *o.declared
}

// of is the package that declares one interface a site names, where that interface
// is a defined type of a package that is neither the target nor a loaded consumer.
func (o *outsideAssertions) of(iface types.Type) (*types.Package, bool) {
	named, isNamed := types.Unalias(iface).(*types.Named)
	if !isNamed || named.Obj().Pkg() == nil || o.program[named.Obj().Pkg().Path()] {
		return nil, false
	}
	return named.Obj().Pkg(), true
}

// methods is every method by which a value of t implements an interface code of pkg
// asserts, each the declaration a deletion would remove.
func (o *outsideAssertions) methods(t types.Type, pkg *types.Package) []answer {
	named, isNamed := definedType(t)
	if !isNamed {
		return nil
	}
	key := outsideKey{t: o.resolve.TypeKey(t), pkg: pkg.Path()}
	held, known := o.methodsOf[key]
	if !known {
		for _, iface := range o.assert.asserted(o.assert.in.Facts.Readings().Of(named.Obj().Pkg(), pkg)) {
			held = append(held, o.answers(t, named, iface, pkg.Path(), "")...)
		}
		o.methodsOf[key] = held
	}
	return held
}

// definedType is the defined type a value of t is, or a pointer to it points to.
func definedType(t types.Type) (*types.Named, bool) {
	if pointer, isPointer := types.Unalias(t).(*types.Pointer); isPointer {
		t = pointer.Elem()
	}
	named, isNamed := types.Unalias(t).(*types.Named)
	return named, isNamed
}

// typeDeclaration is the declaration of a defined type, or of the type a pointer
// points to.
func typeDeclaration(in *Program, t types.Type) inventory.SymbolID {
	if pointer, ok := t.(*types.Pointer); ok {
		t = pointer.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return ""
	}
	id, _ := in.Resolve.Object(named.Origin().Obj())
	return id
}

// answer is one method of a type and the interface method it answers, the embedded
// fields the method is promoted through, outermost first, and for an interface code
// outside the program asserts, the package that does and what it calls the interface.
type answer struct {
	method  types.Object
	answers types.Object
	by, as  string
	through []*types.Var
}

// satisfying returns the method of from that answers each method to requires, in
// the order to declares them. A method promoted from an embedded field is the
// method of the type embedded, which is the declaration a deletion would remove.
func satisfying(from types.Type, to *types.Interface) []answer {
	set := types.NewMethodSet(from)
	methods := make([]answer, 0, to.NumMethods())
	for m := range to.Methods() {
		sel := set.Lookup(m.Pkg(), m.Name())
		if sel == nil {
			continue
		}
		methods = append(methods, answer{method: sel.Obj(), answers: m, through: embeddedPath(from, sel.Index())})
	}
	return methods
}

// embeddedPath is the embedded field each index of a promoted selection but the last
// selects, starting at from.
func embeddedPath(from types.Type, index []int) []*types.Var {
	path := make([]*types.Var, 0, max(len(index)-1, 0))
	at := from
	for _, i := range index[:max(len(index)-1, 0)] {
		if pointer, isPointer := types.Unalias(at).Underlying().(*types.Pointer); isPointer {
			at = pointer.Elem()
		}
		st, isStruct := types.Unalias(at).Underlying().(*types.Struct)
		if !isStruct || i >= st.NumFields() {
			return path
		}
		path = append(path, st.Field(i))
		at = st.Field(i).Type()
	}
	return path
}

// byHeldSymbol orders two exemptions by site, then by the symbol retained, the
// detail recorded and the holder.
func byHeldSymbol(a, b Exemption) int {
	if c := bySite(&a, &b); c != 0 {
		return c
	}
	if c := strings.Compare(string(a.ID), string(b.ID)); c != 0 {
		return c
	}
	if c := strings.Compare(a.Detail, b.Detail); c != 0 {
		return c
	}
	if c := strings.Compare(string(a.Holder), string(b.Holder)); c != 0 {
		return c
	}
	return slices.Compare(a.CoHolders, b.CoHolders)
}

// sameExemption reports whether two exemptions state the same fact.
func sameExemption(a, b Exemption) bool {
	return a.ID == b.ID && a.Class == b.Class && a.Consumer == b.Consumer && a.Site == b.Site && a.Detail == b.Detail &&
		a.Holder == b.Holder && slices.Equal(a.CoHolders, b.CoHolders) && a.Via == b.Via
}

// Uncalled is interface satisfaction's rule for an interface method no reference
// calls or selects through the interface: where the method is implemented, of a
// production file and not fixed whatever calls it ([facts.InterfaceMethod.Fixed]),
// it holds none of its implementations, each of which is instead a use by the method
// and falls with the method's dead component. A method a test calls keeps its
// implementations, which the test reaches through it.
type Uncalled struct {
	methods map[inventory.SymbolID]bool

	// Uses is a use of each declaration implementing an uncalled method by the
	// method, ordered by method, then by implementor.
	Uses []Use
}

// Use is one use the rule states: To falls with From.
type Use struct {
	From, To inventory.SymbolID
}

// UncalledMethods decides the rule over one matrix: what every configuration holds
// about each interface method, every reference, and whether a declaration is one of
// a production file the matrix holds.
func UncalledMethods(methods map[inventory.SymbolID]*facts.InterfaceMethod, refs []facts.Reference, production func(inventory.SymbolID) bool) Uncalled {
	called := make(map[inventory.SymbolID]bool)
	for i := range refs {
		if refs[i].Kind.Selects() {
			called[refs[i].To] = true
		}
	}
	u := Uncalled{methods: make(map[inventory.SymbolID]bool)}
	for id, m := range methods {
		if !production(id) || called[id] || !m.Implemented() || m.Fixed() {
			continue
		}
		u.methods[id] = true
		for _, implementor := range m.Implementors {
			u.Uses = append(u.Uses, Use{From: id, To: implementor})
		}
	}
	slices.SortFunc(u.Uses, func(a, b Use) int {
		return cmp.Or(strings.Compare(string(a.From), string(b.From)), strings.Compare(string(a.To), string(b.To)))
	})
	return u
}

// Withdrawn is the exemptions with every interface-satisfaction retention through an
// uncalled method removed: the implementation falls with that method rather than
// being held by it.
func (u Uncalled) Withdrawn(exemptions []Exemption) []Exemption {
	return slices.DeleteFunc(slices.Clone(exemptions), func(e Exemption) bool {
		return e.Class == string(vocab.InterfaceSatisfaction) && e.Via != "" && u.methods[e.Via]
	})
}
