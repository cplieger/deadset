package exempt

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// untrackedHandle is the node of every reflect handle whose making the stores do not
// follow: one a function outside the program returns, which may be any handle it was
// ever given, or one read where no store is recorded. A handle reading it may hold
// any handle the program makes.
var untrackedHandle = storeNode{at: token.Position{Filename: "<untracked reflect handle>"}, param: placeNode}

// carriesHandle reports whether t is reflect.Type or reflect.Value, or
// reflect.StructField or reflect.Method, whose fields hold one.
func carriesHandle(t types.Type) bool {
	return isReflectHandle(t) || isReflectNamed(t, reflectStructField) || isReflectNamed(t, "Method")
}

// holdsHandles reports whether t carries a reflect handle ([carriesHandle]) or is a
// slice, an array or a map whose element does.
func holdsHandles(t types.Type) bool {
	if carriesHandle(t) {
		return true
	}
	switch u := types.Unalias(t).Underlying().(type) {
	case *types.Slice:
		return carriesHandle(u.Elem())
	case *types.Array:
		return carriesHandle(u.Elem())
	case *types.Map:
		return carriesHandle(u.Elem())
	}
	return false
}

// handle is the node of the reflect handle one expression makes: for a call of
// reflect.TypeFor, reflect.TypeOf or reflect.ValueOf, the call's own, which describes
// what the call is given; for any other call of reflect giving a handle, and a field
// of a StructField or a Method that holds a handle, a node filled from each handle it
// derives from; and for a call of a function outside the program giving one,
// [untrackedHandle]. A field's node also holds what the program stores in the field,
// which may be a value of its own type that is no handle the program made.
func (w *storeWalk) handle(expr ast.Expr) (storeNode, bool) {
	switch e := ast.Unparen(expr).(type) {
	case *ast.CallExpr:
		return w.handleCall(e)
	case *ast.SelectorExpr:
		field := selectedField(w.info, e)
		if field == nil || !carriesHandle(w.info.TypeOf(e.X)) || !carriesHandle(field.Type()) {
			return storeNode{}, false
		}
		node := storeNode{at: w.sites.position(e.Sel.Pos()), param: placeNode}
		w.deriveHandle(node, e.X)
		w.store(node, w.storedValueOf(e, field.Type()))
		return node, true
	}
	return storeNode{}, false
}

// handleCall is [storeWalk.handle] for a call.
func (w *storeWalk) handleCall(call *ast.CallExpr) (storeNode, bool) {
	fn, isFunc := resolveObject(w.info, call.Fun).(*types.Func)
	if !isFunc || fn.Pkg() == nil {
		return storeNode{}, false
	}
	node := storeNode{at: w.sites.position(call.Lparen), param: placeNode}
	switch {
	case isReflectFunction(fn, reflectTypeFor):
		t, is := reflectInstance(w.info, call.Fun, reflectTypeFor)
		if !is {
			return storeNode{}, false
		}
		w.described[node] = reflectOrigin{t: t, expr: call, info: w.info, fn: w.fn, exact: true}
		return node, true
	case (isReflectFunction(fn, reflectTypeOf) || isReflectFunction(fn, reflectValueOf)) && len(call.Args) == 1:
		if t := w.info.TypeOf(call.Args[0]); t != nil {
			w.described[node] = reflectOrigin{t: t, expr: call.Args[0], info: w.info, fn: w.fn}
		}
		return node, true
	case !carriesHandle(w.info.TypeOf(call)):
		return storeNode{}, false
	case fn.Pkg().Path() == reflectPackage:
		w.deriveCall(node, call)
		return node, true
	case !w.own[fn.Pkg().Path()]:
		return untrackedHandle, true
	}
	return storeNode{}, false
}

// deriveCall links the node of a handle one call of reflect gives to what its
// receiver and its arguments hold.
func (w *storeWalk) deriveCall(node storeNode, call *ast.CallExpr) {
	if sel, isSelector := ast.Unparen(call.Fun).(*ast.SelectorExpr); isSelector {
		if selection := w.info.Selections[sel]; selection != nil && selection.Kind() == types.MethodVal {
			w.deriveHandle(node, sel.X)
		}
	}
	for _, arg := range call.Args {
		w.deriveHandle(node, arg)
	}
}

// deriveHandle links a derived handle's node to what one operand it derives from
// holds, where the operand holds handles.
func (w *storeWalk) deriveHandle(node storeNode, operand ast.Expr) {
	if source, holds := w.handleSource(operand); holds {
		w.handleFrom[node] = append(w.handleFrom[node], source)
	}
}

// handleSource is the node whose handles one expression holding them carries, and
// [untrackedHandle] where the stores do not follow it.
func (w *storeWalk) handleSource(expr ast.Expr) (storeNode, bool) {
	t := w.info.TypeOf(expr)
	if t == nil {
		return storeNode{}, false
	}
	held := w.valueOf(expr)
	switch {
	case held.from != nil:
		return *held.from, true
	case holdsHandles(t):
		return untrackedHandle, true
	}
	return storeNode{}, false
}

// handoff is one value the program hands a package outside it: an argument or the
// receiver of a call of one of its functions, or a value a method answering one of
// its interfaces returns. Each type a reflect handle the value holds describes, and
// each type reachable from one, can have its methods read there through reflection.
type handoff struct {
	decl   ast.Decl
	expr   ast.Expr
	info   *types.Info
	fn     *types.Func
	detail string
	pkgs   []*types.Package
}

// handOff records the arguments and the receiver one call hands each function it
// reaches outside the program, other than reflect's, which read no interface of a
// package of their caller.
func (r *declarationReader) handOff(call *ast.CallExpr) {
	callees, _ := r.flow.kept.in.callees(r.info, call)
	for _, callee := range callees {
		pkg := callee.Fn.Pkg()
		if pkg == nil || r.flow.own[pkg.Path()] || pkg.Path() == reflectPackage {
			continue
		}
		handed := call.Args
		if callee.Recv != nil {
			handed = append(slices.Clone(handed), callee.Recv)
		}
		for _, expr := range handed {
			r.handTo(expr, []*types.Package{pkg}, "passed in a reflect handle to "+callee.Fn.FullName())
		}
	}
}

// handReturned records the values one return statement of a method answering an
// outside interface hands the interface's package.
func (r *declarationReader) handReturned(ret *ast.ReturnStmt) {
	for _, value := range ret.Results {
		r.handTo(value, r.returns.reach.outside, "returned in a reflect handle "+strings.TrimPrefix(r.returns.detail, "returned "))
	}
}

// handTo records one value handed over, unless its type is basic and so holds no
// handle.
func (r *declarationReader) handTo(expr ast.Expr, pkgs []*types.Package, detail string) {
	t := r.info.TypeOf(expr)
	if t == nil {
		return
	}
	if _, basic := t.Underlying().(*types.Basic); basic {
		return
	}
	r.flow.graph.handoffs = append(r.flow.graph.handoffs,
		handoff{info: r.info, decl: r.decl, fn: r.enclosing, expr: expr, pkgs: pkgs, detail: detail})
}

// keepHanded records, for every handoff, the methods by which each type reachable
// from what the handles the value holds describe ([encodingFlow.reflectReach])
// satisfies an interface the receiving package can name ([encodingFlow.outsideMethods]).
func (f *encodingFlow) keepHanded() error {
	if len(f.graph.reflected) == 0 && len(f.graph.described) == 0 {
		return nil
	}
	for i := range f.graph.handoffs {
		h := &f.graph.handoffs[i]
		held := f.handedHandles(h)
		if held.empty() {
			continue
		}
		site, err := f.kept.site(h.expr.Pos())
		if err != nil {
			return err
		}
		for _, pkg := range h.pkgs {
			for _, m := range f.handedTo(held, pkg) {
				f.kept.record(m, &site, h.detail)
			}
		}
	}
	return nil
}

// handleAnswers is what the parts of handed values hold of reflect handles, and what
// follows from it. A set of handles has a bit for each origin, by its index in origins,
// and [anyHandle] for one whose origin the stores do not follow, which may be any the
// program makes.
type handleAnswers struct {
	origins []reflectOrigin
	indexes map[reflectOrigin]int
	held    map[handlePart]egBits
	reached map[string][]*types.Named
	methods map[handedMethods][]*types.Func
}

func newHandleAnswers() handleAnswers {
	return handleAnswers{
		origins: make([]reflectOrigin, anyHandle+1),
		indexes: make(map[reflectOrigin]int),
		held:    make(map[handlePart]egBits),
		reached: make(map[string][]*types.Named),
		methods: make(map[handedMethods][]*types.Func),
	}
}

// anyHandle is the bit of a handle that may be any the program makes.
const anyHandle = 0

// originSet is the set of one origin.
func (h *handleAnswers) originSet(origin reflectOrigin) egBits {
	at, known := h.indexes[origin]
	if !known {
		at = len(h.origins)
		h.origins = append(h.origins, origin)
		h.indexes[origin] = at
	}
	return egBits(nil).with(at)
}

// handlePart is one place, or one type of a value, that a reflect handle may be in.
type handlePart struct {
	node storeNode
	t    types.Type // nil for a place
}

// handedMethods is one question [encodingFlow.handedTo] answers: the handles, spelled,
// and the package that gets them.
type handedMethods struct {
	held string
	pkg  *types.Package
}

// handedTo is the methods by which each type the handles describe satisfies an interface
// one package can name.
func (f *encodingFlow) handedTo(held egBits, pkg *types.Package) []*types.Func {
	key := handedMethods{held: fmt.Sprint(held), pkg: pkg}
	found, known := f.handles.methods[key]
	if known {
		return found
	}
	for _, named := range f.describedBy(key.held, held) {
		all, ids := f.outsideMethods(named, reach{outside: []*types.Package{pkg}})
		for m := range named.Origin().Methods() {
			if (all && m.Exported()) || ids[m.Id()] {
				found = append(found, m)
			}
		}
	}
	f.handles.methods[key] = found
	return found
}

// describedBy is each type reachable from what the handles of one set describe, by the
// set's spelling.
func (f *encodingFlow) describedBy(spelled string, held egBits) []*types.Named {
	reached, known := f.handles.reached[spelled]
	if known {
		return reached
	}
	var origins []reflectOrigin
	held.each(func(i int) {
		if i == anyHandle {
			origins = slices.Concat(f.graph.reflected, f.graph.described)
		} else if !held.has(anyHandle) {
			origins = append(origins, f.handles.origins[i])
		}
	})
	reached = f.reflectReach(origins)
	f.handles.reached[spelled] = reached
	return reached
}

// handedHandles is what one handed value holds of reflect handles ([handleScan]).
func (f *encodingFlow) handedHandles(h *handoff) egBits {
	s := &handleScan{f: f, w: &storeWalk{storedTypes: f.graph.stored, info: h.info, fn: h.fn}}
	if fd, isFunc := h.decl.(*ast.FuncDecl); isFunc && fd.Body != nil && h.fn != nil &&
		fd.Body.Pos() <= h.expr.Pos() && h.expr.End() <= fd.Body.End() {
		s.walk = f.reflectWalkOf(h.info, fd)
	}
	s.value(h.expr)
	held := s.held
	for _, part := range s.parts {
		held = held.or(f.heldBy(part))
	}
	return held
}

// heldBy is what one part and every part it leads to hold, one answer for the parts of
// each cycle.
func (f *encodingFlow) heldBy(start handlePart) egBits {
	answered := func(part handlePart) bool { _, known := f.handles.held[part]; return known }
	if !answered(start) {
		components(start, f.handleParts, answered, func(cycle []handlePart) {
			var held egBits
			for _, part := range cycle {
				held = held.or(f.ownHandles(part))
				for _, next := range f.handleParts(part) {
					held = held.or(f.handles.held[next])
				}
			}
			for _, part := range cycle {
				f.handles.held[part] = held
			}
		})
	}
	return f.handles.held[start]
}

// ownHandles is what one part holds itself: the handle it is, and any handle where it is
// in a position no store records.
func (f *encodingFlow) ownHandles(part handlePart) egBits {
	if part.t == nil {
		if origin, made := f.graph.stored.described[part.node]; made {
			return f.handles.originSet(origin)
		}
		if part.node == untrackedHandle {
			return egBits(nil).with(anyHandle)
		}
		return nil
	}
	sig, isFunc := types.Unalias(part.t).Underlying().(*types.Signature)
	if carriesHandle(part.t) || isFunc && slices.ContainsFunc(slices.Collect(sig.Results().Variables()), func(v *types.Var) bool { return holdsHandles(v.Type()) }) {
		return egBits(nil).with(anyHandle)
	}
	return nil
}

// handleParts is each part one part leads to. A place leads to the places it is filled
// from, by a store or by a link only a handle's reading follows, and to each type stored
// in it, except a handle, which has a place of its own. A type, which has no place of its
// own, leads to each field of a struct the program can write, an interface-typed one by
// its place, and to the element and key of anything else.
func (f *encodingFlow) handleParts(part handlePart) []handlePart {
	if part.t == nil {
		return f.partsOfPlace(part.node)
	}
	if carriesHandle(part.t) {
		return nil
	}
	switch u := types.Unalias(part.t).Underlying().(type) {
	case *types.Struct:
		var parts []handlePart
		for field := range u.Fields() {
			parts = append(parts, f.partsOfField(field)...)
		}
		return parts
	case *types.Map:
		return []handlePart{{t: u.Key()}, {t: u.Elem()}}
	case interface{ Elem() types.Type }: // a pointer, slice, array or channel
		return []handlePart{{t: u.Elem()}}
	}
	return nil
}

func (f *encodingFlow) partsOfPlace(node storeNode) []handlePart {
	stored := f.graph.stored
	var parts []handlePart
	for _, link := range stored.from[node] {
		parts = append(parts, handlePart{node: link.node})
	}
	for _, source := range stored.handleFrom[node] {
		parts = append(parts, handlePart{node: source})
	}
	for _, t := range stored.stored(node, true) {
		if !carriesHandle(t) {
			parts = append(parts, handlePart{t: t})
		}
	}
	return parts
}

// partsOfField is none for an unexported field of a package outside the program, which
// holds only what that package puts there: any handle the program hands it is a handoff
// of its own.
func (f *encodingFlow) partsOfField(field *types.Var) []handlePart {
	if !field.Exported() && field.Pkg() != nil && !f.own[field.Pkg().Path()] {
		return nil
	}
	if !holdsInterface(field.Type()) {
		return []handlePart{{t: field.Type()}}
	}
	parts := []handlePart{{node: storeNode{at: f.graph.stored.sites.of(field), param: placeNode}}}
	if m, isMap := types.Unalias(field.Type()).Underlying().(*types.Map); isMap {
		parts = append(parts, handlePart{t: m.Key()})
	}
	return parts
}

// handleScan reads what one handed value holds of reflect handles: what its composite
// literals write at any depth, what a handle-typed operand is followed back to in its
// body ([reflectWalk.held]), and otherwise the parts whose handles it holds
// ([encodingFlow.heldBy]).
type handleScan struct {
	f     *encodingFlow
	w     *storeWalk
	walk  *reflectWalk // the walk of the body the value is written in, nil outside one
	parts []handlePart
	held  egBits
}

// value reads one expression of the handed value.
func (s *handleScan) value(expr ast.Expr) {
	info := s.w.info
	if lit, isLiteral := literalOf(info, expr).(*ast.CompositeLit); isLiteral {
		s.literal(lit)
		return
	}
	t := info.TypeOf(expr)
	if t == nil || s.followed(expr, t) {
		return
	}
	if sig, isFunc := types.Unalias(t).Underlying().(*types.Signature); isFunc {
		s.function(expr, sig)
		return
	}
	held := s.w.valueOf(expr)
	switch {
	case held.from != nil && (carriesHandle(t) || holdsInterface(t)):
		s.parts = append(s.parts, handlePart{node: *held.from})
	case holdsInterface(t):
		if holdsHandles(t) {
			s.held = s.held.with(anyHandle)
		}
	default:
		s.parts = append(s.parts, handlePart{t: t})
		return
	}
	if m, isMap := types.Unalias(t).Underlying().(*types.Map); isMap {
		s.parts = append(s.parts, handlePart{t: m.Key()})
	}
}

// literal reads each element a composite literal of the handed value writes, and
// each key of a map literal.
func (s *handleScan) literal(lit *ast.CompositeLit) {
	t := s.w.info.TypeOf(lit)
	if p, pointer := types.Unalias(t).(*types.Pointer); pointer {
		t = p.Elem()
	}
	_, isStruct := underlyingStruct(t)
	for _, elt := range lit.Elts {
		if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
			if !isStruct {
				s.value(kv.Key)
			}
			elt = kv.Value
		}
		s.value(elt)
	}
}

// followed reports whether one handle-typed expression is followed back in its body
// to the handles it may be ([reflectWalk.held]), adding their origins.
func (s *handleScan) followed(expr ast.Expr, t types.Type) bool {
	if !isReflectHandle(t) || s.walk == nil {
		return false
	}
	held, followed := s.walk.held(expr, 0)
	if !followed {
		return false
	}
	for i := range held {
		s.held = s.held.or(s.f.handles.originSet(held[i].origin))
	}
	return true
}

// function reads a function value handed over, whose results the receiving package
// may read: the results of a function of the program it names, and as untracked any
// other's that carries a handle.
func (s *handleScan) function(expr ast.Expr, sig *types.Signature) {
	fn, named := resolveObject(s.w.info, expr).(*types.Func)
	for i := range sig.Results().Len() {
		result := sig.Results().At(i).Type()
		switch {
		case named && fn.Pkg() != nil && s.f.own[fn.Pkg().Path()] && holdsInterface(result):
			s.parts = append(s.parts, handlePart{node: s.w.result(fn, i)})
		case holdsHandles(result):
			s.held = s.held.with(anyHandle)
		}
	}
}
