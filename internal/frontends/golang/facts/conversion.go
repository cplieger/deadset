package facts

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/gotypes"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"golang.org/x/tools/go/packages"
)

// Conversion is one site where a value reaches a position typed as an interface: an
// assertion, conversion, argument, result, assignment, stored element, send, range
// assignment, or a type argument whose constraint declares methods.
//
// From is the value's type, possibly an interface, never a type parameter. To is
// the structural interface reached, stated in From's reading so [Satisfies] decides
// one against the other; Interface is the type the site names, and Name spells it as
// the site does, because a defined interface is not derivable from To.
type Conversion struct {
	From      types.Type
	Interface types.Type
	To        *types.Interface
	Callee    *types.Package // the package whose code takes the value ([conversionScan.taker])
	Name      string

	// Held is, on a site an assertion derives, the position of the assertion and
	// of every site it derives from: the derived site holds only while every
	// declaration holding one of them is live. Empty on a site the source writes.
	Held []token.Pos

	Site token.Pos
}

// Conversions returns every conversion site of one loaded configuration's packages,
// the target's and each consumer's a group, each file of a group walked once
// ([inventory.Sources]), ordered by position, then by the type converted and the
// interface reached. A value of a type parameter's type is converted as each type
// argument the program gives the parameter.
//
// A type assertion takes a value out of an interface, so it is no site itself; a
// concrete type whose value reaches the operand's interface and that implements the
// asserted one reaches the asserted interface there ([conversionScan.asserted]),
// whichever group converts the value and whichever asserts it.
func Conversions(r Reading, groups ...[]*packages.Package) []Conversion {
	s := &conversionScan{Reading: r, at: r.Positions}
	for _, pkgs := range groups {
		for p, f := range inventory.Sources(pkgs, s.at.Fset) {
			s.info = p.TypesInfo
			s.walk(f)
		}
	}
	s.sites = append(s.sites, s.asserted()...)
	slices.SortFunc(s.sites, s.bySite)
	return s.sites
}

// conversionsIn returns the conversion sites one declaration's syntax holds,
// under the type information of the package compiling it, in syntax order.
func conversionsIn(info *types.Info, instances *Instantiations, decl ast.Node) []Conversion {
	s := &conversionScan{info: info, Instances: instances}
	ast.Inspect(decl, s.visit)
	return s.sites
}

// Reading is what the walk for conversion sites asks of one loaded configuration.
type Reading struct {
	Positions *inventory.Positions
	Instances *Instantiations
	Callees   *Callees

	// Test tells whether a position is in test code, and Wrapped which of the operands
	// of a call of fmt.Errorf a constant format wraps.
	Test    func(token.Pos) bool
	Wrapped func(format string, operands int) []int
}

// conversionScan accumulates the conversion sites of one loaded configuration.
type conversionScan struct {
	Reading
	at         *inventory.Positions
	info       *types.Info    // the type information of the variant compiling the file being walked
	callee     *types.Package // the package whose code takes the values being recorded
	results    []types.Type   // the result types of the enclosing function
	sites      []Conversion
	holders    []token.Pos // per site, the start of the top-level declaration or specification holding it
	assertions []assertion
	holder     token.Pos
}

// walk visits one file a top-level declaration, or a specification of a group, at
// a time, so each site records the one that holds it.
func (s *conversionScan) walk(f *ast.File) {
	for _, decl := range f.Decls {
		gen, grouped := decl.(*ast.GenDecl)
		if !grouped {
			s.holder = decl.Pos()
			ast.Inspect(decl, s.visit)
			continue
		}
		for _, spec := range gen.Specs {
			s.holder = spec.Pos()
			ast.Inspect(spec, s.visit)
		}
	}
}

// assertion is one type assertion or type-switch case naming an interface, on an
// operand of interface type.
type assertion struct {
	operand *types.Interface
	to      types.Type
	site    token.Pos
	holder  token.Pos
}

// bySite orders two conversions by where they are written, then by the type
// converted and the interface reached.
func (s *conversionScan) bySite(a, b Conversion) int {
	p, q := s.at.Offset(a.Site), s.at.Offset(b.Site)
	if c := scope.Order(p.File, q.File); c != 0 {
		return c
	}
	if c := p.At - q.At; c != 0 {
		return c
	}
	if c := strings.Compare(a.From.String(), b.From.String()); c != 0 {
		return c
	}
	return strings.Compare(a.Name, b.Name)
}

// visit records the conversions one node carries. A function's body is walked
// under that function's result types, so a return statement knows what it returns
// into.
func (s *conversionScan) visit(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.FuncDecl:
		s.function(s.declaredSignature(n), n.Type, n.Body)
		return false
	case *ast.FuncLit:
		sig, _ := s.typeOf(n).(*types.Signature)
		s.function(sig, n.Type, n.Body)
		return false
	case *ast.ValueSpec:
		s.valueSpec(n)
	case *ast.AssignStmt:
		s.assign(n)
	case *ast.ReturnStmt:
		s.returnStmt(n)
	case *ast.CallExpr:
		s.call(n)
	case *ast.CompositeLit:
		s.composite(n)
	case *ast.SendStmt:
		s.send(n)
	case *ast.RangeStmt:
		s.rangeStmt(n)
	case *ast.Ident:
		s.instance(n)
	case *ast.TypeAssertExpr:
		if n.Type != nil {
			s.assert(n.X, n.Type)
		}
	case *ast.TypeSwitchStmt:
		s.typeSwitch(n)
	}
	return true
}

// declaredSignature returns the signature of one declared function or method.
func (s *conversionScan) declaredSignature(d *ast.FuncDecl) *types.Signature {
	obj := s.info.Defs[d.Name]
	if obj == nil {
		return nil
	}
	sig, _ := obj.Type().(*types.Signature)
	return sig
}

// function walks one function under its own result types.
func (s *conversionScan) function(sig *types.Signature, t *ast.FuncType, body *ast.BlockStmt) {
	outer := s.results
	s.results = resultTypes(sig)
	if t != nil {
		ast.Inspect(t, s.visit)
	}
	if body != nil {
		ast.Inspect(body, s.visit)
	}
	s.results = outer
}

// resultTypes lists the types one signature returns.
func resultTypes(sig *types.Signature) []types.Type {
	if sig == nil {
		return nil
	}
	return gotypes.TupleTypes(sig.Results())
}

// valueSpec records a declaration that names an interface type: the satisfaction
// assertion, and every other declaration of an interface-typed variable with an
// initial value.
func (s *conversionScan) valueSpec(spec *ast.ValueSpec) {
	if spec.Type == nil || len(spec.Values) == 0 {
		return
	}
	tv, ok := s.info.Types[spec.Type]
	if !ok || !tv.IsType() {
		return
	}
	declared := make([]types.Type, len(spec.Names))
	for i := range declared {
		declared[i] = tv.Type
	}
	s.into(declared, spec.Values)
}

// assign records an assignment into a variable, a field, an element or a
// dereference of interface type. A short variable declaration gives each variable it
// declares the type of the value, so it converts nothing there, and assigns to the
// others it names.
func (s *conversionScan) assign(a *ast.AssignStmt) {
	if a.Tok != token.ASSIGN && a.Tok != token.DEFINE {
		return
	}
	if len(a.Lhs) == 1 {
		s.callee = s.declaring(a.Lhs[0])
		defer func() { s.callee = nil }()
	}
	declared := make([]types.Type, 0, len(a.Lhs))
	for _, l := range a.Lhs {
		if id, named := l.(*ast.Ident); named && s.info.Defs[id] != nil {
			declared = append(declared, nil)
			continue
		}
		declared = append(declared, s.typeOf(l))
	}
	s.into(declared, a.Rhs)
}

// declaring is the package that declares the variable or the field one expression
// names, and nil for any other expression.
func (s *conversionScan) declaring(expr ast.Expr) *types.Package {
	if name := calleeName(expr); name != nil && s.info.Uses[name] != nil {
		return s.info.Uses[name].Pkg()
	}
	return nil
}

// returnStmt records a value returned into a result of interface type.
func (s *conversionScan) returnStmt(r *ast.ReturnStmt) {
	if len(r.Results) == 0 {
		return
	}
	s.into(s.results, r.Results)
}

// call records the arguments of one call, and the operand of one explicit
// conversion, which the syntax spells the same way.
func (s *conversionScan) call(c *ast.CallExpr) {
	tv, ok := s.info.Types[c.Fun]
	if !ok {
		return
	}
	if tv.IsType() {
		if len(c.Args) == 1 {
			s.record(tv.Type, c.Args[0])
		}
		return
	}
	sig, ok := tv.Type.Underlying().(*types.Signature)
	if !ok {
		return
	}
	s.errorsAs(c)
	defer func() { s.callee = nil }()
	for _, taker := range s.takers(c) {
		s.callee = taker
		s.arguments(c, sig)
	}
	s.wrapped(c)
}

// arguments records what one call of a function of signature sig passes.
func (s *conversionScan) arguments(c *ast.CallExpr, sig *types.Signature) {
	// One call supplying every parameter from one multi-valued operand.
	if len(c.Args) == 1 && !c.Ellipsis.IsValid() {
		if tuple, ok := s.typeOf(c.Args[0]).(*types.Tuple); ok {
			for i := range tuple.Len() {
				s.keep(gotypes.ParameterType(sig, i, false), tuple.At(i).Type(), c.Args[0].Pos())
			}
			return
		}
	}
	for i, arg := range c.Args {
		s.record(gotypes.ParameterType(sig, i, c.Ellipsis.IsValid()), arg)
		for _, held := range elementTypes(s.typeOf(arg)) {
			s.keep(held, held, arg.Pos())
		}
	}
}

// Runtime is the package whose code takes the value of a panic, which it prints.
var Runtime = types.NewPackage("runtime", "runtime")

// takers is the package that declares the function or method a call names, whose code
// takes the arguments: the interface's package for a call through an interface
// value, and [Runtime] for panic; and for a call of a function value each package that
// declares a function the value holds ([Callees.Of]). It is nil for a function value
// that holds none, and for a function that hands the value back to the program
// ([StandardContainer]).
func (s *conversionScan) takers(c *ast.CallExpr) []*types.Package {
	switch callee := s.info.Uses[calleeName(c.Fun)].(type) {
	case *types.Builtin:
		if callee.Name() == "panic" {
			return []*types.Package{Runtime}
		}
		return []*types.Package{nil}
	case *types.Func:
		return []*types.Package{takerOf(callee)}
	}
	var takers []*types.Package
	if s.Callees != nil {
		callees, _ := s.Callees.Of(s.info, c)
		for _, callee := range callees {
			if taker := takerOf(callee.Fn); !slices.Contains(takers, taker) {
				takers = append(takers, taker)
			}
		}
	}
	if len(takers) == 0 {
		return []*types.Package{nil}
	}
	return takers
}

// takerOf is the package whose code takes the arguments of a call of fn, and nil where
// fn hands them back.
func takerOf(fn *types.Func) *types.Package {
	if _, handsBack := StandardContainer(fn); handsBack {
		return nil
	}
	return fn.Pkg()
}

// elementTypes is each interface type a value of t holds values of as an element, a
// key or a map value, which whatever takes the container takes with it.
func elementTypes(t types.Type) []types.Type {
	var held []types.Type
	switch u := gotypes.Underlying(t).(type) {
	case *types.Slice:
		held = []types.Type{u.Elem()}
	case *types.Array:
		held = []types.Type{u.Elem()}
	case *types.Map:
		held = []types.Type{u.Key(), u.Elem()}
	}
	return slices.DeleteFunc(held, func(t types.Type) bool { return interfaceOf(t) == nil })
}

// wrapped records each operand of a call of fmt.Errorf that %w wraps as converted to
// error, which fmt does by a type assertion: any operand where the format is not a
// constant or the call spreads its operands.
func (s *conversionScan) wrapped(c *ast.CallExpr) {
	if s.Callees == nil || len(c.Args) < 2 {
		return
	}
	callees, _ := s.Callees.Of(s.info, c)
	i := slices.IndexFunc(callees, func(callee Callee) bool { return callee.Fn.FullName() == "fmt.Errorf" })
	if i < 0 {
		return
	}
	s.callee = callees[i].Fn.Pkg()
	operands := c.Args[1:]
	if format := s.info.Types[c.Args[0]].Value; format != nil && !c.Ellipsis.IsValid() {
		for _, at := range s.Wrapped(constant.StringVal(format), len(operands)) {
			s.asError(operands[at])
		}
		return
	}
	for _, operand := range operands {
		s.asError(operand)
	}
}

// asError records one operand, and each element of a container it is, as converted to
// error where it may be one.
func (s *conversionScan) asError(operand ast.Expr) {
	errorType := types.Universe.Lookup("error").Type()
	for _, t := range append(elementTypes(s.typeOf(operand)), s.typeOf(operand)) {
		for _, one := range s.converted(t) {
			if interfaceOf(one) != nil || concrete(one) && Satisfies(one, interfaceOf(errorType)) {
				s.keep(errorType, one, operand.Pos())
			}
		}
	}
}

// errorsAs keeps a call of errors.As or errors.AsType as the assertion of an error
// to the target type it is, which the standard library makes by reflection.
func (s *conversionScan) errorsAs(c *ast.CallExpr) {
	target := ErrorsAsTarget(s.info, c)
	if target == nil || interfaceOf(target) == nil {
		return
	}
	errorType, _ := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	s.assertions = append(s.assertions, assertion{operand: errorType, to: target, site: c.Pos(), holder: s.holder})
}

// ErrorsAsTarget is the type a call of errors.As or errors.AsType asserts its error
// to: what the second argument of errors.As points to, and the type argument of
// errors.AsType. It is nil for any other call.
func ErrorsAsTarget(info *types.Info, c *ast.CallExpr) types.Type {
	name := calleeName(c.Fun)
	fn, isFunc := info.Uses[name].(*types.Func)
	if name == nil || !isFunc || fn.Pkg() == nil || fn.Pkg().Path() != "errors" {
		return nil
	}
	switch fn.Name() {
	case "As":
		if len(c.Args) == 2 {
			if pointer, isPointer := info.TypeOf(c.Args[1]).(*types.Pointer); isPointer {
				return pointer.Elem()
			}
		}
	case "AsType":
		if inst, instantiated := info.Instances[name]; instantiated && inst.TypeArgs.Len() == 1 {
			return inst.TypeArgs.At(0)
		}
	}
	return nil
}

// calleeName is the identifier a call names its function by, through a package
// qualifier and an instantiation, and nil for any other callee.
func calleeName(fun ast.Expr) *ast.Ident {
	switch f := ast.Unparen(fun).(type) {
	case *ast.IndexExpr:
		return calleeName(f.X)
	case *ast.IndexListExpr:
		return calleeName(f.X)
	case *ast.SelectorExpr:
		return f.Sel
	case *ast.Ident:
		return f
	default:
		return nil
	}
}

// composite records the elements of one composite literal stored into an
// interface-typed element, key or field. The literal's own type is read from the
// type information rather than from the syntax, so an element whose type the
// outer literal elides is recorded too.
func (s *conversionScan) composite(lit *ast.CompositeLit) {
	switch u := gotypes.Underlying(s.typeOf(lit)).(type) {
	case *types.Slice:
		s.elements(u.Elem(), nil, lit.Elts)
	case *types.Array:
		s.elements(u.Elem(), nil, lit.Elts)
	case *types.Map:
		s.elements(u.Elem(), u.Key(), lit.Elts)
	case *types.Struct:
		s.fields(u, lit.Elts)
	}
}

// elements records the elements of a slice, an array or a map literal. A keyed
// element of a slice or an array carries an index rather than a key, so key is
// nil there and the key records nothing.
func (s *conversionScan) elements(elem, key types.Type, elts []ast.Expr) {
	for _, e := range elts {
		kv, keyed := e.(*ast.KeyValueExpr)
		if !keyed {
			s.record(elem, e)
			continue
		}
		if key != nil {
			s.record(key, kv.Key)
		}
		s.record(elem, kv.Value)
	}
}

// fields records the elements of one struct literal, keyed or positional.
func (s *conversionScan) fields(st *types.Struct, elts []ast.Expr) {
	defer func() { s.callee = nil }()
	for i, e := range elts {
		kv, keyed := e.(*ast.KeyValueExpr)
		if !keyed {
			if i < st.NumFields() {
				s.callee = st.Field(i).Pkg()
				s.record(st.Field(i).Type(), e)
			}
			continue
		}
		name, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if field, ok := s.info.Uses[name].(*types.Var); ok {
			s.callee = field.Pkg()
			s.record(field.Type(), kv.Value)
		}
	}
}

// send records a value sent into a channel of interface element type.
func (s *conversionScan) send(st *ast.SendStmt) {
	if ch, ok := gotypes.Underlying(s.typeOf(st.Chan)).(*types.Chan); ok {
		s.record(ch.Elem(), st.Value)
	}
}

// rangeStmt records a range clause that assigns into an existing variable of
// interface type. A clause that declares its variables gives each the type the
// range yields, so it converts nothing.
func (s *conversionScan) rangeStmt(r *ast.RangeStmt) {
	if r.Tok != token.ASSIGN {
		return
	}
	key, value := RangeTypes(s.typeOf(r.X))
	if r.Key != nil {
		s.keep(s.typeOf(r.Key), key, r.X.Pos())
	}
	if r.Value != nil {
		s.keep(s.typeOf(r.Value), value, r.X.Pos())
	}
}

// RangeTypes returns the two types a range clause over a value of type t yields.
// A clause over an integer or a channel yields one value, so the second is nil.
func RangeTypes(t types.Type) (key, value types.Type) {
	switch u := gotypes.Underlying(t).(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return types.Typ[types.Int], types.Typ[types.Rune]
		}
		return t, nil
	case *types.Slice:
		return types.Typ[types.Int], u.Elem()
	case *types.Array:
		return types.Typ[types.Int], u.Elem()
	case *types.Pointer:
		if a, ok := gotypes.Underlying(u.Elem()).(*types.Array); ok {
			return types.Typ[types.Int], a.Elem()
		}
	case *types.Map:
		return u.Key(), u.Elem()
	case *types.Chan:
		return u.Elem(), nil
	case *types.Signature:
		return yieldTypes(u)
	}
	return nil, nil
}

// yieldTypes returns the two types the yield function of a range-over-function
// clause takes.
func yieldTypes(sig *types.Signature) (key, value types.Type) {
	if sig.Params().Len() != 1 {
		return nil, nil
	}
	yield, ok := gotypes.Underlying(sig.Params().At(0).Type()).(*types.Signature)
	if !ok {
		return nil, nil
	}
	declared := gotypes.TupleTypes(yield.Params())
	for len(declared) < 2 {
		declared = append(declared, nil)
	}
	return declared[0], declared[1]
}

// into records every value of one assignment or declaration against the type of
// the destination it reaches, including the one multi-valued operand that
// supplies every destination.
func (s *conversionScan) into(declared []types.Type, values []ast.Expr) {
	if len(values) == 1 && len(declared) > 1 {
		if tuple, ok := s.typeOf(values[0]).(*types.Tuple); ok && tuple.Len() == len(declared) {
			for i := range declared {
				s.keep(declared[i], tuple.At(i).Type(), values[0].Pos())
			}
		}
		return
	}
	if len(declared) != len(values) {
		return
	}
	for i, v := range values {
		s.record(declared[i], v)
	}
}

// record keeps the site where the value of one expression reaches dst. An
// expression that denotes a type rather than a value reaches nothing: the
// argument of make and of new is spelled like an argument and is a type.
func (s *conversionScan) record(dst types.Type, value ast.Expr) {
	tv, ok := s.info.Types[value]
	if ok && tv.IsType() {
		return
	}
	s.keep(dst, s.typeOf(value), value.Pos())
}

// keep holds one site, once dst names an interface and from names a type whose
// method set is its own, or one for each type argument of the type parameter from is.
func (s *conversionScan) keep(dst, from types.Type, pos token.Pos) {
	iface := interfaceOf(dst)
	if iface == nil {
		return
	}
	for _, one := range s.converted(from) {
		if concrete(one) {
			s.sites = append(s.sites, Conversion{From: one, Interface: dst, To: iface, Name: spell(dst), Site: pos, Callee: s.callee})
			s.holders = append(s.holders, s.holder)
		}
	}
}

// converted is from, or each type argument of the type parameter it is.
func (s *conversionScan) converted(from types.Type) []types.Type {
	if param, isParam := from.(*types.TypeParam); isParam {
		return s.Instances.Bindings(param)
	}
	return []types.Type{from}
}

// interfaceOf returns the interface dst is, and nil when it is not one. The
// underlying type of a type parameter is its constraint, which is an interface
// the parameter does not stand for, so a type parameter names none.
func interfaceOf(dst types.Type) *types.Interface {
	if dst == nil {
		return nil
	}
	if _, ok := dst.(*types.TypeParam); ok {
		return nil
	}
	iface, _ := dst.Underlying().(*types.Interface)
	return iface
}

// concrete reports whether from is a type whose own method set can satisfy an
// interface: an interface or a defined or literal type, and not a type parameter,
// the untyped nil or an invalid type the type checker left behind.
func concrete(from types.Type) bool {
	if from == nil {
		return false
	}
	switch t := from.(type) {
	case *types.TypeParam, *types.Tuple:
		return false
	case *types.Basic:
		if t.Kind() == types.Invalid || t.Info()&types.IsUntyped != 0 {
			return false
		}
	}
	return true
}

// spell names one interface type the way a message carries it.
func spell(dst types.Type) string {
	return types.TypeString(dst, func(p *types.Package) string { return p.Name() })
}

// instance records the type arguments one instantiation passes to type
// parameters whose constraints declare methods: each argument reaches the methods
// its constraint requires, through which the generic body calls them.
func (s *conversionScan) instance(id *ast.Ident) {
	inst, ok := s.info.Instances[id]
	if !ok {
		return
	}
	var params *types.TypeParamList
	switch obj := s.info.Uses[id].(type) {
	case *types.Func:
		params = obj.Signature().TypeParams()
	case *types.TypeName:
		if named, isNamed := obj.Type().(*types.Named); isNamed {
			params = named.TypeParams()
		}
	}
	for i := range min(params.Len(), inst.TypeArgs.Len()) {
		constraint := params.At(i).Constraint()
		from := inst.TypeArgs.At(i)
		if !concrete(from) {
			continue
		}
		if required := requiredMethods(constraint, params, inst.TypeArgs); required != nil {
			s.sites = append(s.sites, Conversion{From: from, Interface: constraint, To: required, Name: spell(constraint), Site: id.Pos()})
			s.holders = append(s.holders, s.holder)
		}
	}
}

// requiredMethods is the interface of the methods one constraint requires of the
// type arguments of one instantiation, with each method's signature written at
// those arguments, and nil where it requires none. The type terms are left out,
// because an argument the program compiles with is in the type set.
func requiredMethods(constraint types.Type, params *types.TypeParamList, args *types.TypeList) *types.Interface {
	iface := interfaceOf(constraint)
	if iface == nil || iface.NumMethods() == 0 {
		return nil
	}
	return substitutedInterface(iface, params, args)
}

// instantiatedAt is one generic type's instance with every type parameter of
// params among its type arguments replaced by the argument at its index, and the
// type itself where it has no type argument or the instantiation fails.
func instantiatedAt(named *types.Named, params *types.TypeParamList, args *types.TypeList) types.Type {
	if named.TypeArgs().Len() == 0 {
		return named
	}
	mapped := make([]types.Type, named.TypeArgs().Len())
	for j := range mapped {
		mapped[j] = substituted(named.TypeArgs().At(j), params, args)
	}
	instantiated, err := types.Instantiate(nil, named.Origin(), mapped, false)
	if err != nil {
		return named
	}
	return instantiated
}

// substituted is t with every type parameter of params replaced by the argument
// at its index, through every type constructor and through the type arguments of
// a generic type. A signature loses its receiver.
func substituted(t types.Type, params *types.TypeParamList, args *types.TypeList) types.Type {
	switch u := types.Unalias(t).(type) {
	case *types.TypeParam:
		for k := range min(params.Len(), args.Len()) {
			if params.At(k) == u {
				return args.At(k)
			}
		}
	case *types.Pointer:
		return types.NewPointer(substituted(u.Elem(), params, args))
	case *types.Slice:
		return types.NewSlice(substituted(u.Elem(), params, args))
	case *types.Array:
		return types.NewArray(substituted(u.Elem(), params, args), u.Len())
	case *types.Map:
		return types.NewMap(substituted(u.Key(), params, args), substituted(u.Elem(), params, args))
	case *types.Chan:
		return types.NewChan(u.Dir(), substituted(u.Elem(), params, args))
	case *types.Signature:
		return types.NewSignatureType(nil, nil, nil,
			substitutedTuple(u.Params(), params, args), substitutedTuple(u.Results(), params, args), u.Variadic())
	case *types.Struct:
		return substitutedStruct(u, params, args)
	case *types.Interface:
		return substitutedInterface(u, params, args)
	case *types.Named:
		return instantiatedAt(u, params, args)
	}
	return t
}

// substitutedStruct is one struct type with [substituted] applied to every field's
// type.
func substitutedStruct(u *types.Struct, params *types.TypeParamList, args *types.TypeList) *types.Struct {
	fields := make([]*types.Var, u.NumFields())
	tags := make([]string, u.NumFields())
	for i := range u.NumFields() {
		f := u.Field(i)
		fields[i] = types.NewField(f.Pos(), f.Pkg(), f.Name(), substituted(f.Type(), params, args), f.Embedded())
		tags[i] = u.Tag(i)
	}
	return types.NewStruct(fields, tags)
}

// substitutedInterface is the interface of one interface type's methods with
// [substituted] applied to every signature. Its type terms are left out.
func substitutedInterface(u *types.Interface, params *types.TypeParamList, args *types.TypeList) *types.Interface {
	methods := make([]*types.Func, 0, u.NumMethods())
	for m := range u.Methods() {
		sig, _ := substituted(m.Signature(), params, args).(*types.Signature)
		methods = append(methods, types.NewFunc(m.Pos(), m.Pkg(), m.Name(), sig))
	}
	return types.NewInterfaceType(methods, nil).Complete()
}

// substitutedTuple is one parameter or result list with [substituted] applied to
// every variable's type.
func substitutedTuple(tuple *types.Tuple, params *types.TypeParamList, args *types.TypeList) *types.Tuple {
	vars := make([]*types.Var, 0, tuple.Len())
	for v := range tuple.Variables() {
		vars = append(vars, types.NewParam(v.Pos(), v.Pkg(), v.Name(), substituted(v.Type(), params, args)))
	}
	return types.NewTuple(vars...)
}

// assert keeps one type assertion of an interface-typed operand to an interface.
func (s *conversionScan) assert(operand, asserted ast.Expr) {
	from := interfaceOf(s.typeOf(operand))
	to := s.typeOf(asserted)
	if from == nil || interfaceOf(to) == nil {
		return
	}
	s.assertions = append(s.assertions, assertion{operand: from, to: to, site: asserted.Pos(), holder: s.holder})
}

// typeSwitch keeps every interface case of one type switch.
func (s *conversionScan) typeSwitch(ts *ast.TypeSwitchStmt) {
	var operand ast.Expr
	switch a := ts.Assign.(type) {
	case *ast.ExprStmt:
		operand = a.X
	case *ast.AssignStmt:
		if len(a.Rhs) == 1 {
			operand = a.Rhs[0]
		}
	}
	guard, ok := ast.Unparen(operand).(*ast.TypeAssertExpr)
	if !ok {
		return
	}
	for _, stmt := range ts.Body.List {
		if clause, isClause := stmt.(*ast.CaseClause); isClause {
			for _, expr := range clause.List {
				s.assert(guard.X, expr)
			}
		}
	}
}

// typeOf returns the type one expression has, and nil when the type checker
// recorded none.
func (s *conversionScan) typeOf(e ast.Expr) types.Type {
	if e == nil {
		return nil
	}
	return s.info.TypeOf(e)
}
