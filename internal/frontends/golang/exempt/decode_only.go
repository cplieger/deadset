package exempt

import (
	"go/ast"
	"go/types"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
)

// decoders answers which parameters of a function only decode into the value they
// are given: the body uses the parameter at least once, and every use is an
// argument, unchanged or converted to an interface type, of a decoding entry point
// or of a parameter that only decodes, applied until no further function joins. A
// function the program does not declare is read from the source its package was
// compiled from, for this question alone. Answers are keyed by the loaded
// program's functions only, so they name nothing of a reading.
type decoders struct {
	flow     *encodingFlow
	answered map[*types.Func]map[int]reach
	pending  map[*types.Func]bool
	declared map[*types.Func]programFunction // the program's own

	// decoding is whether a package reaches an encoding package ([decoders.decodes]),
	// and settled each package outside the program that is answered.
	decoding map[*types.Package]bool
	settled  map[*types.Package]bool

	// last is the package outside the program read last, and functions its functions
	// by [declKey].
	last      *types.Package
	functions map[string]programFunction
}

// newDecoders starts the answer over one configuration.
func newDecoders(f *encodingFlow) *decoders {
	d := &decoders{
		flow:     f,
		answered: make(map[*types.Func]map[int]reach),
		pending:  make(map[*types.Func]bool),
		declared: make(map[*types.Func]programFunction),
		decoding: make(map[*types.Package]bool),
		settled:  make(map[*types.Package]bool),
	}
	for _, one := range f.kept.in.functions {
		d.declared[one.fn.Origin()] = one
	}
	return d
}

// at reports whether the parameter at one position of fn only decodes, and what the
// decoding entry points it reaches retain.
func (d *decoders) at(fn *types.Func, param int) (reach, bool) {
	key := fn.Origin()
	if _, own := d.declared[key]; !own {
		if fn.Pkg() == nil || !d.decodes(fn.Pkg()) {
			return reach{}, false
		}
		d.settle(fn.Pkg())
	}
	if held, known := d.answered[key]; known {
		r, decodes := held[param]
		return r, decodes
	}
	if d.pending[key] {
		return reach{}, false
	}
	d.pending[key] = true
	held := d.compute(fn)
	delete(d.pending, key)
	d.answered[key] = held
	r, decodes := held[param]
	return r, decodes
}

// decodes reports whether a package is, or imports directly or through others, one whose
// functions decode: no function of another package does.
func (d *decoders) decodes(pkg *types.Package) bool {
	held, known := d.decoding[pkg]
	if !known {
		held = destinations[pkg.Path()].methods&reachDecoding != 0 || slices.ContainsFunc(pkg.Imports(), d.decodes)
		d.decoding[pkg] = held
	}
	return held
}

// settle answers every function of a package outside the program, after the ones of the
// packages it imports, so that each package is read once and only one at a time is held.
func (d *decoders) settle(pkg *types.Package) {
	if d.settled[pkg] {
		return
	}
	d.settled[pkg] = true
	for _, imported := range pkg.Imports() {
		if d.decodes(imported) {
			d.settle(imported)
		}
	}
	for _, name := range pkg.Scope().Names() {
		switch obj := pkg.Scope().Lookup(name).(type) {
		case *types.Func:
			d.at(obj, 0)
		case *types.TypeName:
			if named, isNamed := obj.Type().(*types.Named); isNamed {
				for m := range named.Methods() {
					d.at(m, 0)
				}
			}
		}
	}
	d.last, d.functions = nil, nil
}

// compute answers every parameter of one function.
func (d *decoders) compute(fn *types.Func) map[int]reach {
	decl, info := d.body(fn)
	if decl == nil || decl.Body == nil || info == nil {
		return nil
	}
	defined, ok := info.Defs[decl.Name].(*types.Func)
	if !ok {
		return nil
	}
	sig := defined.Signature()
	if sig.Params().Len() != fn.Signature().Params().Len() {
		return nil
	}
	held := make(map[int]reach)
	for i := range sig.Params().Len() {
		if r, decodes := d.decodesInto(fn.Pkg(), info, decl.Body, sig.Params().At(i)); decodes {
			held[i] = r
		}
	}
	return held
}

// decodesInto reports whether every use of one parameter in a body of home is an
// argument a decoding entry point or a decoding parameter receives, and there is at
// least one.
func (d *decoders) decodesInto(home *types.Package, info *types.Info, body *ast.BlockStmt, param *types.Var) (reach, bool) {
	uses, decoded := 0, 0
	var held reach
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			if info.Uses[n] == param {
				uses++
			}
		case *ast.CallExpr:
			count, r := d.decodedArguments(home, info, body, n, param)
			decoded += count
			held = held.union(r)
		}
		return true
	})
	return held, uses > 0 && decoded == uses
}

// decodedArguments counts the arguments of one call that pass the parameter to a
// callee parameter that decodes into it, and what those callee parameters retain.
// An argument a call that may reach a function the analysis does not know passes
// decodes into nothing, and one passed to several functions decodes only where each
// of them decodes into it.
func (d *decoders) decodedArguments(home *types.Package, info *types.Info, body ast.Node, call *ast.CallExpr, param *types.Var) (int, reach) {
	callees, dynamic := d.flow.kept.in.callees(info, call)
	if dynamic {
		return 0, reach{}
	}
	decoded := 0
	var held reach
	for i, arg := range call.Args {
		if usedParameter(info, arg) != param {
			continue
		}
		if r, decodes := d.receivedByEach(callSite{info: info, decl: body, call: call}, home, callees, i); decodes {
			decoded++
			held = held.union(r)
		}
	}
	return decoded, held
}

// receivedByEach reports whether the argument at position arg of a call decodes
// into it at each function the call reaches, and what they retain.
func (d *decoders) receivedByEach(site callSite, home *types.Package, callees []facts.Callee, arg int) (reach, bool) {
	if len(callees) == 0 {
		return reach{}, false
	}
	var held reach
	for _, callee := range callees {
		fn, isFunc := loadedFunc(home, callee.Fn)
		if !isFunc {
			return reach{}, false
		}
		at, supplies := argumentParameter(facts.Callee{Fn: fn, Shift: callee.Shift}, arg)
		if !supplies {
			return reach{}, false
		}
		r, decodes := d.receives(site, fn, at)
		if !decodes {
			return reach{}, false
		}
		held = held.union(r)
	}
	return held, true
}

// receives reports whether one parameter of a callee, called at site, decodes into
// its argument.
func (d *decoders) receives(site callSite, callee *types.Func, at int) (reach, bool) {
	if dest, named := d.flow.encodingDestination(callee); named {
		d.flow.narrowStrict(callee, site.info, site.decl, site.call, &dest.reach)
		if decodingOnly(dest.reach) {
			return dest.reach, true
		}
		return reach{}, false
	}
	return d.at(callee, at)
}

// decodingOnly reports whether a destination fills a value's fields without reading
// them and resolves only decoding methods.
func decodingOnly(r reach) bool {
	return r.methods&^reachDecoding == 0 && !r.fields && len(r.outside) == 0 && len(r.contained) == 0
}

// readsFields reports whether the body of fn hands the parameter at one position, unchanged
// or converted to an interface type, to a destination that reads fields: a destination
// of this class that does, a function of a package the format-verb class reads, or a
// function the analysis does not know. A body the analysis cannot read hands it to
// none.
func (d *decoders) readsFields(fn *types.Func, at int) bool {
	decl, info := d.body(fn)
	if decl == nil || decl.Body == nil || info == nil {
		return false
	}
	defined, ok := info.Defs[decl.Name].(*types.Func)
	if !ok || at >= defined.Signature().Params().Len() {
		return false
	}
	param := defined.Signature().Params().At(at)
	reads := false
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		call, isCall := n.(*ast.CallExpr)
		if reads || !isCall {
			return !reads
		}
		if !slices.ContainsFunc(call.Args, func(arg ast.Expr) bool { return usedParameter(info, arg) == param }) {
			return true
		}
		reads = d.callReadsFields(info, decl, call)
		return !reads
	})
	return reads
}

// callReadsFields reports whether a call hands its arguments to a destination that
// reads fields, or to a function the analysis does not know.
func (d *decoders) callReadsFields(info *types.Info, decl *ast.FuncDecl, call *ast.CallExpr) bool {
	callees, dynamic := d.flow.kept.in.callees(info, call)
	reads := dynamic
	for _, callee := range callees {
		if fn := callee.Fn; fn.Pkg() != nil {
			dest, named := d.flow.encodingDestination(fn)
			d.flow.narrowStrict(fn, info, decl, call, &dest.reach)
			reads = reads || (named && dest.reach.fields) || destinations[fn.Pkg().Path()].prints != nil
		}
	}
	return reads
}

// loadedFunc is fn as the loaded home declares it, where fn is a function of home
// that a reading of home's source checked anew, and fn itself where fn is no such
// function. False where the loaded home declares no counterpart: an answer keyed by
// a reading's function would keep the reading alive.
func loadedFunc(home *types.Package, fn *types.Func) (*types.Func, bool) {
	pkg := fn.Pkg()
	if home == nil || pkg == nil || pkg == home || pkg.Path() != home.Path() {
		return fn, true
	}
	fn = fn.Origin()
	recv := fn.Signature().Recv()
	if recv == nil {
		loaded, declared := home.Scope().Lookup(fn.Name()).(*types.Func)
		return loaded, declared
	}
	base := recv.Type()
	if ptr, isPtr := base.(*types.Pointer); isPtr {
		base = ptr.Elem()
	}
	named, isNamed := types.Unalias(base).(*types.Named)
	if !isNamed {
		return nil, false
	}
	loaded, declared := home.Scope().Lookup(named.Obj().Name()).(*types.TypeName)
	if !declared {
		return nil, false
	}
	method, _, _ := types.LookupFieldOrMethod(loaded.Type(), true, home, fn.Name())
	m, isFunc := method.(*types.Func)
	if !isFunc {
		return nil, false
	}
	return m.Origin(), true
}

// usedParameter is the variable an argument names, unchanged or converted to an
// interface type, and nil for any other argument.
func usedParameter(info *types.Info, arg ast.Expr) *types.Var {
	arg = ast.Unparen(arg)
	if call, isCall := arg.(*ast.CallExpr); isCall && len(call.Args) == 1 {
		if tv, held := info.Types[call.Fun]; held && tv.IsType() && types.IsInterface(tv.Type) {
			arg = ast.Unparen(call.Args[0])
		}
	}
	ident, isIdent := arg.(*ast.Ident)
	if !isIdent {
		return nil
	}
	v, _ := info.Uses[ident].(*types.Var)
	return v
}

// body is the declaration and type information of one function: the program's own
// where it declares the function, and otherwise the source its package was compiled
// from ([load.Sources.Read]).
func (d *decoders) body(fn *types.Func) (*ast.FuncDecl, *types.Info) {
	if one, held := d.declared[fn.Origin()]; held {
		return one.decl, one.info
	}
	if fn.Pkg() == nil {
		return nil, nil
	}
	at := d.flow.kept.in.Result.Fset.PositionFor(fn.Pos(), false)
	if !at.IsValid() || at.Filename == "" {
		return nil, nil
	}
	one, held := d.source(fn.Pkg())[declKey(filepath.Base(at.Filename), at.Offset)]
	if !held {
		return nil, nil
	}
	return one.decl, one.info
}

// source is every function declaration of one package's source by [declKey].
func (d *decoders) source(pkg *types.Package) map[string]programFunction {
	if d.last == pkg {
		return d.functions
	}
	d.last, d.functions = pkg, make(map[string]programFunction)
	source, ok := d.flow.kept.in.sources.Read(pkg)
	if !ok {
		return d.functions
	}
	for _, file := range source.Files {
		for _, decl := range file.Decls {
			fd, isFunc := decl.(*ast.FuncDecl)
			if !isFunc {
				continue
			}
			fn, defines := source.Info.Defs[fd.Name].(*types.Func)
			if !defines {
				continue
			}
			at := source.Fset.PositionFor(fd.Name.Pos(), false)
			d.functions[declKey(filepath.Base(at.Filename), at.Offset)] = programFunction{info: source.Info, decl: fd, fn: fn}
		}
	}
	return d.functions
}

// declKey names a declaration by the file and byte its name is written at, before
// any line directive: an object the load checked for its declarations alone is of
// another parse, and two declarations a line directive renders at one line are two.
func declKey(file string, offset int) string {
	return file + ":" + strconv.Itoa(offset)
}
