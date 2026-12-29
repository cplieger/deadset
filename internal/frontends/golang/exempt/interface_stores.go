package exempt

import (
	"cmp"
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/gotypes"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
)

// storeNode is one place the analysed program stores interface values in, keyed by
// where it is written: a field, a variable or a composite literal, or one parameter
// of one function, which holds every argument the program passes for it. A variable
// holding a function stands for the function: its parameter i holds what a call
// through the variable passes, and is the parameter of each function literal the
// program assigns to the variable ([storeWalk.bindLiteral]).
type storeNode struct {
	at    token.Position
	param int // the parameter's index, or placeNode
}

// placeNode marks a node that is no parameter, and resultNode the first result of a
// function: result i is resultNode - i.
const (
	placeNode  = -1
	resultNode = -2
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
	interfaces *interfaceFlow
	direct     map[storeNode][]types.Type
	from       map[storeNode][]storeNode
	memo       map[storeNode][]types.Type
	spelled    map[types.Type]string // [storedTypes.spell]'s answers

	// called is every identifier a call names as its callee, and valued every
	// function or method some other identifier uses as a value.
	called map[*ast.Ident]bool
	valued map[*types.Func]bool

	// outside is every node [storedTypes.unfollowed] and [storeWalk.outsideResult]
	// have filled.
	outside map[storeNode]bool

	printed map[printedOperand][]*types.Var // [printedFields]'s answers

	// abstract is every interface method a call takes a result of.
	abstract map[*types.Func]bool

	// literalParams is the node of each parameter of a function literal the program
	// assigns to a variable.
	literalParams map[*types.Var]storeNode

	// own is the program's package paths, described the reflect handle each call
	// of reflect.TypeFor, reflect.TypeOf and reflect.ValueOf makes, at the call's
	// node, and handleFrom the links only a handle's reading follows
	// ([handleScan.drain]).
	own        map[string]bool
	described  map[storeNode]reflectOrigin
	handleFrom map[storeNode][]storeNode
}

// storedValue is what one expression carries into a place: a concrete type, the node
// whose values it carries, or both for a container of interface values.
type storedValue struct {
	concrete types.Type
	from     *storeNode
}

// storeWalk reads the stores of one declaration against the function that encloses
// them.
type storeWalk struct {
	*storedTypes
	info *types.Info
	fn   *types.Func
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
		interfaces: in.interfaces,
		direct:     make(map[storeNode][]types.Type),
		from:       make(map[storeNode][]storeNode),
		memo:       make(map[storeNode][]types.Type),
		spelled:    make(map[types.Type]string),
		called:     make(map[*ast.Ident]bool),
		valued:     make(map[*types.Func]bool),
		outside:    make(map[storeNode]bool),
		printed:    make(map[printedOperand][]*types.Var),
		abstract:   make(map[*types.Func]bool),

		literalParams: make(map[*types.Var]storeNode),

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
				w := &storeWalk{storedTypes: in.stored, info: p.TypesInfo, fn: enclosingFunc(p.TypesInfo, decl)}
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

// link joins the stores once every declaration is read: the parameters and the results
// of functions used as values, and the results of the implementations of interface
// methods a call takes a result of.
func (s *storedTypes) link(in *Program) {
	w := &storeWalk{storedTypes: s}
	for fn := range s.valued {
		sig := fn.Signature()
		for i := range sig.Params().Len() {
			if param := sig.Params().At(i); holdsInterface(param.Type()) {
				w.link(storeNode{at: s.sites.of(fn), param: i}, s.shared(argumentsPassed, param.Type()))
			}
		}
		for i := range sig.Results().Len() {
			if t := sig.Results().At(i).Type(); holdsInterface(t) {
				w.link(s.shared(resultsReturned, t), w.result(fn, i))
			}
		}
	}
	s.linkImplementations(in.Facts.Readings(), programNamedTypes(in))
}

// sharedPlace names what the values of one shared node pass through.
type sharedPlace string

const (
	argumentsPassed sharedPlace = "arguments of function values"
	resultsReturned sharedPlace = "results of function values"
	addressedPlaces sharedPlace = "addressed places"
	containerValues sharedPlace = "standard containers" // a panic's among them, which recover hands back
)

// anyType is the type every value of a standard container has.
var anyType = types.Universe.Lookup("any").Type()

// shared is the node of every value of one interface type that passes through one kind
// of place.
func (s *storedTypes) shared(place sharedPlace, t types.Type) storeNode {
	return storeNode{at: token.Position{Filename: "<" + string(place) + " of " + s.interfaces.key(heldInterface(t)) + ">"}, param: placeNode}
}

// unfollowed is the node of what an expression of interface type t holds that the
// stores do not follow: every type the program gives a value of t
// ([interfaceFlow.dynamicTypes]), and any reflect handle where one is among them.
func (s *storedTypes) unfollowed(t types.Type) storeNode {
	t = heldInterface(t)
	node := storeNode{at: token.Position{Filename: "<" + s.interfaces.key(t) + ">"}, param: placeNode}
	if !s.outside[node] {
		s.outside[node] = true
		for _, one := range append([]types.Type{t}, s.typeArgs.Bindings(t)...) {
			if types.IsInterface(one) {
				s.direct[node] = append(s.direct[node], s.interfaces.dynamicTypes(one)...)
			}
		}
		if carriesHandle(t) || slices.ContainsFunc(s.direct[node], carriesHandle) {
			s.from[node] = []storeNode{untrackedHandle}
		}
	}
	return node
}

func isAbstract(fn *types.Func) bool {
	recv := fn.Signature().Recv()
	return recv != nil && types.IsInterface(recv.Type())
}

// linkImplementations fills each interface-typed result of an interface method a call
// takes a result of from the same result of every method of the program's defined
// types implementing it, because the call stands for each of them.
func (s *storedTypes) linkImplementations(readings *facts.Readings, named []*types.Named) {
	methods := slices.SortedFunc(maps.Keys(s.abstract), func(a, b *types.Func) int { return cmp.Compare(a.Pos(), b.Pos()) })
	w := &storeWalk{storedTypes: s}
	for _, method := range methods {
		iface, returns := returnsInterface(method)
		if !returns {
			continue
		}
		for _, t := range named {
			if impl, implements := implementation(readings, t, iface, method); implements {
				w.linkResults(method, impl)
			}
		}
	}
}

// returnsInterface is the interface one interface method is declared by, where the
// method is written in a file and one of its results is an interface.
func returnsInterface(method *types.Func) (*types.Interface, bool) {
	iface, isInterface := method.Signature().Recv().Type().Underlying().(*types.Interface)
	if !method.Pos().IsValid() || !isInterface {
		return nil, false
	}
	return iface, slices.ContainsFunc(slices.Collect(method.Signature().Results().Variables()),
		func(v *types.Var) bool { return holdsInterface(v.Type()) })
}

// linkResults fills each interface-typed result of one interface method from the same
// result of one implementation.
func (w *storeWalk) linkResults(method, impl *types.Func) {
	results := method.Signature().Results()
	for i := range results.Len() {
		if holdsInterface(results.At(i).Type()) {
			w.link(w.result(method, i), w.result(impl, i))
		}
	}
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

// programNamedTypes is every non-generic defined type the analysed program declares at
// package level that is not an interface, in package and then name order.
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
			found = append(found, s.reaching(w.result(callee, i))...)
		case !literal:
			found = append(found, s.reaching(s.shared(resultsReturned, t))...)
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

// of is the types the program stores in one field, and nil for a field that holds
// no interface.
func (s *storedTypes) of(field *types.Var) []types.Type {
	if s == nil || !holdsInterface(field.Type()) {
		return nil
	}
	return s.reaching(storeNode{at: s.sites.of(field), param: placeNode})
}

// argument is the types the program stores in the value one argument expression
// carries, where that value is a slice, an array or a map holding interface values:
// a composite literal, a field, or a variable, a parameter of fn among them.
func (s *storedTypes) argument(info *types.Info, fn *types.Func, arg ast.Expr) []types.Type {
	if s == nil {
		return nil
	}
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	node, carries := w.carrier(arg)
	if !carries {
		return nil
	}
	return s.reaching(node)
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
	if held := w.valueOf(arg); held.from != nil {
		return s.reaching(*held.from)
	}
	return nil
}

// result is the concrete types result i of the one call expr is carries, where it is or
// holds an interface value.
func (s *storedTypes) result(info *types.Info, fn *types.Func, expr ast.Expr, i int) []types.Type {
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	call, isCall := ast.Unparen(expr).(*ast.CallExpr)
	if !isCall {
		return nil
	}
	results, isTuple := info.TypeOf(call).(*types.Tuple)
	nodes, resolved := w.resultsOf(call)
	if !isTuple || !resolved || i >= len(nodes) || !holdsInterface(results.At(i).Type()) {
		return nil
	}
	return s.reaching(nodes[i])
}

// held is [storedTypes.value] for an argument that names no parameter of fn: what a
// local or a call carries, which no caller's argument records at its own site.
func (s *storedTypes) held(info *types.Info, fn *types.Func, arg ast.Expr) []types.Type {
	if s == nil {
		return nil
	}
	w := &storeWalk{storedTypes: s, info: info, fn: fn}
	if _, isParam := w.declaredParameter(parameterNamed(info, arg)); isParam {
		return nil
	}
	return s.value(info, fn, arg)
}

// reaching is every concrete type stored in one node or in a node it is filled from,
// each once, a type built from type parameters followed by the type arguments the
// program instantiates them with.
func (s *storedTypes) reaching(n storeNode) []types.Type {
	if held, known := s.memo[n]; known {
		return held
	}
	var found []types.Type
	keys := make(map[string]bool)
	add := func(held []types.Type) {
		for _, t := range held {
			if key := s.spell(t); !keys[key] {
				keys[key] = true
				found = append(found, t)
			}
		}
	}
	seen := make(map[storeNode]bool)
	for queue := []storeNode{n}; len(queue) > 0; queue = queue[1:] {
		one := queue[0]
		held, known := s.memo[one]
		switch {
		case seen[one]:
		case known:
			add(held)
		default:
			for _, t := range s.direct[one] {
				add(append([]types.Type{t}, s.typeArgs.Bindings(t)...))
			}
			queue = append(queue, s.from[one]...)
		}
		seen[one] = true
	}
	s.memo[n] = found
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
// container of any depth holds.
func heldInterface(t types.Type) types.Type {
	for !types.IsInterface(t) {
		t = elementType(t)
	}
	return t
}

// holdsInterfaceElements reports whether t is a slice, an array, a map or a channel
// whose element is an interface, or such a container in turn. A container's node holds
// the values of the ones it holds.
func holdsInterfaceElements(t types.Type) bool {
	held := elementType(t)
	for held != nil && !types.IsInterface(held) {
		held = elementType(held)
	}
	return held != nil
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
	switch n := n.(type) {
	case *ast.CompositeLit:
		w.compositeLit(n)
	case *ast.AssignStmt:
		w.assign(n)
	case *ast.ValueSpec:
		w.valueSpec(n)
	case *ast.CallExpr:
		w.call(n)
		w.converted(n)
		w.called[calleeIdent(n.Fun)] = true
	case *ast.Ident:
		if fn, isFunc := w.info.Uses[n].(*types.Func); isFunc && !w.called[n] {
			w.valued[fn] = true
		}
	case *ast.ReturnStmt:
		w.returnStmt(n, stack)
	case *ast.RangeStmt:
		w.ranged(n)
	case *ast.TypeSwitchStmt:
		w.switched(n)
	case *ast.SendStmt:
		w.send(n)
	case *ast.UnaryExpr:
		w.addressed(n, stack)
	case *ast.FuncLit:
		w.literalParameters(n)
	}
}

// send reads the value one statement sends as stored in the channel.
func (w *storeWalk) send(n *ast.SendStmt) {
	if node, t, holds := w.place(n.Chan); holds && holdsInterfaceElements(t) {
		w.storeInto(node, elementType(t), n.Value)
	}
}

// literalParameters gives each parameter of one function literal that holds interface
// values what calls through a function value pass, beside what the variable it is given
// to is called with ([storeWalk.bindLiteral]).
func (w *storeWalk) literalParameters(lit *ast.FuncLit) {
	sig, typed := w.info.TypeOf(lit).(*types.Signature)
	if !typed {
		return
	}
	for param := range sig.Params().Variables() {
		if !holdsInterface(param.Type()) {
			continue
		}
		node, bound := w.literalParams[param]
		if !bound {
			node = storeNode{at: w.sites.of(param), param: placeNode}
			w.literalParams[param] = node
		}
		w.link(node, w.shared(argumentsPassed, param.Type()))
	}
}

// ranged reads what one range clause assigns: the elements of a container, and what
// the function a clause ranges over passes on.
func (w *storeWalk) ranged(n *ast.RangeStmt) {
	key, value := facts.RangeTypes(w.info.TypeOf(n.X))
	for i, assigned := range []ast.Expr{n.Key, n.Value} {
		node, t, holds := w.target(assigned)
		if !holds {
			continue
		}
		elements, carries := w.carrier(n.X)
		switch iterated := []types.Type{key, value}[i]; {
		case carries && (i == 1 || value == nil):
			w.link(node, elements)
		case iterated != nil && holdsInterface(iterated):
			w.link(node, w.shared(argumentsPassed, t))
			if source, passes := w.genericCall(n.X); passes {
				w.link(node, source)
			}
		}
	}
}

// switched reads the operand of one type switch as stored in the variable each of its
// clauses declares, which are written at one position.
func (w *storeWalk) switched(n *ast.TypeSwitchStmt) {
	x := switchedValue(n)
	for _, stmt := range n.Body.List {
		if v, declares := w.info.Implicits[stmt].(*types.Var); declares && x != nil && holdsInterface(v.Type()) {
			w.passOn(storeNode{at: w.sites.of(v), param: placeNode}, w.valueOf(x))
		}
	}
}

// passOn records that one node holds what another expression holds of interface values,
// whatever its own type is.
func (w *storeWalk) passOn(node storeNode, value storedValue) {
	if value.from != nil {
		w.link(node, *value.from)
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
	node, t, holds := w.target(n.X)
	if !holds {
		return
	}
	if !w.filledOutside(n, stack) {
		shared := w.shared(addressedPlaces, t)
		w.link(node, shared)
		w.link(shared, node)
	} else if iface, _ := heldInterface(t).Underlying().(*types.Interface); iface.NumMethods() > 0 {
		w.link(node, w.unfollowed(t))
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
			w.link(w.field(to.Field(i)), w.field(from.Field(i)))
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
				w.returned(ret, sig.Results(), func(i int) storeNode { return w.shared(resultsReturned, sig.Results().At(i).Type()) })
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
			w.link(at(i), named)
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
		w.link(node, from)
	case types.IsInterface(result):
		w.link(node, from)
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
				w.link(node, source)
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
		return node, w.info.TypeOf(lhs), holds
	}
	node, t, isPlace := w.place(lhs)
	return node, t, isPlace && holdsInterface(t)
}

// resultsOf is the result nodes of one call: of the function it names, or of the
// function values it may call through.
func (w *storeWalk) resultsOf(call *ast.CallExpr) ([]storeNode, bool) {
	callees, all := w.callees.All(w.info, call)
	for _, callee := range callees {
		if isAbstract(callee.Fn) {
			w.abstract[callee.Fn] = true
		}
	}
	t := w.info.TypeOf(call.Fun)
	if t == nil {
		return nil, false
	}
	sig, isSignature := t.Underlying().(*types.Signature)
	if !isSignature {
		return nil, false
	}
	place := resultsReturned
	if builtin, isBuiltin := w.info.Uses[calleeIdent(call.Fun)].(*types.Builtin); isBuiltin && builtin.Name() == "recover" {
		place = containerValues
	}
	nodes := make([]storeNode, sig.Results().Len())
	for i := range nodes {
		held := sig.Results().At(i).Type()
		if all {
			nodes[i] = w.resultOfAll(call, callees, i, held)
		} else if holdsInterface(held) {
			nodes[i] = w.shared(place, held)
		}
	}
	return nodes, true
}

// resultOfAll is the node of result i, of type t, of the functions one call may reach.
func (w *storeWalk) resultOfAll(call *ast.CallExpr, callees []facts.Callee, i int, t types.Type) storeNode {
	if len(callees) == 1 {
		return w.resultOf(call, callees[0].Fn, i, t)
	}
	node := storeNode{at: w.sites.position(call.Lparen), param: resultNode - i}
	if !w.outside[node] {
		w.outside[node] = true
		for _, callee := range callees {
			w.link(node, w.resultOf(call, callee.Fn, i, t))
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
	_, contains := facts.StandardContainer(callee)
	if source, passes := w.genericCall(call); passes {
		return source
	}
	if iface, _ := heldInterface(t).Underlying().(*types.Interface); !w.outside[node] {
		w.outside[node] = true
		switch {
		case contains || callee.FullName() == "(context.Context).Value":
			w.link(node, w.shared(containerValues, t))
		case iface.NumMethods() > 0 && callee.Pkg().Path() != reflectPackage:
			w.link(node, w.unfollowed(t))
		}
	}
	return node
}

// genericCall is the node of what a call of a generic function outside the program
// passes it, which its results hold: slices.Clone's argument, maps.Values's and what
// slices.Collect is given of it.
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
			w.link(node, source)
		} else if t != nil && holdsInterface(t) {
			w.storeInto(node, t, arg)
		} else if sig := signatureOf(t); sig != nil {
			w.calledWith(node, sig)
		}
	}
	return node, true
}

// calledWith records that a function value of signature sig is called with what node
// holds, and that node holds what it returns.
func (w *storeWalk) calledWith(node storeNode, sig *types.Signature) {
	for param := range sig.Params().Variables() {
		if holdsInterface(param.Type()) {
			w.link(w.shared(argumentsPassed, param.Type()), node)
		}
	}
	for result := range sig.Results().Variables() {
		if holdsInterface(result.Type()) {
			w.link(node, w.shared(resultsReturned, result.Type()))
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
		for _, elt := range lit.Elts {
			if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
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

// assign reads the stores one assignment makes into a place, or into an index of
// one, and the function literals it gives variables.
func (w *storeWalk) assign(s *ast.AssignStmt) {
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
		w.bindLiteral(lhs, s.Rhs[i])
		if node, t, holds := w.target(lhs); holds {
			w.storeInto(node, t, s.Rhs[i])
		}
	}
}

// valueSpec reads the stores one variable declaration makes, and the function
// literals it gives variables.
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
		w.bindLiteral(name, spec.Values[i])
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
		w.store(node, w.valueOf(value))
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
			w.link(node, source)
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
// elements carries: a composite literal, a field, a variable, a part of one of them,
// the one result of a call, or what append gives. It is none for make and nil.
func (w *storeWalk) carrier(expr ast.Expr) (storeNode, bool) {
	t := w.info.TypeOf(expr)
	if t == nil || !holdsInterfaceElements(t) {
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

// bindLiteral records the parameters of the function literal an assignment or a
// declaration gives a variable, at the variable's nodes.
func (w *storeWalk) bindLiteral(target, value ast.Expr) {
	lit, isLiteral := ast.Unparen(value).(*ast.FuncLit)
	id, isIdent := ast.Unparen(target).(*ast.Ident)
	if !isLiteral || !isIdent {
		return
	}
	v, isVar := w.info.ObjectOf(id).(*types.Var)
	sig, typed := w.info.TypeOf(lit).(*types.Signature)
	if !isVar || !typed {
		return
	}
	for i := range sig.Params().Len() {
		if !sig.Variadic() || i < sig.Params().Len()-1 {
			w.literalParams[sig.Params().At(i)] = storeNode{at: w.sites.of(v), param: i}
		}
	}
}

// parameter is the node of v where v is a parameter, other than a variadic one, of
// the enclosing function or of a function literal a variable holds.
func (w *storeWalk) parameter(v *types.Var) (storeNode, bool) {
	if node, declared := w.declaredParameter(v); declared {
		return node, true
	}
	node, bound := w.literalParams[v]
	return node, bound
}

// declaredParameter is [storeWalk.parameter] for the enclosing function alone.
func (w *storeWalk) declaredParameter(v *types.Var) (storeNode, bool) {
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
			w.direct[node] = append(w.direct[node], value.concrete)
		}
	}
	if value.from != nil {
		w.link(node, *value.from)
	}
}

// link records that one node holds what another holds.
func (w *storeWalk) link(node, source storeNode) {
	if node != source {
		w.from[node] = append(w.from[node], source)
	}
}

// call records what one call passes for every parameter of its callee that is an
// interface or holds interface elements: of each function the call reaches
// ([facts.Callees.Of]), of a variable it calls through, whose nodes hold the parameters
// of a function literal the variable is given ([storeWalk.bindLiteral]), and of every
// function used as a value where it may reach another.
func (w *storeWalk) call(call *ast.CallExpr) {
	w.genericCall(call)
	callees, all := w.callees.All(w.info, call)
	for _, callee := range callees {
		w.arguments(call, callee.Fn.Signature(), callee.Fn, callee.Shift)
	}
	t := w.info.TypeOf(call.Fun)
	if t == nil || w.info.Types[call.Fun].IsType() {
		return
	}
	sig, isFunc := t.Underlying().(*types.Signature)
	if !isFunc {
		return
	}
	switch callee := resolveObject(w.info, call.Fun).(type) {
	case *types.Func:
		if _, contains := facts.StandardContainer(callee); contains {
			w.passed(call, sig, containerValues)
			w.link(w.shared(argumentsPassed, anyType), w.shared(containerValues, anyType)) // sync.Map's Range
		}
		return
	case *types.Builtin:
		if callee.Name() == "panic" {
			w.passed(call, sig, containerValues)
		}
		return
	case *types.Var:
		if !callee.IsField() {
			w.arguments(call, sig, callee, 0)
		}
	}
	if !all {
		w.passed(call, sig, argumentsPassed)
	}
}

// passed records what one call passes for a parameter of sig that holds interface
// values in the shared node of place.
func (w *storeWalk) passed(call *ast.CallExpr, sig *types.Signature, place sharedPlace) {
	for i, arg := range call.Args {
		if t := gotypes.ParameterType(sig, i, call.Ellipsis.IsValid()); t != nil && holdsInterface(t) {
			w.storeInto(w.shared(place, t), t, arg)
		}
	}
}

// arguments records what one call passes for the parameters of callee's signature
// sig, its first shift arguments supplying none.
func (w *storeWalk) arguments(call *ast.CallExpr, sig *types.Signature, callee types.Object, shift int) {
	last := sig.Params().Len() - 1
	if sig.Variadic() {
		w.variadic(call, sig.Params().At(last), last+shift)
	}
	for i, arg := range call.Args {
		if i < shift {
			continue
		}
		at, supplies := parameterAt(sig, i-shift)
		if !supplies || (sig.Variadic() && at == last) {
			continue
		}
		t := sig.Params().At(at).Type()
		if holdsInterface(t) {
			w.storeInto(storeNode{at: w.sites.of(callee), param: at}, t, arg)
		}
	}
}

// variadic records what one call passes for a variadic parameter from its argument at
// first on: each element, or the slice the call spreads.
func (w *storeWalk) variadic(call *ast.CallExpr, param *types.Var, first int) {
	if !holdsInterfaceElements(param.Type()) {
		return
	}
	node := storeNode{at: w.sites.of(param), param: placeNode}
	for i := first; i < len(call.Args); i++ {
		if call.Ellipsis.IsValid() {
			w.fill(node, call.Args[i])
		} else {
			w.storeInto(node, elementType(param.Type()), call.Args[i])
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
