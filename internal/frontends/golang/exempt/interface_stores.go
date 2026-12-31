package exempt

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/gotypes"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
)

// storeNode is one place the analysed program stores interface values in, keyed by
// where it is written: a field, a variable or a composite literal, or one parameter
// of one function, which holds every argument the program passes for it. A parameter
// of a function literal and a variadic one are places of their own.
type storeNode struct {
	at      token.Position
	param   int  // the parameter's index, or placeNode
	written bool // what the program writes into the container there ([storeWalk.writes])
}

// storedType is one type a store puts in a node, and storedLink one node it is filled
// from, each with where test code does it, where only test code does. A link shares its
// container where both nodes name the same one, so that what the program writes through
// either is read through both ([storedTypes.shareWrites]). It is as an interface type
// where every value it carries implements that one ([storedTypes.fit]).
type storedType struct {
	t    types.Type
	test token.Pos
}

type storedLink struct {
	node   storeNode
	as     types.Type
	test   token.Pos
	shares bool
}

// testValue is the types one place holds only by test code, with where that code stores
// them or hands them on.
type testValue struct {
	at    token.Pos
	types []types.Type
}

// placeNode marks a node that is no parameter, receiverNode the receiver of an interface
// method, and resultNode the first result of a function: result i is resultNode - i.
const (
	placeNode    = -1
	receiverNode = -2
	resultNode   = -3
)

// storedTypes is, per place of the analysed program that is an interface or holds one
// as its element or map value, the concrete types the program stores in it. A place
// also holds what every place it is filled from holds, which [storedTypes.reaching]
// resolves on first use. Values that pass through something the walk does not tell
// apart, a function value, a pointer or a standard container, share one node per
// interface type ([storedTypes.shared]).
type storedTypes struct {
	sites      *declarationSites
	typeArgs   *facts.Instantiations
	callees    *facts.Callees
	readings   *facts.Readings
	interfaces *interfaceFlow
	direct     map[storeNode][]storedType
	from       map[storeNode][]storedLink
	spelled    map[types.Type]string // [storedTypes.spell]'s answers
	fitting    map[fitKey][]types.Type

	// production and all are the types each node holds by the program's code alone and
	// with its tests' ([storedTypes.reaching]), and testOnly what it holds by its tests'
	// alone ([storedTypes.onlyInTests]).
	production, all map[storeNode][]types.Type
	testOnly        map[storeNode][]testValue
	inTest          func(token.Pos) bool

	// written is every node whose container the program writes into
	// ([storedTypes.writes]) and [storedTypes.shareWrites] has not read yet, in the
	// order of the first write.
	written []storeNode

	// called is every identifier a call names as its callee, and valued every use of a
	// function or method as a value that the walk has read ([storeWalk.functionValue]).
	called map[*ast.Ident]bool
	valued map[functionUse]bool

	// handers and receivers are the two sides of the calls through function values
	// ([storedTypes.handed], [storedTypes.received]).
	handers, receivers map[functionPlace][]functionNode

	// outside is every node [storedTypes.unfollowed] and [storeWalk.outsideResult]
	// have filled.
	outside map[storeNode]bool

	printed map[printedOperand]*printedMembers // [membersPrinted]'s answers

	// abstract is every interface method the program calls.
	abstract map[*types.Func]bool

	// own is the program's package paths, described the reflect handle each call
	// of reflect.TypeFor, reflect.TypeOf and reflect.ValueOf makes, at the call's
	// node, and handleFrom the links only a handle's reading follows
	// ([encodingFlow.handleParts]).
	own        map[string]bool
	described  map[storeNode]reflectOrigin
	handleFrom map[storeNode][]storeNode
}

// storedValue is what one expression carries into a place: a concrete type, the node
// whose values it carries, or both for a container of interface values, and the
// interface type of the place where that is known.
type storedValue struct {
	concrete types.Type
	from     *storeNode
	as       types.Type
}

// storeWalk reads the stores of one declaration against the function that encloses
// them.
type storeWalk struct {
	*storedTypes
	info *types.Info
	fn   *types.Func
	test bool      // test code holds the declaration
	at   token.Pos // the node being read
}

// newStoredTypes starts the stores of one program, which [Program.stores] reads
// ([storeWalk.visit]): a field's value in a composite literal, the right side of an
// assignment or a declaration, an element of a composite literal of a slice, array or
// map type, an argument of append onto it, the right side of an assignment to an
// index of it, and an argument a call passes for a parameter. A stored
// interface-typed parameter stands for every argument the program's calls pass for
// it, and a parameter no call passes adds nothing.
func newStoredTypes(in *Program, sites *declarationSites, own map[string]bool) *storedTypes {
	return &storedTypes{
		sites:      sites,
		typeArgs:   in.Facts.Instantiations(),
		callees:    in.Facts.Callees(),
		readings:   in.Facts.Readings(),
		fitting:    make(map[fitKey][]types.Type),
		interfaces: in.interfaces,
		direct:     make(map[storeNode][]storedType),
		from:       make(map[storeNode][]storedLink),
		spelled:    make(map[types.Type]string),
		production: make(map[storeNode][]types.Type),
		all:        make(map[storeNode][]types.Type),
		testOnly:   make(map[storeNode][]testValue),
		inTest:     in.testCode,
		called:     make(map[*ast.Ident]bool),
		valued:     make(map[functionUse]bool),
		handers:    make(map[functionPlace][]functionNode),
		receivers:  make(map[functionPlace][]functionNode),
		outside:    make(map[storeNode]bool),
		printed:    make(map[printedOperand]*printedMembers),
		abstract:   make(map[*types.Func]bool),
		own:        own,
		described:  make(map[storeNode]reflectOrigin),
		handleFrom: make(map[storeNode][]storeNode),
	}
}

// stores is the store graph of the program, read on first use: each package in order
// and each declaration in source order.
func (in *Program) stores() *storedTypes {
	if in.stored != nil {
		return in.stored
	}
	in.stored = newStoredTypes(in, newDeclarationSites(in.Result.Fset), programPaths(in))
	for _, p := range in.Facts.Program() {
		for _, file := range in.Facts.Files(p) {
			for _, decl := range file.Decls {
				w := &storeWalk{storedTypes: in.stored, info: p.TypesInfo, fn: enclosingFunc(p.TypesInfo, decl), test: in.testCode(decl.Pos())}
				ast.PreorderStack(decl, nil, func(n ast.Node, stack []ast.Node) bool {
					w.visit(n, stack)
					return true
				})
			}
		}
	}
	in.stored.link(in)
	return in.stored
}

// link joins the stores once every declaration is read: each interface method the program
// calls with its implementations, and what it writes into a container with every name of it.
func (s *storedTypes) link(in *Program) {
	s.linkImplementations(in.Facts.Readings(), programNamedTypes(in))
	s.shareWrites()
}

// functionUse is one function or method the program uses as a value of one signature
// ([signatureShape]), and whether test code uses it.
type functionUse struct {
	fn        *types.Func
	signature string
	test      bool
}

// functionValue reads one use of a function or a method as a value of signature sig,
// whose first shift parameters, the receiver of a method expression, are none of fn's:
// each parameter holds what a call of such a value passes, and such a call holds what fn
// returns.
func (w *storeWalk) functionValue(fn *types.Func, sig *types.Signature, shift int) {
	if sig == nil {
		return
	}
	use := functionUse{fn: fn, signature: strings.Join(signatureShape(sig), ","), test: w.test}
	if w.valued[use] {
		return
	}
	w.valued[use] = true
	if isAbstract(fn) {
		w.abstract[fn] = true
	}
	if to, holds := w.receiverOf(fn); holds && shift == 1 {
		w.link(to.node, w.received(argumentsPassed, sig, 0, to.t), to.t)
	}
	for i := shift; i < sig.Params().Len(); i++ {
		if t := sig.Params().At(i).Type(); holdsInterface(t) {
			w.link(w.parameterOf(fn, i-shift), w.received(argumentsPassed, sig, i, t), t)
		}
	}
	for i := range sig.Results().Len() {
		if t := sig.Results().At(i).Type(); holdsInterface(t) {
			w.link(w.handed(resultsReturned, sig, i, t), w.result(fn, i), t)
		}
	}
}

// shareWrites hands what the program writes into a container to every name of it: to
// each place whose container a written node shares, and to the ones that place shares.
func (s *storedTypes) shareWrites() {
	for len(s.written) > 0 {
		node := s.written[0]
		s.written = s.written[1:]
		into := writtenInto(node)
		for _, link := range slices.Concat(s.from[node], s.from[into]) {
			if link.shares {
				source := s.writes(link.node)
				s.from[source] = append(s.from[source], storedLink{node: into, test: link.test})
			}
		}
	}
}

// sharedPlace names what the values of one shared node pass through.
type sharedPlace string

const (
	argumentsPassed sharedPlace = "arguments of function values"
	resultsReturned sharedPlace = "results of function values"
	addressedPlaces sharedPlace = "addressed places"
	containerValues sharedPlace = "standard containers"
	panicValues     sharedPlace = "panics" // which recover hands back
)

// anyType is the type every value of a standard container has.
var anyType = types.Universe.Lookup("any").Type()

// shared is the node of every value of one interface type that passes through one kind
// of place.
func (s *storedTypes) shared(place sharedPlace, t types.Type) storeNode {
	return storeNode{at: token.Position{Filename: "<" + string(place) + " of " + s.interfaces.key(heldInterface(t)) + ">"}, param: placeNode}
}

// functionPlace is one parameter or one result of function values, by its index.
type functionPlace struct {
	place sharedPlace
	index int
}

// functionNode is the node of what goes through one place of the function values of one
// signature, a value of type t each.
type functionNode struct {
	node      storeNode
	signature []string // [signatureShape]
	t         types.Type
}

// handed is the node one side of the calls through function values of signature sig puts
// its values of type t in, at the parameter or the result of index i: the calls their
// arguments, and the functions what they return. The other side reads
// [storedTypes.received] of each signature that may be identical ([alike]), since a
// function value holds only functions of the signature it is called by
// (https://go.dev/ref/spec#Assignability).
func (s *storedTypes) handed(place sharedPlace, sig *types.Signature, i int, t types.Type) storeNode {
	at, from := functionPlace{place: place, index: i}, functionNode{signature: signatureShape(sig), t: t}
	from.node = storeNode{at: token.Position{Filename: "<" + string(place) + " of " + strings.Join(from.signature, ",") + ">"}, param: i}
	if !s.outside[from.node] {
		s.outside[from.node] = true
		s.handers[at] = append(s.handers[at], from)
		for _, to := range s.receivers[at] {
			s.pass(&to, &from)
		}
	}
	return from.node
}

// received is the node the other side of such calls reads ([storedTypes.handed]).
func (s *storedTypes) received(place sharedPlace, sig *types.Signature, i int, t types.Type) storeNode {
	at, to := functionPlace{place: place, index: i}, functionNode{signature: signatureShape(sig), t: t}
	to.node = storeNode{at: token.Position{Filename: "<" + string(place) + " received by " + strings.Join(to.signature, ",") + ">"}, param: i}
	if !s.outside[to.node] {
		s.outside[to.node] = true
		s.receivers[at] = append(s.receivers[at], to)
		for _, from := range s.handers[at] {
			s.pass(&to, &from)
		}
	}
	return to.node
}

// pass links what one signature receives to what another hands over where the two may be
// identical.
func (s *storedTypes) pass(to, from *functionNode) {
	if slices.EqualFunc(to.signature, from.signature, alike) {
		(&storeWalk{storedTypes: s}).link(to.node, from.node, to.t)
	}
}

// signatureShape is the shape of each parameter and result of one signature
// ([typeShape]), which identical signatures share.
func signatureShape(sig *types.Signature) []string {
	shapes := make([]string, 0, sig.Params().Len()+sig.Results().Len()+1)
	for v := range sig.Params().Variables() {
		shapes = append(shapes, typeShape(v.Type()))
	}
	shapes = append(shapes, "variadic "+strconv.FormatBool(sig.Variadic()))
	for v := range sig.Results().Variables() {
		shapes = append(shapes, typeShape(v.Type()))
	}
	return shapes
}

// alike reports whether two shapes are one, or may be where a type argument stands for
// a type parameter: one is what the other begins with, up to the type parameter.
func alike(a, b string) bool {
	begin, _, generic := strings.Cut(a, anyShape)
	other, _, otherGeneric := strings.Cut(b, anyShape)
	switch {
	case generic && otherGeneric:
		return strings.HasPrefix(begin, other) || strings.HasPrefix(other, begin)
	case generic:
		return strings.HasPrefix(b, begin)
	case otherGeneric:
		return strings.HasPrefix(a, other)
	}
	return a == b
}

// anyShape is the shape of a type parameter.
const anyShape = "?"

// typeShape is a spelling that identical types share, whatever alias or parameter name
// either is written with. Types that are not identical may share it too: it leaves out
// type arguments, and what a type literal other than a container or a pointer holds.
func typeShape(t types.Type) string {
	t = types.Unalias(t)
	switch t := t.(type) {
	case *types.Named:
		if t.Obj().Pkg() == nil {
			return t.Obj().Name()
		}
		return t.Obj().Pkg().Path() + "." + t.Obj().Name()
	case *types.TypeParam:
		return anyShape
	case *types.Basic:
		return strconv.Itoa(int(t.Kind()))
	case *types.Pointer:
		return "*" + typeShape(t.Elem())
	case *types.Array:
		return fmt.Sprintf("[%d]", t.Len()) + typeShape(t.Elem())
	case *types.Signature:
		return "func(" + strings.Join(signatureShape(t), ",") + ")"
	case *types.Map:
		return "map[" + typeShape(t.Key()) + "]" + typeShape(t.Elem())
	}
	if element := elementType(t); element != nil {
		return "[]" + typeShape(element)
	}
	return fmt.Sprintf("%T", t)
}

// unfollowed is the node of what an expression of interface type t holds that the
// stores do not follow: every type the program gives a value of t
// ([interfaceFlow.dynamicTypes]), and any reflect handle where one is among them.
func (s *storedTypes) unfollowed(t types.Type) storeNode {
	t = heldInterface(t)
	node := storeNode{at: token.Position{Filename: "<" + s.interfaces.key(t) + ">"}, param: placeNode}
	if !s.outside[node] {
		s.outside[node] = true
		handles := carriesHandle(t)
		for _, one := range append([]types.Type{t}, s.typeArgs.Bindings(t)...) {
			if !types.IsInterface(one) {
				continue
			}
			for _, held := range s.interfaces.dynamicTypes(one) {
				s.direct[node] = append(s.direct[node], storedType{t: held})
				handles = handles || carriesHandle(held)
			}
		}
		if handles {
			s.from[node] = []storedLink{{node: untrackedHandle}}
		}
	}
	return node
}

func isAbstract(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	return recv != nil && types.IsInterface(recv.Type())
}

// linkImplementations joins each interface method the program calls with every method
// of the program's defined types that implements it, because the call stands for each
// of them: a parameter that holds interface values with the implementation's, and a
// result the other way round.
func (s *storedTypes) linkImplementations(readings *facts.Readings, named []*types.Named) {
	methods := slices.SortedFunc(maps.Keys(s.abstract), func(a, b *types.Func) int { return cmp.Compare(a.Pos(), b.Pos()) })
	having := make(map[string][]*types.Named) // the types with a method of each name
	for _, t := range named {
		for m := range types.NewMethodSet(types.NewPointer(t)).Methods() {
			having[m.Obj().Name()] = append(having[m.Obj().Name()], t)
		}
	}
	w := &storeWalk{storedTypes: s}
	for _, method := range methods {
		iface, isInterface := method.Signature().Recv().Type().Underlying().(*types.Interface)
		if !method.Pos().IsValid() || !isInterface {
			continue
		}
		for _, t := range having[method.Name()] {
			if impl, implements := implementation(readings, t, iface, method); implements {
				w.implements(method, impl)
			}
		}
	}
}

// implements joins one interface method with one implementation.
func (w *storeWalk) implements(method, impl *types.Func) {
	sig := method.Signature()
	from, _ := w.receiverOf(method)
	if to, holds := w.receiverOf(impl); holds {
		w.link(to.node, from.node, to.t)
	}
	for i := range sig.Params().Len() {
		if holdsInterface(sig.Params().At(i).Type()) {
			w.link(w.parameterOf(impl, i), w.parameterOf(method, i), sig.Params().At(i).Type())
		}
	}
	for i := range sig.Results().Len() {
		if holdsInterface(sig.Results().At(i).Type()) {
			w.link(w.result(method, i), w.result(impl, i), sig.Results().At(i).Type())
		}
	}
}

// parameterOf is the node of parameter i of one function.
func (s *storedTypes) parameterOf(fn *types.Func, i int) storeNode {
	if params := fn.Signature().Params(); fn.Signature().Variadic() && i == params.Len()-1 {
		return storeNode{at: s.sites.of(params.At(i)), param: placeNode}
	}
	return storeNode{at: s.sites.of(fn), param: i}
}

// implementation is the method of t, or of a pointer to it, that implements one
// method of iface, where either implements iface.
func implementation(readings *facts.Readings, t *types.Named, iface *types.Interface, method *types.Func) (*types.Func, bool) {
	for _, held := range []types.Type{t, types.NewPointer(t)} {
		if !readings.Implements(held, iface) {
			continue
		}
		obj, _, _ := types.LookupFieldOrMethod(held, false, method.Pkg(), method.Name())
		impl, isFunc := obj.(*types.Func)
		return impl, isFunc
	}
	return nil, false
}

// programNamedTypes is every defined type the analysed program declares at package
// level that is not an interface, a generic one as the program instantiates it, in
// package and then name order.
func programNamedTypes(in *Program) []*types.Named {
	var found []*types.Named
	for _, p := range in.Facts.Program() {
		if p.Types == nil {
			continue
		}
		scope := p.Types.Scope()
		for _, name := range scope.Names() {
			typeName, isType := scope.Lookup(name).(*types.TypeName)
			if !isType || typeName.IsAlias() {
				continue
			}
			named, isNamed := typeName.Type().(*types.Named)
			if isNamed && named.TypeParams().Len() == 0 && !types.IsInterface(named) {
				found = append(found, named)
			}
		}
		found = append(found, instances(p.TypesInfo)...)
	}
	return found
}

// instances is every generic defined type one package instantiates, in source order,
// that is not an interface.
func instances(info *types.Info) []*types.Named {
	var found []*types.Named
	for _, id := range slices.SortedFunc(maps.Keys(info.Instances), func(a, b *ast.Ident) int { return cmp.Compare(a.Pos(), b.Pos()) }) {
		if named, isNamed := types.Unalias(info.Instances[id].Type).(*types.Named); isNamed && !types.IsInterface(named) {
			found = append(found, named)
		}
	}
	return found
}

// returnedBy is what the function value one argument carries returns at each result that
// holds interface values, error aside, and with every, the type of each other result. A
// function literal's own boxed values are the may-read pass's ([MayRead]).
func (s *storedTypes) returnedBy(info *types.Info, fn *types.Func, arg ast.Expr, every bool) []types.Type {
	if s == nil {
		return nil
	}
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	arg = w.unconverted(arg)
	sig := signatureOf(info.TypeOf(arg))
	if sig == nil {
		return nil
	}
	callee, named := resolveObject(info, arg).(*types.Func)
	_, literal := ast.Unparen(arg).(*ast.FuncLit)
	var found []types.Type
	for i := range sig.Results().Len() {
		switch t := sig.Results().At(i).Type(); {
		case types.Identical(t, types.Universe.Lookup("error").Type()):
		case !every && len(facts.TypeParamsIn(t)) > 0: // a type argument's ([encodingFlow.encodedOutside])
		case every && !types.IsInterface(t):
			found = append(found, t)
		case !holdsInterface(t):
		case named:
			found = append(found, s.reaching(w.result(callee, i), s.inTest(arg.Pos()))...)
		case !literal:
			found = append(found, s.reaching(s.received(resultsReturned, sig, i, t), s.inTest(arg.Pos()))...)
		}
	}
	return found
}

// enclosingFunc is the function one declaration declares, and nil for any other.
func enclosingFunc(info *types.Info, decl ast.Decl) *types.Func {
	fd, isFunc := decl.(*ast.FuncDecl)
	if !isFunc {
		return nil
	}
	fn, _ := info.Defs[fd.Name].(*types.Func)
	return fn
}

// of is the types the program stores in one field, with tests what its tests store there
// too, and nil for a field that holds no interface.
func (s *storedTypes) of(field *types.Var, tests bool) []types.Type {
	if s == nil || !holdsInterface(field.Type()) {
		return nil
	}
	return s.fit(storeNode{at: s.sites.of(field), param: placeNode}, field.Type(), tests)
}

// storedInTests is each type only test code stores in one field, with where it does. The
// fields of two instances of one generic type share a node, so what the field cannot hold
// is left out ([storedTypes.fit]).
func (s *storedTypes) storedInTests(field *types.Var) []testValue {
	if s == nil || !holdsInterface(field.Type()) {
		return nil
	}
	node := storeNode{at: s.sites.of(field), param: placeNode}
	only := s.onlyInTests(node)
	if len(only) == 0 || methodInterface(field.Type()) == nil {
		return only
	}
	fits := make(map[string]bool)
	for _, t := range s.fit(node, field.Type(), true) {
		fits[s.spell(t)] = true
	}
	fitting := slices.Clone(only)
	for i := range fitting {
		fitting[i].types = slices.DeleteFunc(slices.Clone(fitting[i].types), func(t types.Type) bool { return !fits[s.spell(t)] })
	}
	return slices.DeleteFunc(fitting, func(one testValue) bool { return len(one.types) == 0 })
}

// carried is the types the program stores in the value one call passes: the ones its
// container holds and the ones an interface value is ([storedTypes.argument],
// [storedTypes.value]), or what one of several results carries ([storedTypes.result]).
func (s *storedTypes) carried(info *types.Info, fn *types.Func, passed *passedValue) []types.Type {
	if passed.several {
		return s.result(info, fn, passed)
	}
	return append(s.argument(info, fn, passed.expr), s.value(info, fn, passed.expr)...)
}

// crossing is [storedTypes.carried] for a value that leaves the analysis, where a
// parameter's values cross at its callers' sites ([storedTypes.held]).
func (s *storedTypes) crossing(info *types.Info, fn *types.Func, passed *passedValue) []types.Type {
	if passed.several {
		return s.result(info, fn, passed)
	}
	return append(s.held(info, fn, passed.expr), s.argument(info, fn, passed.expr)...)
}

// argument is the types the program stores in the value one argument expression
// carries, and its tests too where the argument is in test code, where that value is a
// slice, an array or a map holding interface values: a composite literal, a field, or a
// variable, a parameter of fn among them.
func (s *storedTypes) argument(info *types.Info, fn *types.Func, arg ast.Expr) []types.Type {
	if s == nil {
		return nil
	}
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	node, carries := w.carrier(arg)
	if !carries {
		return nil
	}
	return slices.Clone(s.reaching(node, s.inTest(arg.Pos())))
}

// testValues is each type a value the program's own code passes holds only because test
// code stores it or hands it on.
func (s *storedTypes) testValues(info *types.Info, fn *types.Func, passed *passedValue) []testValue {
	if s.inTest(passed.expr.Pos()) {
		return nil
	}
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	if node, carries := w.carriedBy(passed); carries {
		return s.onlyInTests(node)
	}
	if !passed.several && passed.t != nil && types.IsInterface(passed.t) {
		if value := w.valueOf(passed.expr); value.from != nil {
			return s.onlyInTests(*value.from)
		}
	}
	return nil
}

// onlyInTests is each type one node holds with the stores of tests and not without
// them, at the first test code on the way from the node to the store: the store itself,
// or a link a test makes.
func (s *storedTypes) onlyInTests(node storeNode) []testValue {
	if found, known := s.testOnly[node]; known {
		return found
	}
	all, produced := s.reaching(node, true), s.reaching(node, false)
	if len(all) == len(produced) { // tests only add to what the program stores
		s.testOnly[node] = nil
		return nil
	}
	wanted := make(map[string]bool)
	for _, t := range all {
		wanted[s.spell(t)] = true
	}
	for _, t := range produced {
		delete(wanted, s.spell(t))
	}
	var found []testValue
	seen := make(map[storedLink]bool)
	for queue := []storedLink{{node: node}}; len(queue) > 0 && len(wanted) > 0; queue = queue[1:] {
		from := queue[0]
		once := storedLink{node: from.node, shares: from.test.IsValid()}
		if seen[once] {
			continue
		}
		seen[once] = true
		found = append(found, s.storedByTests(wanted, from)...)
		for _, link := range s.from[from.node] {
			queue = append(queue, storedLink{node: link.node, test: cmp.Or(from.test, link.test)})
		}
	}
	s.testOnly[node] = found
	return found
}

// storedByTests is each wanted type the stores put in one node by test code, or that
// test code hands on from it, which is wanted no more.
func (s *storedTypes) storedByTests(wanted map[string]bool, from storedLink) []testValue {
	var found []testValue
	for _, one := range s.direct[from.node] {
		at := cmp.Or(from.test, one.test)
		if !at.IsValid() {
			continue
		}
		var held []types.Type
		for _, t := range append([]types.Type{one.t}, s.typeArgs.Bindings(one.t)...) {
			if spelled := s.spell(t); wanted[spelled] {
				delete(wanted, spelled)
				held = append(held, t)
			}
		}
		if len(held) > 0 {
			found = append(found, testValue{at: at, types: held})
		}
	}
	return found
}

// value is the concrete types one interface-typed argument expression carries: what
// the program stores in the variable it names, or returns from the function whose
// call it is, and nil for anything else.
func (s *storedTypes) value(info *types.Info, fn *types.Func, arg ast.Expr) []types.Type {
	if s == nil {
		return nil
	}
	if t := info.TypeOf(arg); t == nil || !types.IsInterface(t) {
		return nil
	}
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	held := w.valueOf(arg)
	var found []types.Type
	if held.concrete != nil {
		found = append([]types.Type{held.concrete}, s.typeArgs.Bindings(held.concrete)...)
	}
	if held.from != nil {
		found = append(found, s.fit(*held.from, info.TypeOf(arg), s.inTest(arg.Pos()))...)
	}
	return found
}

// result is the concrete types one of the several results of a call carries, where it
// is or holds an interface value.
func (s *storedTypes) result(info *types.Info, fn *types.Func, passed *passedValue) []types.Type {
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	node, holds := w.resultNode(passed)
	if !holds {
		return nil
	}
	return s.fit(node, passed.t, s.inTest(passed.expr.Pos()))
}

// resultNode is the node of one of the several results of a call, where it is or holds
// an interface value.
func (w *storeWalk) resultNode(passed *passedValue) (storeNode, bool) {
	if held, points := pointedContainer(passed.t); points {
		return w.shared(addressedPlaces, held), true
	}
	call, isCall := ast.Unparen(passed.expr).(*ast.CallExpr)
	if !isCall || !holdsInterface(passed.t) {
		return storeNode{}, false
	}
	nodes, resolved := w.resultsOf(call)
	if !resolved || passed.at >= len(nodes) {
		return storeNode{}, false
	}
	return nodes[passed.at], true
}

// held is [storedTypes.value] for an argument that names no parameter of fn: what a
// local or a call carries, which no caller's argument records at its own site.
func (s *storedTypes) held(info *types.Info, fn *types.Func, arg ast.Expr) []types.Type {
	if s == nil {
		return nil
	}
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	if _, isParam := w.parameter(parameterNamed(info, arg)); isParam {
		return nil
	}
	return s.value(info, fn, arg)
}

// reaching is every concrete type stored in one node or in a node it is filled from,
// each once, a type built from type parameters followed by the type arguments the
// program instantiates them with: what the program's code stores, and with tests what
// its tests store too.
func (s *storedTypes) reaching(n storeNode, tests bool) []types.Type {
	held := s.production
	if tests {
		held = s.all
	}
	if _, known := held[n]; !known {
		s.solve(n, tests, held)
	}
	return held[n]
}

// fitKey is one question [storedTypes.fit] answers.
type fitKey struct {
	node  storeNode
	as    string
	tests bool
}

// fit is what one node holds of the types that a place of type t may hold: the ones that
// implement t where t is an interface type with a method. A node holds with a container
// what that holds, so where a container is among them, every type stays.
func (s *storedTypes) fit(node storeNode, t types.Type, tests bool) []types.Type {
	held := s.reaching(node, tests)
	iface := methodInterface(t)
	if iface == nil || len(held) == 0 {
		return held
	}
	key := fitKey{node: node, as: s.interfaces.key(t), tests: tests}
	fitting, known := s.fitting[key]
	if !known {
		fitting = s.implementing(held, iface)
		s.fitting[key] = fitting
	}
	return fitting
}

// implementing is [storedTypes.fit] for the types one node holds.
func (s *storedTypes) implementing(held []types.Type, iface *types.Interface) []types.Type {
	var fitting []types.Type
	for _, one := range held {
		if len(facts.TypeParamsIn(one)) > 0 {
			if namesMethods(one, iface) {
				fitting = append(fitting, one)
			}
			continue
		}
		if !s.readings.Implements(one, iface) {
			continue
		}
		pointed := one
		if pointer, isPointer := types.Unalias(one).Underlying().(*types.Pointer); isPointer {
			pointed = pointer.Elem()
		}
		if holdsInterfaceElements(pointed) {
			return held
		}
		fitting = append(fitting, one)
	}
	return fitting
}

// namesMethods reports whether t has a method of each name iface requires, which a type
// built from a type parameter that implements iface for some type argument has. A type
// parameter itself has none beside those of its constraint: a node that holds it holds
// each of its type arguments as well.
func namesMethods(t types.Type, iface *types.Interface) bool {
	if _, isParam := types.Unalias(t).(*types.TypeParam); isParam {
		return false
	}
	for m := range iface.Methods() {
		found, _, _ := types.LookupFieldOrMethod(t, false, m.Pkg(), m.Name())
		if _, isMethod := found.(*types.Func); !isMethod {
			return false
		}
	}
	return true
}

// solve finds what one node and every node it is filled from hold, one answer for the
// nodes of each cycle.
func (s *storedTypes) solve(start storeNode, tests bool, held map[storeNode][]types.Type) {
	next := func(n storeNode) []storeNode {
		links := s.linksInto(n, tests)
		sources := make([]storeNode, len(links))
		for i := range links {
			sources[i] = links[i].node
		}
		return sources
	}
	answered := func(n storeNode) bool { _, known := held[n]; return known }
	components(start, next, answered, func(cycle []storeNode) {
		var sources [][]types.Type
		for _, n := range cycle {
			sources = append(sources, s.stored(n, tests))
			for _, link := range s.linksInto(n, tests) {
				if answered(link.node) {
					sources = append(sources, s.fit(link.node, link.as, tests))
				}
			}
		}
		found := s.union(sources)
		for _, n := range cycle {
			held[n] = found
		}
	})
}

// linksInto is the links that fill one node, with tests the ones of test code too.
func (s *storedTypes) linksInto(n storeNode, tests bool) []storedLink {
	if tests {
		return s.from[n]
	}
	return slices.DeleteFunc(slices.Clone(s.from[n]), func(link storedLink) bool { return link.test.IsValid() })
}

// stored is what the stores put in one node itself, with tests what test code stores
// there too.
func (s *storedTypes) stored(n storeNode, tests bool) []types.Type {
	var own []types.Type
	for _, one := range s.direct[n] {
		if tests || !one.test.IsValid() {
			own = append(append(own, one.t), s.typeArgs.Bindings(one.t)...)
		}
	}
	return own
}

// union is every type of several lists once.
func (s *storedTypes) union(lists [][]types.Type) []types.Type {
	if len(lists) == 0 {
		return nil
	}
	var found []types.Type
	keys := make(map[string]bool)
	for _, list := range lists {
		for _, t := range list {
			if key := s.spell(t); !keys[key] {
				keys[key] = true
				found = append(found, t)
			}
		}
	}
	return found
}

// spell is the spelling of one type, which two readings of one package share.
func (s *storedTypes) spell(t types.Type) string {
	spelled, known := s.spelled[t]
	if !known {
		spelled = resolve.Spell(t, nil)
		s.spelled[t] = spelled
	}
	return spelled
}

// holdsInterface reports whether a place of type t stores interface values: t is an
// interface, or a container of them ([holdsInterfaceElements]).
func holdsInterface(t types.Type) bool {
	return types.IsInterface(t) || holdsInterfaceElements(t)
}

// heldInterface is the interface type a place of type t holds values of: t, or what a
// container of any depth holds, a map's values before its keys, and nil where it holds
// none.
func heldInterface(t types.Type) types.Type {
	seen := make(map[types.Type]bool)
	for queue := []types.Type{t}; len(queue) > 0; queue = queue[1:] {
		one := types.Unalias(queue[0])
		if types.IsInterface(one) {
			return one
		}
		if seen[one] {
			continue
		}
		seen[one] = true
		if element := elementType(one); element != nil {
			queue = append(queue, element)
		}
		if m, isMap := one.Underlying().(*types.Map); isMap {
			queue = append(queue, m.Key())
		}
	}
	return nil
}

// holdsInterfaceElements reports whether t is a slice, an array, a map or a channel
// that holds an interface, as an element or a key, or such a container in turn. A
// container's node holds the values of the ones it holds, and a map's its keys too.
func holdsInterfaceElements(t types.Type) bool {
	return elementType(t) != nil && !types.IsInterface(t) && heldInterface(t) != nil
}

// elementType is what a slice, an array, a map or a channel holds, and nil for any
// other type.
func elementType(t types.Type) types.Type {
	switch u := types.Unalias(t).Underlying().(type) {
	case *types.Slice:
		return u.Elem()
	case *types.Array:
		return u.Elem()
	case *types.Map:
		return u.Elem()
	case *types.Chan:
		return u.Elem()
	}
	return nil
}

// visit reads the stores one node makes, stack holding the nodes above it.
func (w *storeWalk) visit(n ast.Node, stack []ast.Node) {
	w.at = n.Pos()
	switch n := n.(type) {
	case *ast.AssignStmt:
		w.assign(n)
	case *ast.IncDecStmt:
		w.indexed(n.X)
	case *ast.ValueSpec:
		w.valueSpec(n)
	case *ast.ReturnStmt:
		w.returnStmt(n, stack)
	case *ast.RangeStmt:
		w.ranged(n)
	case *ast.TypeSwitchStmt:
		w.switched(n)
	case *ast.SendStmt:
		w.send(n)
	case ast.Expr:
		w.visitExpr(n, stack)
	}
}

// visitExpr is [storeWalk.visit] for an expression.
func (w *storeWalk) visitExpr(n ast.Expr, stack []ast.Node) {
	switch n := n.(type) {
	case *ast.CompositeLit:
		w.compositeLit(n)
	case *ast.CallExpr:
		w.call(n)
		w.converted(n)
		w.called[calleeIdent(n.Fun)] = true
	case *ast.SelectorExpr:
		w.receives(n)
		w.boundContainer(n)
		w.methodExpression(n)
	case *ast.Ident:
		if fn, isFunc := w.info.Uses[n].(*types.Func); isFunc && !w.called[n] {
			sig := fn.Signature()
			if instance, instantiated := w.info.Instances[n]; instantiated {
				sig = signatureOf(instance.Type)
			}
			w.functionValue(fn, sig, 0)
		}
	case *ast.UnaryExpr:
		w.addressed(n, stack)
	case *ast.FuncLit:
		w.literalValue(n)
	}
}

// methodExpression reads a method expression used as a value, whose first parameter is
// the receiver, and marks its name as read.
func (w *storeWalk) methodExpression(sel *ast.SelectorExpr) {
	selection := w.info.Selections[sel]
	if selection == nil || selection.Kind() != types.MethodExpr || w.called[sel.Sel] {
		return
	}
	if fn, isFunc := selection.Obj().(*types.Func); isFunc {
		w.called[sel.Sel] = true
		w.functionValue(fn, signatureOf(selection.Type()), 1)
	}
}

// send reads the value one statement sends as stored in the channel.
func (w *storeWalk) send(n *ast.SendStmt) {
	if node, carries := w.carrier(n.Chan); carries {
		w.storeInto(w.writes(node), elementType(w.info.TypeOf(n.Chan)), n.Value)
	}
}

// writtenInto is the node of what the program writes into the container at node.
func writtenInto(node storeNode) storeNode {
	node.written = true
	return node
}

// writes is the node of what the program writes into the container at node through an
// index of it, a send or a copy, which every name of the container sees
// ([storedTypes.shareWrites]).
func (s *storedTypes) writes(node storeNode) storeNode {
	written := writtenInto(node)
	if !s.outside[written] {
		s.outside[written] = true
		s.from[node] = append(s.from[node], storedLink{node: written})
		s.written = append(s.written, node)
	}
	return written
}

// literalValue gives each parameter of one function literal that holds interface values
// what a call through a function value the walk does not resolve passes, and such a call
// what the literal returns.
func (w *storeWalk) literalValue(lit *ast.FuncLit) {
	sig, typed := w.info.TypeOf(lit).(*types.Signature)
	if !typed {
		return
	}
	for i := range sig.Params().Len() {
		if param := sig.Params().At(i); holdsInterface(param.Type()) {
			w.link(storeNode{at: w.sites.of(param), param: placeNode}, w.received(argumentsPassed, sig, i, param.Type()), param.Type())
		}
	}
	for i := range sig.Results().Len() {
		if t := sig.Results().At(i).Type(); holdsInterface(t) {
			w.link(w.handed(resultsReturned, sig, i, t), w.literalResult(lit, i), t)
		}
	}
}

// literalResult is the node of result i of one function literal.
func (w *storeWalk) literalResult(lit *ast.FuncLit, i int) storeNode {
	return storeNode{at: w.sites.position(lit.Pos()), param: resultNode - i}
}

// literalParameter is the node of parameter i of one function literal, which has none
// where it has no name.
func (w *storeWalk) literalParameter(lit *ast.FuncLit, i int) storeNode {
	var names []*ast.Ident
	for _, field := range lit.Type.Params.List {
		names = append(names, field.Names...)
	}
	if i >= len(names) { // every parameter has a name or none has
		return storeNode{}
	}
	return storeNode{at: w.sites.position(names[i].Pos()), param: placeNode}
}

// ranged reads what one range clause assigns: the elements of a container, and what
// the function a clause ranges over passes on.
func (w *storeWalk) ranged(n *ast.RangeStmt) {
	key, value := facts.RangeTypes(w.info.TypeOf(n.X))
	for i, assigned := range []ast.Expr{n.Key, n.Value} {
		w.indexed(assigned)
		node, t, holds := w.target(assigned)
		if !holds {
			continue
		}
		elements, carries := w.carrier(n.X)
		switch iterated := []types.Type{key, value}[i]; {
		case carries && (i == 1 || value == nil || iterated != nil && holdsInterface(iterated)):
			w.link(node, elements, t)
		case iterated != nil && holdsInterface(iterated):
			if yield := yieldSignature(w.info.TypeOf(n.X)); yield != nil {
				w.link(node, w.received(argumentsPassed, yield, i, t), t)
			}
			if source, passes := w.genericCall(n.X); passes {
				w.link(node, source, t)
			}
		}
	}
}

// yieldSignature is the signature of the function a range over a function value of type t
// passes it, and nil for any other type.
func yieldSignature(t types.Type) *types.Signature {
	if sig := signatureOf(t); sig != nil && sig.Params().Len() == 1 {
		return signatureOf(sig.Params().At(0).Type())
	}
	return nil
}

// switched reads the operand of one type switch as stored in the variable each of its
// clauses declares, which are written at one position.
func (w *storeWalk) switched(n *ast.TypeSwitchStmt) {
	x := switchedValue(n)
	for _, stmt := range n.Body.List {
		if v, declares := w.info.Implicits[stmt].(*types.Var); declares && x != nil && holdsInterface(v.Type()) {
			if value := w.valueOf(x); value.from != nil {
				w.link(storeNode{at: w.sites.of(v), param: placeNode}, *value.from, v.Type())
			}
		}
	}
}

// addressed reads taking the address of a place: code the walk does not follow may
// store in it through the pointer what the program stores through any, and a function
// it is an argument of for an interface or a type parameter, as errors.As is, a value
// of the place's own interface type. Such a function makes no value of a type it is
// not given, so it stores none in a place of an interface type without a method.
func (w *storeWalk) addressed(n *ast.UnaryExpr, stack []ast.Node) {
	if n.Op != token.AND {
		return
	}
	if node, isContainer := w.standardContainer(n.X); isContainer {
		w.join(node, w.shared(containerValues, anyType), anyType)
	}
	node, t, holds := w.target(n.X)
	if lit, isLiteral := ast.Unparen(n.X).(*ast.CompositeLit); isLiteral {
		node, t = w.literal(lit), w.info.TypeOf(lit)
		holds = holdsInterfaceElements(t)
	}
	if !holds {
		return
	}
	if !w.filledOutside(n, stack) {
		w.join(node, w.shared(addressedPlaces, t), t)
	} else if iface, _ := heldInterface(t).Underlying().(*types.Interface); iface.NumMethods() > 0 {
		w.link(node, w.unfollowed(t), t)
	}
}

// boundContainer reads a method of a standard container the program takes as a value: a
// call of the value names the container no more, so it reads and stores what every such
// call does, and a call the walk does not resolve what one of its signature does.
func (w *storeWalk) boundContainer(sel *ast.SelectorExpr) {
	method, isFunc := w.info.Uses[sel.Sel].(*types.Func)
	if !isFunc || w.called[sel.Sel] {
		return
	}
	if _, contains := facts.StandardContainer(method); !contains {
		return
	}
	node := w.containerOf(sel)
	w.join(node, w.shared(containerValues, anyType), anyType)
	sig := method.Signature()
	for i := range sig.Params().Len() {
		if t := sig.Params().At(i).Type(); holdsInterface(t) {
			w.link(node, w.received(argumentsPassed, sig, i, t), t)
		}
	}
	for i := range sig.Results().Len() {
		if t := sig.Results().At(i).Type(); holdsInterface(t) {
			w.link(w.handed(resultsReturned, sig, i, t), node, t)
		}
	}
}

// heldReceiver is the node of a method's receiver that is a container of interface values
// or a pointer to one, with the container's type, or the receiver of an interface method,
// with the interface.
type heldReceiver struct {
	node storeNode
	t    types.Type
}

// receiverOf is the receiver of one method, where it holds interface values: what a
// pointer to a container points to is an addressed place.
func (s *storedTypes) receiverOf(method *types.Func) (heldReceiver, bool) {
	recv := method.Signature().Recv()
	if recv == nil {
		return heldReceiver{}, false
	}
	t := recv.Type()
	if types.IsInterface(t) {
		return heldReceiver{node: storeNode{at: s.sites.of(method), param: receiverNode}, t: t}, true
	}
	node := storeNode{at: s.sites.of(recv), param: placeNode}
	if pointer, isPointer := types.Unalias(t).(*types.Pointer); isPointer {
		t = pointer.Elem()
		node = s.shared(addressedPlaces, t)
	}
	return heldReceiver{node: node, t: t}, holdsInterfaceElements(t)
}

// receives reads the value one selection of a method hands it as its receiver
// ([storedTypes.receiverOf]): the embedded field the method is promoted through, or the
// operand, which a method expression has none of.
func (w *storeWalk) receives(sel *ast.SelectorExpr) {
	selection := w.info.Selections[sel]
	if selection == nil {
		return
	}
	method, isFunc := selection.Obj().(*types.Func)
	if !isFunc {
		return
	}
	to, holds := w.receiverOf(method)
	if !holds {
		return
	}
	if path := selection.Index(); len(path) > 1 {
		embedded := embeddedPath(selection.Recv(), path)
		holder := embedded[len(embedded)-1]
		from := w.field(holder)
		if _, points := pointedContainer(holder.Type()); points {
			from = w.shared(addressedPlaces, to.t)
		}
		w.join(to.node, from, to.t)
		return
	}
	if selection.Kind() == types.MethodVal {
		w.receiveFrom(to, &passedValue{expr: sel.X})
	}
}

// receiveFrom reads one value as the receiver of a method, whose address a method with a
// pointer receiver takes.
func (w *storeWalk) receiveFrom(to heldReceiver, value *passedValue) {
	if types.IsInterface(to.t) && !value.several {
		w.storeInto(to.node, to.t, value.expr)
	} else if from, carries := w.carriedBy(value); carries {
		w.join(to.node, from, to.t)
	}
}

// filledOutside reports whether one address is an argument for a parameter that is an
// interface or that a type parameter is part of.
func (w *storeWalk) filledOutside(n *ast.UnaryExpr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	call, isCall := stack[len(stack)-1].(*ast.CallExpr)
	if !isCall {
		return false
	}
	at := slices.Index(call.Args, ast.Expr(n))
	callee, isFunc := resolveObject(w.info, call.Fun).(*types.Func)
	if at < 0 || !isFunc {
		return false
	}
	t := gotypes.ParameterType(callee.Origin().Signature(), at, call.Ellipsis.IsValid())
	return t != nil && (types.IsInterface(t) || len(facts.TypeParamsIn(t)) > 0)
}

// converted links the fields of a struct type one conversion produces to the fields of
// the converted value's type they copy.
func (w *storeWalk) converted(call *ast.CallExpr) {
	tv, known := w.info.Types[call.Fun]
	if !known || !tv.IsType() || len(call.Args) != 1 {
		return
	}
	to, isStruct := underlyingStruct(tv.Type)
	from, fromStruct := underlyingStruct(w.info.TypeOf(call.Args[0]))
	if !isStruct || !fromStruct || to == from || to.NumFields() != from.NumFields() {
		return
	}
	for i := range to.NumFields() {
		if holdsInterface(to.Field(i).Type()) {
			w.link(w.field(to.Field(i)), w.field(from.Field(i)), to.Field(i).Type())
		}
	}
}

// returnStmt reads the values one return statement stores in the results of the
// innermost function that holds it: the results of the declared function, or of a
// function literal, whose results share the nodes of every function value's.
func (w *storeWalk) returnStmt(ret *ast.ReturnStmt, stack []ast.Node) {
	for _, above := range slices.Backward(stack) {
		if lit, isLiteral := above.(*ast.FuncLit); isLiteral {
			if sig, typed := w.info.TypeOf(lit).(*types.Signature); typed {
				w.returned(ret, sig.Results(), func(i int) storeNode { return w.literalResult(lit, i) })
			}
			return
		}
	}
	if w.fn != nil {
		w.returned(ret, w.fn.Signature().Results(), func(i int) storeNode { return w.result(w.fn, i) })
	}
}

// returned reads the values one return statement stores in the results that hold
// interface values, result i in the node at gives.
func (w *storeWalk) returned(ret *ast.ReturnStmt, results *types.Tuple, at func(i int) storeNode) {
	var held *types.Tuple
	var nodes []storeNode
	if len(ret.Results) == 1 && results.Len() > 1 {
		held, nodes, _ = w.tupleOf(ret.Results[0], results.Len())
	}
	for i := range results.Len() {
		v := results.At(i)
		if !holdsInterface(v.Type()) {
			continue
		}
		into := []storeNode{at(i)}
		if v.Name() != "" { // which a bare return returns, and a deferred function reads
			named := storeNode{at: w.sites.of(v), param: placeNode}
			w.link(at(i), named, v.Type())
			into = append(into, named)
		}
		for _, node := range into {
			switch {
			case held != nil:
				w.storeResult(node, v.Type(), held.At(i).Type(), nodes[i])
			case len(ret.Results) == results.Len():
				w.storeInto(node, v.Type(), ret.Results[i])
			}
		}
	}
}

// tupleOf is the result types and the result nodes of a call of n results that
// expr is.
func (w *storeWalk) tupleOf(expr ast.Expr, n int) (*types.Tuple, []storeNode, bool) {
	call, isCall := ast.Unparen(expr).(*ast.CallExpr)
	if !isCall {
		return nil, nil, false
	}
	held, isTuple := w.info.TypeOf(call).(*types.Tuple)
	nodes, resolved := w.resultsOf(call)
	if !isTuple || !resolved || held.Len() != n || len(nodes) != n {
		return nil, nil, false
	}
	return held, nodes, true
}

// storeResult reads what one result of a call, of type result at node, stores in a
// node of type t: a node holding interface elements holds the result's elements, and
// an interface the result's concrete type, with the elements of a container.
func (w *storeWalk) storeResult(node storeNode, t, result types.Type, from storeNode) {
	switch {
	case holdsInterfaceElements(t):
		w.link(node, from, result)
	case types.IsInterface(result):
		w.link(node, from, t)
	case holdsInterfaceElements(result):
		w.store(node, storedValue{concrete: result, from: &from})
	default:
		w.store(node, storedValue{concrete: result})
	}
}

// result is the node of one result of one function.
func (w *storeWalk) result(fn *types.Func, i int) storeNode {
	return storeNode{at: w.sites.of(fn), param: resultNode - i}
}

// local is the node of an interface-typed variable one name declares or assigns,
// a parameter and a field excepted.
func (w *storeWalk) local(expr ast.Expr) (storeNode, bool) {
	id, isIdent := ast.Unparen(expr).(*ast.Ident)
	if !isIdent {
		return storeNode{}, false
	}
	v, isVar := w.info.ObjectOf(id).(*types.Var)
	if !isVar || v.IsField() || !types.IsInterface(v.Type()) {
		return storeNode{}, false
	}
	if _, isParam := w.parameter(v); isParam {
		return storeNode{}, false
	}
	return storeNode{at: w.sites.of(v), param: placeNode}, true
}

// fromOne reads the stores one assignment of several values from one operand makes:
// each result of a call, into the interface-typed variable, the place or the index of
// a container at the same position, and the value of a comma-ok form into the first.
func (w *storeWalk) fromOne(lhs []ast.Expr, rhs ast.Expr) {
	held, results, resolved := w.tupleOf(rhs, len(lhs))
	if !resolved {
		if node, t, holds := w.target(lhs[0]); holds {
			if source, isPart := w.part(rhs, t); isPart {
				w.link(node, source, t)
			}
		}
		return
	}
	for i, target := range lhs {
		if node, t, holds := w.target(target); holds {
			w.storeResult(node, t, held.At(i).Type(), results[i])
		}
	}
}

// target is the node one assignment's left side stores into, with its type, where it
// holds interface values: an interface-typed variable, a place, or an index of a
// container of interface values, whose element the type is.
func (w *storeWalk) target(lhs ast.Expr) (storeNode, types.Type, bool) {
	if node, isLocal := w.local(lhs); isLocal {
		return node, w.info.TypeOf(lhs), true
	}
	if index, indexed := ast.Unparen(lhs).(*ast.IndexExpr); indexed {
		node, holds := w.carrier(index.X)
		if holds {
			node = w.writes(node)
		}
		return node, w.info.TypeOf(lhs), holds
	}
	node, t, isPlace := w.place(lhs)
	return node, t, isPlace && holdsInterface(t)
}

// resultsOf is the result nodes of one call: of the function it names, or of the
// function values it may call through.
func (w *storeWalk) resultsOf(call *ast.CallExpr) ([]storeNode, bool) {
	callees, literals, all := w.callees.All(w.info, call)
	t := w.info.TypeOf(call.Fun)
	if t == nil {
		return nil, false
	}
	sig, isSignature := t.Underlying().(*types.Signature)
	if !isSignature {
		return nil, false
	}
	builtin, isBuiltin := w.info.Uses[calleeIdent(call.Fun)].(*types.Builtin)
	nodes := make([]storeNode, sig.Results().Len())
	for i := range nodes {
		switch held := sig.Results().At(i).Type(); {
		case all:
			nodes[i] = w.resultOfAll(call, callees, literals, i, held)
		case !holdsInterface(held):
		case isBuiltin && builtin.Name() == "recover":
			nodes[i] = w.shared(panicValues, anyType)
		default:
			nodes[i] = w.received(resultsReturned, sig, i, held)
		}
	}
	return nodes, true
}

// resultOfAll is the node of result i, of type t, of the functions one call may reach.
func (w *storeWalk) resultOfAll(call *ast.CallExpr, callees []facts.Callee, literals []*ast.FuncLit, i int, t types.Type) storeNode {
	if len(callees) == 1 && len(literals) == 0 {
		return w.resultOf(call, callees[0].Fn, i, t)
	}
	node := storeNode{at: w.sites.position(call.Lparen), param: resultNode - i}
	if !w.outside[node] {
		w.outside[node] = true
		for _, callee := range callees {
			w.link(node, w.resultOf(call, callee.Fn, i, t), t)
		}
		for _, lit := range literals {
			w.link(node, w.literalResult(lit, i), t)
		}
	}
	return node
}

// resultOf is the node of result i, of type t, of one function a call reaches.
func (w *storeWalk) resultOf(call *ast.CallExpr, callee *types.Func, i int, t types.Type) storeNode {
	node := w.result(callee, i)
	if callee.Pkg() == nil || w.own[callee.Pkg().Path()] || !holdsInterface(t) {
		return node
	}
	return w.outsideResult(call, callee, node, t)
}

// outsideResult is the node of one result, of type t, of a function outside the
// program: what a standard container holds, what a generic function is passed, any
// value of an interface with a method, and node, which nothing fills, for an empty
// interface: a value the program handed to code outside it was read there.
func (w *storeWalk) outsideResult(call *ast.CallExpr, callee *types.Func, node storeNode, t types.Type) storeNode {
	if source, passes := w.genericCall(call); passes {
		return source
	}
	if _, contains := facts.StandardContainer(callee); contains {
		return w.containerOf(call.Fun)
	}
	if iface, _ := heldInterface(t).Underlying().(*types.Interface); !w.outside[node] {
		w.outside[node] = true
		switch {
		case callee.FullName() == "(context.Context).Value":
			w.link(node, w.shared(containerValues, t), t)
		case iface.NumMethods() > 0 && callee.Pkg().Path() != reflectPackage:
			w.link(node, w.unfollowed(t), t)
		}
	}
	return node
}

// containerOf is the node of what one standard container holds, by the expression that
// names its method: its variable's or its field's, and for a context, a container behind
// a pointer and any other the shared one.
func (w *storeWalk) containerOf(method ast.Expr) storeNode {
	if sel, selects := ast.Unparen(method).(*ast.SelectorExpr); selects {
		if node, isContainer := w.standardContainer(sel.X); isContainer {
			return node
		}
		if selection := w.info.Selections[sel]; selection != nil && len(selection.Index()) > 1 {
			path := embeddedPath(selection.Recv(), selection.Index())
			if holder := path[len(path)-1]; isStandardContainer(holder.Type()) {
				return w.field(holder)
			}
		}
	}
	return w.shared(containerValues, anyType)
}

// standardContainer is the node of the standard container one expression names, a
// variable or a field that holds the container itself.
func (w *storeWalk) standardContainer(expr ast.Expr) (storeNode, bool) {
	if t := w.info.TypeOf(expr); t == nil || !isStandardContainer(t) {
		return storeNode{}, false
	}
	switch e := ast.Unparen(expr).(type) {
	case *ast.SelectorExpr:
		if field := selectedField(w.info, e); field != nil {
			return w.field(field), true
		}
	case *ast.Ident:
		if v, isVar := w.info.ObjectOf(e).(*types.Var); isVar {
			return storeNode{at: w.sites.of(v), param: placeNode}, true
		}
	}
	return storeNode{}, false
}

// isStandardContainer reports whether t is a container of the standard library that a
// program holds by value.
func isStandardContainer(t types.Type) bool {
	named, isNamed := types.Unalias(t).(*types.Named)
	if !isNamed || named.Obj().Pkg() == nil {
		return false
	}
	name := named.Obj().Pkg().Path() + "." + named.Obj().Name()
	return name == "sync.Map" || name == "sync/atomic.Value"
}

// genericCall is the node of what a call of a generic function outside the program
// passes it, which its results hold: slices.Clone's argument, maps.Values's and what
// slices.Collect is given of it. One without a result, as maps.Copy, and one of another
// module writes what it is passed into its container arguments.
func (w *storeWalk) genericCall(expr ast.Expr) (storeNode, bool) {
	call, isCall := ast.Unparen(expr).(*ast.CallExpr)
	if !isCall {
		return storeNode{}, false
	}
	callee, isFunc := resolveObject(w.info, call.Fun).(*types.Func)
	if !isFunc || callee.Signature().TypeParams().Len() == 0 || callee.Pkg() == nil || w.own[callee.Pkg().Path()] {
		return storeNode{}, false
	}
	node := storeNode{at: w.sites.position(call.Lparen), param: resultNode}
	if w.outside[node] {
		return node, true
	}
	w.outside[node] = true
	for _, arg := range call.Args {
		t := w.info.TypeOf(arg)
		if source, passes := w.genericCall(arg); passes {
			w.link(node, source, t)
		} else if t != nil && holdsInterface(t) {
			w.storeInto(node, t, arg)
		} else if sig := signatureOf(t); sig != nil {
			w.calledWith(node, sig)
		}
		if into, carries := w.carrier(arg); carries && (callee.Signature().Results().Len() == 0 || !standardLibrary(callee.Pkg().Path())) {
			w.link(w.writes(into), node, t)
		}
	}
	return node, true
}

// calledWith records that a function value of signature sig is called with what node
// holds, and that node holds what it returns.
func (w *storeWalk) calledWith(node storeNode, sig *types.Signature) {
	for i := range sig.Params().Len() {
		if t := sig.Params().At(i).Type(); holdsInterface(t) {
			w.link(w.handed(argumentsPassed, sig, i, t), node, t)
		}
	}
	for i := range sig.Results().Len() {
		if t := sig.Results().At(i).Type(); holdsInterface(t) {
			w.link(node, w.received(resultsReturned, sig, i, t), t)
		}
	}
}

// compositeLit reads the fields one struct literal sets, and the elements one
// literal of a type holding interface elements holds.
func (w *storeWalk) compositeLit(lit *ast.CompositeLit) {
	t := w.info.TypeOf(lit)
	if t == nil {
		return
	}
	if holdsInterfaceElements(t) {
		m, _ := types.Unalias(t).Underlying().(*types.Map)
		for _, elt := range lit.Elts {
			if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
				if m != nil {
					w.storeInto(w.literal(lit), m.Key(), kv.Key)
				}
				elt = kv.Value
			}
			w.storeInto(w.literal(lit), elementType(t), elt)
		}
		return
	}
	if st, isStruct := types.Unalias(t).Underlying().(*types.Struct); isStruct {
		w.structLit(st, lit)
	}
}

// structLit reads the fields one literal of a struct type sets.
func (w *storeWalk) structLit(st *types.Struct, lit *ast.CompositeLit) {
	for i, elt := range lit.Elts {
		if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
			if key, isIdent := kv.Key.(*ast.Ident); isIdent {
				if field, isVar := w.info.Uses[key].(*types.Var); isVar && field.IsField() {
					w.storeInto(w.field(field), field.Type(), kv.Value)
				}
			}
			continue
		}
		if i < st.NumFields() {
			w.storeInto(w.field(st.Field(i)), st.Field(i).Type(), elt)
		}
	}
}

// assign reads the stores one assignment makes into a place, or into an index of one.
func (w *storeWalk) assign(s *ast.AssignStmt) {
	for _, lhs := range s.Lhs {
		w.indexed(lhs)
	}
	if s.Tok != token.ASSIGN && s.Tok != token.DEFINE {
		return
	}
	if len(s.Rhs) == 1 && len(s.Lhs) > 1 {
		w.fromOne(s.Lhs, s.Rhs[0])
	}
	if len(s.Lhs) != len(s.Rhs) {
		return
	}
	for i, lhs := range s.Lhs {
		if node, t, holds := w.target(lhs); holds {
			w.storeInto(node, t, s.Rhs[i])
		}
	}
}

// indexed reads the key an assignment to an index of a map writes, an increment and a
// range clause among them.
func (w *storeWalk) indexed(lhs ast.Expr) {
	index, isIndex := ast.Unparen(lhs).(*ast.IndexExpr)
	if !isIndex {
		return
	}
	if t := w.info.TypeOf(index.X); t != nil {
		if m, isMap := types.Unalias(t).Underlying().(*types.Map); isMap && holdsInterface(m.Key()) {
			if node, carries := w.carrier(index.X); carries {
				w.storeInto(w.writes(node), m.Key(), index.Index)
			}
		}
	}
}

// valueSpec reads the stores one variable declaration makes.
func (w *storeWalk) valueSpec(spec *ast.ValueSpec) {
	if len(spec.Values) == 1 && len(spec.Names) > 1 {
		names := make([]ast.Expr, 0, len(spec.Names))
		for _, name := range spec.Names {
			names = append(names, name)
		}
		w.fromOne(names, spec.Values[0])
	}
	if len(spec.Names) != len(spec.Values) {
		return
	}
	for i, name := range spec.Names {
		if node, t, holds := w.target(name); holds {
			w.storeInto(node, t, spec.Values[i])
		}
	}
}

// storeInto reads what one value stored in a place of type t puts there: the value
// itself in an interface-typed place, and in a place holding interface elements what
// the container stored there holds.
func (w *storeWalk) storeInto(node storeNode, t types.Type, value ast.Expr) {
	if types.IsInterface(t) {
		held := w.valueOf(value)
		held.as = t
		w.store(node, held)
		return
	}
	if holdsInterfaceElements(t) {
		w.fill(node, value)
	}
}

// fill reads one container value stored in a place holding interface elements: a
// literal, a field or a variable it copies, and the operands of append onto one.
func (w *storeWalk) fill(node storeNode, value ast.Expr) {
	call, isCall := ast.Unparen(value).(*ast.CallExpr)
	if !isCall || !isAppend(w.info, call) {
		if source, carries := w.carrier(value); carries {
			w.link(node, source, w.info.TypeOf(value))
		}
		return
	}
	w.fill(node, call.Args[0])
	if call.Ellipsis.IsValid() {
		if len(call.Args) == 2 {
			w.fill(node, call.Args[1])
		}
		return
	}
	if t := w.info.TypeOf(call); t != nil {
		for _, arg := range call.Args[1:] {
			w.storeInto(node, elementType(t), arg)
		}
	}
}

// carrier is the node whose values one expression of a type holding interface
// elements, or of a pointer to a place holding interface values, carries: a composite
// literal, a field, a variable, a part of one of them, the one result of a call, or what
// append gives. It is none for make and nil.
func (w *storeWalk) carrier(expr ast.Expr) (storeNode, bool) {
	t := w.info.TypeOf(expr)
	if t == nil {
		return storeNode{}, false
	}
	if held, points := pointedContainer(t); points {
		if e, isAddress := ast.Unparen(expr).(*ast.UnaryExpr); isAddress && e.Op == token.AND {
			return w.source(e.X, held)
		}
		return w.shared(addressedPlaces, held), true
	}
	if !holdsInterfaceElements(t) {
		return storeNode{}, false
	}
	switch e := ast.Unparen(expr).(type) {
	case *ast.CompositeLit:
		return w.literal(e), true
	case *ast.CallExpr:
		return w.calledContainer(e)
	}
	if node, isPart := w.part(expr, t); isPart {
		return node, true
	}
	return w.container(expr)
}

// pointedContainer is what t points to, where that is an interface or a container of
// interface values.
func pointedContainer(t types.Type) (types.Type, bool) {
	pointer, isPointer := types.Unalias(t).Underlying().(*types.Pointer)
	if !isPointer || !holdsInterface(pointer.Elem()) {
		return nil, false
	}
	return pointer.Elem(), true
}

// calledContainer is [storeWalk.carrier] for a call or a conversion.
func (w *storeWalk) calledContainer(call *ast.CallExpr) (storeNode, bool) {
	if tv := w.info.Types[call.Fun]; tv.IsType() && len(call.Args) == 1 {
		return w.carrier(call.Args[0])
	}
	if isAppend(w.info, call) {
		node := storeNode{at: w.sites.position(call.Lparen), param: placeNode}
		if !w.outside[node] {
			w.outside[node] = true
			w.fill(node, call)
		}
		return node, true
	}
	if results, held := w.resultsOf(call); held && len(results) == 1 {
		return results[0], true
	}
	return storeNode{}, false
}

// part is the node of an expression of type t that takes its value out of another: an
// element, a slice, what a channel sends, what a pointer points to, and what a type
// assertion finds, whose operand may hold more.
func (w *storeWalk) part(expr ast.Expr, t types.Type) (storeNode, bool) {
	switch e := ast.Unparen(expr).(type) {
	case *ast.IndexExpr:
		return w.carrier(e.X)
	case *ast.SliceExpr:
		return w.carrier(e.X)
	case *ast.StarExpr:
		return w.shared(addressedPlaces, t), true
	case *ast.UnaryExpr:
		if e.Op == token.ARROW {
			return w.carrier(e.X)
		}
	case *ast.TypeAssertExpr:
		if held := w.valueOf(e.X); held.from != nil {
			return *held.from, true
		}
	}
	return storeNode{}, false
}

// container is the node of one place holding interface elements an expression names.
func (w *storeWalk) container(expr ast.Expr) (storeNode, bool) {
	node, t, isPlace := w.place(expr)
	if !isPlace || !holdsInterfaceElements(t) {
		return storeNode{}, false
	}
	return node, true
}

// place is the node of the field one selector selects, of the variable holding
// interface elements one name names, or of what a pointer points to, with its type. An interface-typed variable is
// no place: what flows out of one is read only where it is a parameter
// ([storeWalk.valueOf]).
func (w *storeWalk) place(expr ast.Expr) (storeNode, types.Type, bool) {
	switch e := ast.Unparen(expr).(type) {
	case *ast.SelectorExpr:
		if field := selectedField(w.info, e); field != nil {
			return w.field(field), field.Type(), true
		}
	case *ast.Ident:
		v, isVar := w.info.ObjectOf(e).(*types.Var)
		if !isVar || v.IsField() || !holdsInterfaceElements(v.Type()) {
			break
		}
		node, isParam := w.parameter(v)
		if !isParam {
			node = storeNode{at: w.sites.of(v), param: placeNode}
		}
		return node, v.Type(), true
	case *ast.StarExpr:
		if t := w.info.TypeOf(e); t != nil && holdsInterface(t) {
			return w.shared(addressedPlaces, t), t, true
		}
	}
	return storeNode{}, nil, false
}

// field is the node of one field.
func (w *storeWalk) field(field *types.Var) storeNode {
	return storeNode{at: w.sites.of(field), param: placeNode}
}

// literal is the node of one composite literal.
func (w *storeWalk) literal(lit *ast.CompositeLit) storeNode {
	return storeNode{at: w.sites.position(lit.Lbrace), param: placeNode}
}

// parameter is the node of v where v is a parameter, other than a variadic one, of
// the enclosing function. A variadic one and one of a function literal are places as
// another variable is.
func (w *storeWalk) parameter(v *types.Var) (storeNode, bool) {
	if w.fn == nil || v == nil {
		return storeNode{}, false
	}
	sig := w.fn.Signature()
	for i := range sig.Params().Len() {
		if sig.Params().At(i) == v && (!sig.Variadic() || i < sig.Params().Len()-1) {
			return storeNode{at: w.sites.of(w.fn), param: i}, true
		}
	}
	return storeNode{}, false
}

// selectedField is the field one selector selects, and nil where it selects none.
func selectedField(info *types.Info, sel *ast.SelectorExpr) *types.Var {
	selection := info.Selections[sel]
	if selection == nil || selection.Kind() != types.FieldVal {
		return nil
	}
	field, _ := selection.Obj().(*types.Var)
	return field
}

// isAppend reports whether one call is to the append built-in.
func isAppend(info *types.Info, call *ast.CallExpr) bool {
	id, isIdent := ast.Unparen(call.Fun).(*ast.Ident)
	if !isIdent {
		return false
	}
	builtin, isBuiltin := info.Uses[id].(*types.Builtin)
	return isBuiltin && builtin.Name() == builtinAppend && len(call.Args) > 0
}

// valueOf is what one expression carries into an interface-typed place: its concrete
// type, with what it holds where it is a container of interface values
// ([storeWalk.carrier]), the interface-typed parameter of the enclosing function or the
// interface-typed variable it names, or the one result of the call it is. A value of a
// type parameter's type is stored as that type, which stands for its type arguments
// ([storedTypes.reaching]), and, where it names a parameter, for every argument the
// program passes for that parameter. A reflect handle carries [storeWalk.handle]'s
// node, or [untrackedHandle] where the stores do not follow it.
func (w *storeWalk) valueOf(expr ast.Expr) storedValue {
	expr = w.unconverted(expr)
	t := w.info.TypeOf(expr)
	if t == nil {
		return storedValue{}
	}
	if node, made := w.handle(expr); made {
		held := storedValue{from: &node}
		if !types.IsInterface(t) {
			held.concrete = t
		}
		return held
	}
	held := w.storedValueOf(expr, t)
	if held.from == nil && carriesHandle(t) {
		untracked := untrackedHandle
		held.from = &untracked
	}
	return held
}

// storedValueOf is [storeWalk.valueOf] for an expression of type t no call of reflect
// makes.
func (w *storeWalk) storedValueOf(expr ast.Expr, t types.Type) storedValue {
	var held storedValue
	if _, isParam := types.Unalias(t).(*types.TypeParam); isParam || !types.IsInterface(t) {
		held.concrete = t
	}
	if node, followed := w.source(expr, t); followed {
		held.from = &node
	}
	return held
}

// source is the node an expression of type t takes the interface values it is or holds
// from.
func (w *storeWalk) source(expr ast.Expr, t types.Type) (storeNode, bool) {
	if !types.IsInterface(t) {
		return w.carrier(expr)
	}
	if node, isParam := w.parameter(parameterNamed(w.info, expr)); isParam {
		return node, true
	}
	if node, isLocal := w.local(expr); isLocal {
		return node, true
	}
	if call, isCall := ast.Unparen(expr).(*ast.CallExpr); isCall {
		if results, held := w.resultsOf(call); held && len(results) == 1 {
			return results[0], true
		}
	}
	if node, isField := w.fieldRead(expr); isField {
		return node, true
	}
	return w.part(expr, t)
}

// unconverted is expr without the conversions to an interface type around it, which
// store the value they convert as it is. A conversion to a type parameter stores a
// value of the type argument, so it stays.
func (w *storeWalk) unconverted(expr ast.Expr) ast.Expr {
	for {
		call, isCall := ast.Unparen(expr).(*ast.CallExpr)
		if !isCall || len(call.Args) != 1 {
			return expr
		}
		fun, known := w.info.Types[call.Fun]
		if _, isParam := types.Unalias(fun.Type).(*types.TypeParam); !known || !fun.IsType() || isParam || !types.IsInterface(fun.Type) {
			return expr
		}
		expr = call.Args[0]
	}
}

// fieldRead is the node of the field one selector expression reads.
func (w *storeWalk) fieldRead(expr ast.Expr) (storeNode, bool) {
	sel, isSelector := ast.Unparen(expr).(*ast.SelectorExpr)
	if !isSelector {
		return storeNode{}, false
	}
	selection := w.info.Selections[sel]
	if selection == nil || selection.Kind() != types.FieldVal {
		return storeNode{}, false
	}
	field, isField := selection.Obj().(*types.Var)
	if !isField {
		return storeNode{}, false
	}
	return storeNode{at: w.sites.of(field), param: placeNode}, true
}

// store records one value stored in a node. A value of an unnamed basic type carries
// no member, so it is not kept.
func (w *storeWalk) store(node storeNode, value storedValue) {
	if value.concrete != nil {
		if _, basic := types.Unalias(value.concrete).(*types.Basic); !basic {
			w.direct[node] = append(w.direct[node], storedType{t: value.concrete, test: w.testSite()})
		}
	}
	if value.from != nil {
		w.link(node, *value.from, cmp.Or(value.concrete, value.as, anyType))
	}
}

// link records that one node holds what another holds, a value of type t: the same
// container, unless the value is an array, which is copied.
func (w *storeWalk) link(node, source storeNode, t types.Type) {
	if node != source {
		_, copied := types.Unalias(t).Underlying().(*types.Array)
		link := storedLink{node: source, test: w.testSite(), shares: !copied}
		if methodInterface(t) != nil {
			link.as = t
		}
		w.from[node] = append(w.from[node], link)
	}
}

// join records that two nodes hold what either holds.
func (w *storeWalk) join(a, b storeNode, t types.Type) {
	w.link(a, b, t)
	w.link(b, a, t)
}

// testSite is the node being read where it is in test code.
func (w *storeWalk) testSite() token.Pos {
	if w.test {
		return w.at
	}
	return token.NoPos
}

// call records what one call passes for every parameter of its callee that is an
// interface or holds interface elements: of each function and function literal the call
// reaches ([facts.Callees.All]), and of every function used as a value where it may
// reach another.
func (w *storeWalk) call(call *ast.CallExpr) {
	w.genericCall(call)
	t := w.info.TypeOf(call.Fun)
	if t == nil || w.info.Types[call.Fun].IsType() {
		return
	}
	sig, isFunc := t.Underlying().(*types.Signature)
	if !isFunc {
		return
	}
	if builtin, isBuiltin := w.info.Uses[calleeIdent(call.Fun)].(*types.Builtin); isBuiltin {
		switch builtin.Name() {
		case "panic":
			w.passed(call, sig, func(int, types.Type) storeNode { return w.shared(panicValues, anyType) }, 0)
		case "copy":
			w.copied(passedValues(w.info, call.Args))
		}
		return
	}
	callees, literals, all := w.callees.All(w.info, call)
	for _, callee := range callees {
		w.reached(call, callee)
	}
	for _, lit := range literals {
		w.passed(call, sig, func(i int, _ types.Type) storeNode { return w.literalParameter(lit, i) }, 0)
	}
	if !all {
		w.passed(call, sig, func(i int, t types.Type) storeNode { return w.handed(argumentsPassed, sig, i, t) }, 0)
	}
}

// copied reads what the built-in copy writes into its first operand.
func (w *storeWalk) copied(operands []passedValue) {
	into, carries := w.carriedBy(&operands[0])
	from, fills := w.carriedBy(&operands[1])
	if carries && fills {
		w.link(w.writes(into), from, operands[1].t)
	}
}

// carriedBy is [storeWalk.carrier] for one value a call passes.
func (w *storeWalk) carriedBy(passed *passedValue) (storeNode, bool) {
	if passed.several {
		return w.resultNode(passed)
	}
	return w.carrier(passed.expr)
}

// reached records what one call passes to one function it reaches.
func (w *storeWalk) reached(call *ast.CallExpr, callee facts.Callee) {
	sig := callee.Fn.Signature()
	if isAbstract(callee.Fn) {
		w.abstract[callee.Fn] = true
	}
	if _, contains := facts.StandardContainer(callee.Fn); contains {
		node := w.containerOf(call.Fun)
		w.passed(call, sig, func(int, types.Type) storeNode { return node }, callee.Shift)
		for param := range sig.Params().Variables() { // sync.Map's Range
			if passed := signatureOf(param.Type()); passed != nil {
				w.calledWith(node, passed)
			}
		}
		return
	}
	if to, holds := w.receiverOf(callee.Fn); holds && callee.Shift == 1 && len(call.Args) > 0 {
		w.receiveFrom(to, &passedValues(w.info, call.Args)[0])
	}
	w.passed(call, sig, func(i int, _ types.Type) storeNode { return w.parameterOf(callee.Fn, i) }, callee.Shift)
}

// passed records what one call passes for each parameter of sig that holds interface
// values, in the node at gives for the parameter's index and type, the call's first
// shift arguments supplying none: an argument each, the results of the one call that
// is its argument, and for a variadic parameter each element or the slice it spreads.
func (w *storeWalk) passed(call *ast.CallExpr, sig *types.Signature, at func(i int, t types.Type) storeNode, shift int) {
	var results *types.Tuple
	var nodes []storeNode
	count := len(call.Args)
	if count == 1 {
		if tuple, isTuple := w.info.TypeOf(call.Args[0]).(*types.Tuple); isTuple {
			results, nodes, _ = w.tupleOf(call.Args[0], tuple.Len())
			count = tuple.Len()
		}
	}
	for i := shift; i < count; i++ {
		index, supplies := parameterAt(sig, i-shift)
		if !supplies {
			continue
		}
		t := sig.Params().At(index).Type()
		if !holdsInterface(t) {
			continue
		}
		node := at(index, t)
		if sig.Variadic() && index == sig.Params().Len()-1 && !call.Ellipsis.IsValid() {
			t = elementType(t)
		}
		if results != nil {
			w.storeResult(node, t, results.At(i).Type(), nodes[i])
		} else if i < len(call.Args) {
			w.storeInto(node, t, call.Args[i])
		}
	}
}

// calleeIdent is the identifier one call's callee expression names it by: the name
// itself, or the selector of a qualified or selected one, through an instantiation.
func calleeIdent(fun ast.Expr) *ast.Ident {
	switch f := ast.Unparen(fun).(type) {
	case *ast.IndexExpr:
		return calleeIdent(f.X)
	case *ast.IndexListExpr:
		return calleeIdent(f.X)
	case *ast.SelectorExpr:
		return f.Sel
	case *ast.Ident:
		return f
	default:
		return nil
	}
}
