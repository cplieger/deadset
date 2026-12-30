package exempt

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
)

// What the program puts into the hands of a package outside it whose own imports name a
// standard encoder is taken to be written out: a value whose type a generic of the
// package is given and never hands back, a value stored in an empty-interface field of
// a struct the package declares, and what a function handed to the package returns.

// encodedBy is what the standard encoders one package outside the program imports
// itself read of a value, and false where it imports none.
func (f *encodingFlow) encodedBy(pkg *types.Package) (reach, bool) {
	if pkg == nil || f.own[pkg.Path()] || namedDestination(pkg.Path()) {
		return reach{}, false
	}
	var encoded reach
	for _, path := range f.imports[pkg.Path()] {
		if row := destinations[path]; row.methods&reachEncoding != 0 {
			encoded = encoded.union(entryPoint(&row, "Encode", false))
		}
	}
	return encoded, encoded.fields
}

// printedBy is what one package outside the program may print, and false where its own
// imports name no package that prints.
func (f *encodingFlow) printedBy(pkg *types.Package) (reach, bool) {
	if pkg == nil || f.own[pkg.Path()] || namedDestination(pkg.Path()) {
		return reach{}, false
	}
	prints := slices.ContainsFunc(f.imports[pkg.Path()], func(path string) bool { return destinations[path].prints != nil })
	return reach{prints: prints}, prints
}

// encodedOutside is the type arguments of one instantiated generic of a package that
// encodes ([encodingFlow.encodedBy]) or may print ([encodingFlow.printedBy]), each bound
// to a type parameter whose values the generic never hands back
// ([encodingFlow.handedBack]).
func (f *encodingFlow) encodedOutside(info *types.Info, id *ast.Ident, by func(*types.Package) (reach, bool)) (arrival, bool) {
	object := info.Uses[id]
	if object == nil {
		return arrival{}, false
	}
	encoded, encodes := by(object.Pkg())
	if !encodes {
		return arrival{}, false
	}
	a := arrival{d: destination{detail: "passed as a type argument to " + object.Pkg().Path() + "." + object.Name(), reach: encoded}, at: id.Pos()}
	params, back := f.handedBack(object)
	args := info.Instances[id].TypeArgs
	for i := range min(params.Len(), args.Len()) {
		if !back[params.At(i)] {
			a.types = append(a.types, args.At(i))
		}
	}
	return a, len(a.types) > 0
}

// handedBack is the type parameters of one generic function, method or type, and which
// of them the generic hands values of to the code using it.
func (f *encodingFlow) handedBack(object types.Object) (params *types.TypeParamList, back map[*types.TypeParam]bool) {
	w := &handWalk{back: make(map[*types.TypeParam]bool), seen: make(map[string]bool)}
	if fn, isFunc := object.(*types.Func); isFunc {
		sig := fn.Signature()
		w.got = true
		w.walk(sig, true)
		for i := range sig.Params().Len() {
			// A parameter the body only decodes into is filled for the caller.
			if _, decodes := f.decode.at(fn, i); decodes {
				w.walk(sig.Params().At(i).Type(), true)
			}
		}
		return sig.TypeParams(), w.back
	}
	generic, isGeneric := object.Type().(interface {
		types.Type
		TypeParams() *types.TypeParamList
	})
	if !isGeneric {
		return nil, w.back
	}
	// Instantiated with its own type parameters, the type states every method, field
	// and alias in them.
	own := make([]types.Type, 0, generic.TypeParams().Len())
	for tp := range generic.TypeParams().TypeParams() {
		own = append(own, tp)
	}
	t, err := types.Instantiate(nil, generic, own, false)
	if err != nil {
		return nil, w.back
	}
	// The program may give the package a value of the type, or get one; a function type
	// it names is that of a function it gives.
	w.walk(t, false)
	if _, isSignature := t.Underlying().(*types.Signature); !isSignature {
		w.walk(t, true)
	}
	return generic.TypeParams(), w.back
}

// handWalkLimit is how many types one [handWalk] reads: a recursive generic type can
// make a new one at each step.
const handWalkLimit = 1000

// handWalk finds the type parameters a value of which the code using a generic gets.
type handWalk struct {
	back map[*types.TypeParam]bool
	seen map[string]bool // the types read, by spelling and direction
	got  bool            // whether a value got is one the generic made, functions in it too
}

// walk reads a value of type t that code gets from the generic, out, or gives it. A
// function got is called, so its results are got and its parameters given; one given is
// called by the generic, the other way round.
func (w *handWalk) walk(t types.Type, out bool) {
	t = types.Unalias(t)
	if param, isParam := t.(*types.TypeParam); isParam {
		if out {
			w.back[param] = true
		}
		t = param.Constraint().Underlying()
	}
	key := resolve.Spell(t, nil)
	if out {
		key = "out " + key
	}
	if w.seen[key] || len(w.seen) >= handWalkLimit {
		return
	}
	w.seen[key] = true
	switch u := t.(type) {
	case *types.Named:
		w.named(u, out)
	case *types.Interface:
		w.members(u, out)
	case *types.Union:
		for term := range u.Terms() {
			w.walk(term.Type(), out)
		}
	case *types.Struct:
		w.fields(u, out)
	case *types.Signature:
		w.values(u.Results(), out)
		w.values(u.Params(), !out)
	case *types.Chan:
		w.walk(u.Elem(), out == (u.Dir() != types.SendOnly))
		if u.Dir() == types.SendRecv {
			w.walk(u.Elem(), !out)
		}
	default:
		for _, one := range elements(u) {
			w.walk(one, out)
		}
	}
}

// members reads the methods and the embedded types of an interface.
func (w *handWalk) members(iface *types.Interface, out bool) {
	for m := range iface.Methods() {
		if m.Exported() {
			w.walk(m.Type(), out)
		}
	}
	for embedded := range iface.EmbeddedTypes() {
		w.walk(embedded, out)
	}
}

// named reads a value of an instantiated type: the exported methods of one got, and
// what the type is built from.
func (w *handWalk) named(t *types.Named, out bool) {
	if t.TypeArgs().Len() == 0 {
		return
	}
	if out && !types.IsInterface(t) {
		for m := range types.NewMethodSet(types.NewPointer(t)).Methods() {
			if m.Obj().Exported() {
				w.walk(m.Type(), true)
			}
		}
	}
	w.walk(t.Underlying(), out)
}

// fields reads the fields of a struct code can name, those of an embedded struct among
// them. One of a function type is given in a struct the code makes: it is an option or
// a handler the generic calls.
func (w *handWalk) fields(st *types.Struct, out bool) {
	for field := range st.Fields() {
		if field.Exported() || field.Embedded() && isStructValue(field.Type()) {
			_, isSignature := field.Type().Underlying().(*types.Signature)
			w.walk(field.Type(), out && (w.got || !isSignature))
		}
	}
}

func (w *handWalk) values(vars *types.Tuple, out bool) {
	for v := range vars.Variables() {
		w.walk(v.Type(), out)
	}
}

// handArguments reads the functions one call hands a package that encodes: as an
// argument, or by a conversion to a function type the package declares.
func (r *declarationReader) handArguments(call *ast.CallExpr) {
	if tv := r.info.Types[call.Fun]; tv.IsType() {
		if named, isNamed := types.Unalias(tv.Type).(*types.Named); isNamed && len(call.Args) == 1 && signatureOf(named) != nil {
			r.hand(call.Args[0], named, named.Obj(), "converted to ")
		}
		return
	}
	callees, _ := r.flow.kept.in.callees(r.info, call)
	for _, callee := range callees {
		for i, arg := range call.Args {
			if at, supplies := argumentParameter(callee, i); supplies && mayCall(r.info.TypeOf(arg)) {
				r.hand(arg, parameterType(callee.Fn.Signature(), at), callee.Fn, "handed to ")
			}
		}
	}
}

// mayCall reports whether a value of type t is a function, or may hold one.
func mayCall(t types.Type) bool {
	return signatureOf(t) != nil || t != nil && isEmptyInterface(t)
}

// parameterType is the type of one argument the parameter at a position takes, a
// variadic parameter's element.
func parameterType(sig *types.Signature, at int) types.Type {
	t := sig.Params().At(at).Type()
	if list, isList := types.Unalias(t).(*types.Slice); isList && sig.Variadic() && at == sig.Params().Len()-1 {
		return list.Elem()
	}
	return t
}

// handStored reads the values one literal, assignment or send puts into a place an
// outside package declares.
func (r *declarationReader) handStored(n ast.Node) {
	switch n := n.(type) {
	case *ast.CompositeLit:
		r.handFields(n)
	case *ast.AssignStmt:
		r.handAssigned(n)
	case *ast.SendStmt:
		to, isChan := r.info.TypeOf(n.Chan).Underlying().(*types.Chan)
		if holder := resolveObject(r.info, n.Chan); isChan && holder != nil {
			r.hand(n.Value, to.Elem(), holder, "sent to ")
		}
	}
}

// handFields reads the values one literal of a struct type stores in its fields, where
// a package that encodes declares the type.
func (r *declarationReader) handFields(lit *ast.CompositeLit) {
	t := r.info.TypeOf(lit)
	if t == nil {
		return
	}
	if isFuncMap(t) {
		for _, elt := range lit.Elts {
			if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
				r.handTemplate(kv.Value)
			}
		}
		return
	}
	st, isStruct := t.Underlying().(*types.Struct)
	if !isStruct {
		return
	}
	for i, elt := range lit.Elts {
		if field := literalField(r.info, st, elt, i); field != nil {
			if kv, keyed := elt.(*ast.KeyValueExpr); keyed {
				elt = kv.Value
			}
			r.hand(elt, field.Type(), field, "stored in ")
		}
	}
}

// handAssigned is [declarationReader.handFields] for the places one assignment sets.
func (r *declarationReader) handAssigned(assign *ast.AssignStmt) {
	if assign.Tok != token.ASSIGN {
		return
	}
	for i, lhs := range assign.Lhs {
		switch place := ast.Unparen(lhs).(type) {
		case *ast.IndexExpr:
			if len(assign.Lhs) == len(assign.Rhs) {
				r.handElement(place, assign.Rhs[i])
			}
		case *ast.SelectorExpr:
			field := selectedField(r.info, place)
			switch {
			case field == nil:
			case len(assign.Lhs) == len(assign.Rhs):
				r.hand(assign.Rhs[i], field.Type(), field, "stored in ")
			default:
				r.handResult(assign.Rhs[0], i, field)
			}
		}
	}
}

// handElement is [declarationReader.hand] for one element of a map or a list a field
// holds, or a function put into a template's map.
func (r *declarationReader) handElement(place *ast.IndexExpr, value ast.Expr) {
	if isFuncMap(r.info.TypeOf(place.X)) {
		r.handTemplate(value)
		return
	}
	if sel, isSelector := ast.Unparen(place.X).(*ast.SelectorExpr); isSelector {
		if field := selectedField(r.info, sel); field != nil {
			r.hand(value, r.info.TypeOf(place), field, "stored in ")
		}
	}
}

// handResult is [declarationReader.hand] for one result of a call of several, stored in
// an empty-interface field.
func (r *declarationReader) handResult(call ast.Expr, i int, field *types.Var) {
	encoded, encodes := r.flow.encodedBy(field.Pkg())
	results, isTuple := r.info.TypeOf(call).(*types.Tuple)
	if encodes && isTuple && i < results.Len() && isEmptyInterface(field.Type()) {
		r.flow.graph.returns = append(r.flow.graph.returns, arrival{
			d: destination{detail: "stored in " + field.Pkg().Path() + "." + field.Name(), reach: encoded}, types: []types.Type{results.At(i).Type()}, at: call.Pos(),
		})
	}
}

// isFuncMap reports whether t is the functions a template may call.
func isFuncMap(t types.Type) bool {
	named, isNamed := types.Unalias(t).(*types.Named)
	return isNamed && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "text/template" && named.Obj().Name() == "FuncMap"
}

// handTemplate reads one function a template may call, which reads what it returns.
func (r *declarationReader) handTemplate(value ast.Expr) {
	d := destination{detail: "called by a template", reach: reach{methods: reachExportedMethods, fields: true, results: true}}
	r.flow.readArgument(r.info, r.enclosing, value, &d, erasedFunction)
}

// hand reads one value put into a place of type t that holder, an object of a package
// that encodes, declares: what a function returns, and any other value where the place
// is an empty interface. Every other place states a type of its own, which the
// conversion or the type argument it takes already tells.
func (r *declarationReader) hand(value ast.Expr, t types.Type, holder types.Object, how string) {
	if printed, prints := r.flow.printedBy(holder.Pkg()); prints && erasesTheType(t) {
		d := destination{detail: how + holder.Pkg().Path() + "." + holder.Name(), reach: printed}
		r.flow.readArgument(r.info, r.enclosing, value, &d, crossingArgument)
	}
	encoded, encodes := r.flow.encodedBy(holder.Pkg())
	if !encodes {
		return
	}
	d := destination{detail: how + holder.Pkg().Path() + "." + holder.Name(), reach: encoded}
	switch erased := erasesTheType(t); {
	case erased:
		r.flow.readArgument(r.info, r.enclosing, value, &d, crossingArgument)
		r.flow.readArgument(r.info, r.enclosing, value, &d, erasedFunction)
	case signatureOf(r.info.TypeOf(value)) != nil:
		r.flow.readArgument(r.info, r.enclosing, value, &d, calledFunction)
	}
	if fn, isFunc := resolveObject(r.info, value).(*types.Func); isFunc && isAbstract(fn) {
		r.flow.graph.stored.abstract[fn] = true
	}
}

// functionResults is the types of the results of each function type in a list.
func functionResults(held []types.Type) []types.Type {
	var found []types.Type
	for _, t := range held {
		if sig := signatureOf(t); sig != nil {
			for v := range sig.Results().Variables() {
				found = append(found, v.Type())
			}
		}
	}
	return found
}

// signatureOf is the signature of a function type or of a list of functions, or nil.
func signatureOf(t types.Type) *types.Signature {
	if t == nil {
		return nil
	}
	t = t.Underlying()
	if list, isList := t.(*types.Slice); isList {
		t = list.Elem().Underlying()
	}
	sig, _ := t.(*types.Signature)
	return sig
}
