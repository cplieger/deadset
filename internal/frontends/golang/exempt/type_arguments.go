package exempt

import (
	"go/ast"
	"go/types"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"golang.org/x/tools/go/packages"
)

// bindings is every type but a type parameter that a type parameter t holds stands
// for in an instantiation the program holds, through the type parameters of
// other generic declarations it is passed on to as a type argument.
func bindings(in *facts.Instantiations, t types.Type) []types.Type {
	var found []types.Type
	seen := make(map[inventory.Offset]bool)
	var expand func(types.Type)
	expand = func(t types.Type) {
		for _, param := range typeParamsIn(t) {
			key := in.Declared(param)
			if seen[key] {
				continue
			}
			seen[key] = true
			for _, arg := range in.Args(key) {
				// A type built from a type parameter has members of its own.
				if _, bare := types.Unalias(arg).(*types.TypeParam); !bare {
					found = append(found, arg)
				}
				expand(arg)
			}
		}
	}
	expand(t)
	return found
}

// typeParamsIn is every type parameter one type is built from: itself, or one under
// a pointer, a slice, an array, a map, a channel, a type argument or a field of a
// struct type with no name.
func typeParamsIn(t types.Type) []*types.TypeParam {
	var found []*types.TypeParam
	seen := make(map[types.Type]bool)
	stack := []types.Type{t}
	for len(stack) > 0 {
		cur := types.Unalias(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		if cur == nil || seen[cur] {
			continue
		}
		seen[cur] = true
		switch u := cur.(type) {
		case *types.TypeParam:
			found = append(found, u)
		case *types.Named:
			for arg := range u.TypeArgs().Types() {
				stack = append(stack, arg)
			}
		case *types.Pointer:
			stack = append(stack, u.Elem())
		case *types.Slice:
			stack = append(stack, u.Elem())
		case *types.Array:
			stack = append(stack, u.Elem())
		case *types.Chan:
			stack = append(stack, u.Elem())
		case *types.Map:
			stack = append(stack, u.Key(), u.Elem())
		case *types.Struct:
			for field := range u.Fields() {
				stack = append(stack, field.Type())
			}
		}
	}
	return found
}

// typeArgumentArrival is what the type arguments of one instantiation carry: every
// one of a generic that reaches a destination by its declaration alone, a generic
// function of a destination package, and a generic function, method or type of a
// package outside the program whose own imports name a standard decoder, which
// reaches a decoding entry point of each such decoder whether or not the generic's
// body decodes it, and the generic's package, which can read through reflect the
// methods by which a type argument satisfies an interface of that package's import
// closure; and otherwise the ones [encodingFlow.madeOutside] fills.
func (f *encodingFlow) typeArgumentArrival(info *types.Info, id *ast.Ident, imports map[string][]string) (arrival, bool) {
	d, reaches := f.typeArgumentDestination(info.Uses[id], imports)
	if !reaches {
		return f.madeOutside(info, id)
	}
	return arrival{d: d, types: slices.Collect(info.Instances[id].TypeArgs.Types()), at: id.Pos()}, true
}

// madeOutside is the type arguments of one instantiated generic function outside the
// program that bind a type parameter its results mention and none of its parameters
// does, recorded as filled: no argument hands the value over, so the callee makes
// it, filling it where the analysis cannot see, as a decoding client does.
func (f *encodingFlow) madeOutside(info *types.Info, id *ast.Ident) (arrival, bool) {
	fn, isFunc := info.Uses[id].(*types.Func)
	if !isFunc || fn.Pkg() == nil || f.own[fn.Pkg().Path()] || namedDestination(fn.Pkg().Path()) {
		return arrival{}, false
	}
	sig := fn.Signature()
	passed := make(map[*types.TypeParam]bool)
	for param := range sig.Params().Variables() {
		for _, tp := range typeParamsIn(param.Type()) {
			passed[tp] = true
		}
	}
	made := make(map[*types.TypeParam]bool)
	for result := range sig.Results().Variables() {
		for _, tp := range typeParamsIn(result.Type()) {
			made[tp] = !passed[tp]
		}
	}
	a := arrival{d: destination{detail: "made by " + fn.FullName(), reach: reach{}.filling()}, at: id.Pos()}
	args := info.Instances[id].TypeArgs
	for i := range sig.TypeParams().Len() {
		if i < args.Len() && made[sig.TypeParams().At(i)] {
			a.types = append(a.types, args.At(i))
		}
	}
	return a, len(a.types) > 0
}

// encodedOutside is the type arguments of one instantiated generic function, method
// or type of a package outside the program whose own imports name a standard encoder,
// each bound to a type parameter whose values the generic never hands back
// ([handedBack]): the program sees no such value again, so what the package reads of
// it is what an encoder does.
func (f *encodingFlow) encodedOutside(info *types.Info, id *ast.Ident, imports map[string][]string) (arrival, bool) {
	object := info.Uses[id]
	if object == nil || object.Pkg() == nil || f.own[object.Pkg().Path()] || namedDestination(object.Pkg().Path()) {
		return arrival{}, false
	}
	var encoded reach
	for _, path := range imports[object.Pkg().Path()] {
		if row := destinations[path]; row.methods&reachEncoding != 0 {
			encoded = encoded.union(entryPoint(&row, "Encode", false))
		}
	}
	if !encoded.fields {
		return arrival{}, false
	}
	a := arrival{d: destination{detail: "passed as a type argument to " + object.Pkg().Path() + "." + object.Name(), reach: encoded}, at: id.Pos()}
	params, back := handedBack(object)
	args := info.Instances[id].TypeArgs
	for i := range min(params.Len(), args.Len()) {
		if !back[params.At(i)] {
			a.types = append(a.types, args.At(i))
		}
	}
	return a, len(a.types) > 0
}

// handedBack is the type parameters of one generic function, method or type, and
// which of them the generic hands values of to the code using it: through its
// signature, that of an exported method of the type, or an exported field.
func handedBack(object types.Object) (*types.TypeParamList, handed) {
	back := make(handed)
	if fn, isFunc := object.(*types.Func); isFunc {
		back.through(fn.Signature())
		return fn.Signature().TypeParams(), back
	}
	generic, isGeneric := object.Type().(interface {
		types.Type
		TypeParams() *types.TypeParamList
	})
	if !isGeneric {
		return nil, back
	}
	// Instantiated with its own type parameters, the type states every method, field
	// and alias in them.
	own := make([]types.Type, 0, generic.TypeParams().Len())
	for tp := range generic.TypeParams().TypeParams() {
		own = append(own, tp)
	}
	t, err := types.Instantiate(nil, generic, own, false)
	if err != nil {
		return nil, back
	}
	if st, isStruct := t.Underlying().(*types.Struct); isStruct {
		for field := range st.Fields() {
			if field.Exported() {
				back.value(field.Type())
			}
		}
	}
	if !types.IsInterface(t) {
		t = types.NewPointer(t)
	}
	for method := range types.NewMethodSet(t).Methods() {
		if sig, isSignature := method.Type().(*types.Signature); isSignature && method.Obj().Exported() {
			back.through(sig)
		}
	}
	return generic.TypeParams(), back
}

// handed is a set of type parameters a generic hands values of to the code using it.
type handed map[*types.TypeParam]bool

// through adds what one signature hands out: its results, those of a function it
// returns, and the parameters of a function it is given.
func (h handed) through(sig *types.Signature) {
	h.values(sig.Results())
	for v := range sig.Results().Variables() {
		if made := signatureOf(v.Type()); made != nil {
			h.values(made.Results())
		}
	}
	for v := range sig.Params().Variables() {
		if called := signatureOf(v.Type()); called != nil {
			h.values(called.Params())
		}
	}
}

func (h handed) values(vars *types.Tuple) {
	for v := range vars.Variables() {
		h.value(v.Type())
	}
}

func (h handed) value(t types.Type) {
	for _, tp := range typeParamsIn(t) {
		h[tp] = true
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

// typeArgumentDestination is what a type argument of one instantiated generic
// reaches, and false for a generic that reaches no destination by its declaration.
func (f *encodingFlow) typeArgumentDestination(object types.Object, imports map[string][]string) (destination, bool) {
	if object == nil || object.Pkg() == nil {
		return destination{}, false
	}
	if fn, isFunc := object.(*types.Func); isFunc {
		if d, reaches := f.encodingDestination(fn); reaches {
			d.detail = "passed as a type argument to " + fn.FullName()
			return d, true
		}
	}
	pkg := object.Pkg()
	if f.own[pkg.Path()] {
		return destination{}, false
	}
	var decoded reach
	var decodes bool
	for _, path := range imports[pkg.Path()] {
		if row := destinations[path]; row.methods&reachDecoding != 0 {
			decoded = decoded.union(entryPoint(&row, "Decode", f.strict[path]))
			decodes = true
		}
	}
	if !decodes {
		return destination{}, false
	}
	decoded.outside = joinPackages(decoded.outside, []*types.Package{pkg})
	return destination{detail: "passed as a type argument to " + pkg.Path() + "." + object.Name(), reach: decoded}, true
}

// sourceImports is, for every package the program's import graph holds, the paths
// its own import declarations name, in path order.
func sourceImports(pkgs []*packages.Package) map[string][]string {
	held := make(map[string][]string)
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if _, seen := held[p.PkgPath]; seen {
			return
		}
		imports := make([]string, 0, len(p.Imports))
		for _, imported := range p.Imports {
			imports = append(imports, imported.PkgPath)
		}
		slices.Sort(imports)
		held[p.PkgPath] = imports
	})
	return held
}
