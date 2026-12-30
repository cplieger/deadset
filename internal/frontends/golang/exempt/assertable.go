package exempt

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
)

// assertable answers which interfaces a package outside the analysed program can
// assert on a value it holds, each package's answer computed once.
type assertable struct {
	in       *Program
	own      map[*types.Package][]*types.Interface // per reading of a package, as each states its types
	imported map[*types.Package]importedSet
	written  map[*types.Package]*writtenInterfaces
}

// writtenInterfaces is what the source of one package outside the program says of
// interfaces, in the loaded program's types.
type writtenInterfaces struct {
	literals []*types.Interface
	asserted []*types.Interface
	named    map[string]bool // each package-level type of its own it asserts
}

// importedSet is what the packages one package imports at any depth can name: their
// exported interfaces, and whether a template engine is among them.
type importedSet struct {
	interfaces []*types.Interface
	templates  bool
}

// newAssertable starts the answer over one program.
func newAssertable(in *Program) *assertable {
	return &assertable{
		in:       in,
		own:      make(map[*types.Package][]*types.Interface),
		imported: make(map[*types.Package]importedSet),
		written:  make(map[*types.Package]*writtenInterfaces),
	}
}

// ownInterfaces is every interface one package declares, exported or not, and every
// interface type literal its source writes.
func (a *assertable) ownInterfaces(pkg *types.Package) []*types.Interface {
	if held, known := a.own[pkg]; known {
		return held
	}
	held := append(declaredInterfaces(pkg, true), a.read(pkg).literals...)
	a.own[pkg] = held
	return held
}

// importedBy is what the packages one package imports at any depth can name, the
// package itself counted for the template engines alone.
func (a *assertable) importedBy(pkg *types.Package) importedSet {
	if held, known := a.imported[pkg]; known {
		return held
	}
	held := importedSet{templates: templateEngine(pkg.Path())}
	seen := map[string]bool{pkg.Path(): true}
	queue := slices.Clone(pkg.Imports())
	for _, one := range queue {
		seen[one.Path()] = true
	}
	for len(queue) > 0 {
		one := queue[0]
		queue = queue[1:]
		held.templates = held.templates || templateEngine(one.Path())
		held.interfaces = append(held.interfaces, declaredInterfaces(one, false)...)
		for _, imported := range one.Imports() {
			if !seen[imported.Path()] {
				seen[imported.Path()] = true
				queue = append(queue, imported)
			}
		}
	}
	a.imported[pkg] = held
	return held
}

// read is what one package's source says of interfaces, read once
// ([load.Sources.Read]).
func (a *assertable) read(pkg *types.Package) *writtenInterfaces {
	held, known := a.written[pkg]
	if known {
		return held
	}
	held = &writtenInterfaces{named: make(map[string]bool)}
	a.written[pkg] = held
	source, ok := a.in.sources.Read(pkg)
	if !ok {
		return held
	}
	local := localizer{pkg: pkg}
	for _, file := range source.Files {
		held.literals = append(held.literals, local.literals(file, source.Info)...)
		for _, asserted := range assertedTypes(file, source.Info) {
			if iface, stated := local.assertedInterface(asserted); stated {
				held.asserted = append(held.asserted, iface)
			}
			if named, isNamed := types.Unalias(asserted).(*types.Named); isNamed && packageLevel(named.Obj()) && named.Obj().Pkg().Path() == pkg.Path() {
				held.named[named.Obj().Name()] = true
			}
		}
	}
	return held
}

// asserted is every interface one package outside the program asserts: the interface
// type of each type assertion and each type switch case its source writes, and the
// interface of each errors.As and errors.AsType call there, wherever it stands and
// whatever value it asserts on. A case naming a type that is no interface asserts
// nothing.
func (a *assertable) asserted(pkg *types.Package) []*types.Interface { return a.read(pkg).asserted }

// assertsOwn reports whether the source of the package declaring one defined
// interface asserts that interface itself, by type assertion, type switch case,
// errors.As or errors.AsType ([assertedTypes]).
func (a *assertable) assertsOwn(iface *types.Named) bool {
	return a.read(iface.Obj().Pkg()).named[iface.Obj().Name()]
}

// assertedTypes is the type every type assertion and every type switch case one file
// writes names, and the target type of every errors.As and errors.AsType call it
// writes. A case of an expression switch is no assertion.
func assertedTypes(file *ast.File, info *types.Info) []types.Type {
	var found []types.Type
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.TypeAssertExpr:
			if n.Type != nil {
				found = append(found, info.TypeOf(n.Type))
			}
		case *ast.TypeSwitchStmt:
			found = append(found, caseTypes(n, info)...)
		case *ast.CallExpr:
			if target := facts.ErrorsAsTarget(info, n); target != nil {
				found = append(found, target)
			}
		}
		return true
	})
	return found
}

// caseTypes is the type every case of one type switch names.
func caseTypes(n *ast.TypeSwitchStmt, info *types.Info) []types.Type {
	var found []types.Type
	for _, stmt := range n.Body.List {
		if clause, isCase := stmt.(*ast.CaseClause); isCase {
			for _, expr := range clause.List {
				found = append(found, info.TypeOf(expr))
			}
		}
	}
	return found
}

// packageLevelTypes is the type expression of every type one file declares at
// package level.
func packageLevelTypes(file *ast.File) map[ast.Expr]bool {
	held := make(map[ast.Expr]bool)
	for _, decl := range file.Decls {
		gen, isGen := decl.(*ast.GenDecl)
		if !isGen || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			if typeSpec, isType := spec.(*ast.TypeSpec); isType {
				held[typeSpec.Type] = true
			}
		}
	}
	return held
}

// localizer states a type a source reading checked in the loaded program's types.
// The reading checks the package anew, so a type the package declares is a second
// object there, which no type of the program is identical to.
type localizer struct {
	pkg *types.Package
}

// literals is every interface type literal one file writes that holds methods alone
// and that the loaded program can state. A package-level type declaration is the
// scope's ([declaredInterfaces]), so its literal is not read twice.
func (l localizer) literals(file *ast.File, info *types.Info) []*types.Interface {
	declared := packageLevelTypes(file)
	var found []*types.Interface
	ast.Inspect(file, func(n ast.Node) bool {
		literal, isInterface := n.(*ast.InterfaceType)
		if !isInterface || declared[literal] {
			return true
		}
		iface, checked := info.TypeOf(literal).(*types.Interface)
		if !checked || !facts.HoldsValues(iface) {
			return true
		}
		if loaded, stated := l.iface(iface); stated {
			found = append(found, loaded)
		}
		return true
	})
	return found
}

// of is t in the loaded program's types ([facts.Restated]), and false where it has
// no counterpart.
func (l localizer) of(t types.Type) (types.Type, bool) {
	return facts.Restated(t, func(p *types.Package) *types.Package {
		if p.Path() == l.pkg.Path() {
			return l.pkg
		}
		return p
	})
}

// iface is one interface type in the loaded program's types.
func (l localizer) iface(iface *types.Interface) (*types.Interface, bool) {
	stated, ok := l.of(iface)
	if !ok {
		return nil, false
	}
	loaded, _ := stated.(*types.Interface)
	return loaded, true
}

// assertedInterface is the interface an asserted type is in the loaded program's
// types, and false for a type that is no interface with methods.
func (l localizer) assertedInterface(t types.Type) (*types.Interface, bool) {
	if t == nil || !types.IsInterface(t) {
		return nil, false
	}
	loaded, stated := l.of(t)
	if !stated {
		return nil, false
	}
	iface, isInterface := loaded.Underlying().(*types.Interface)
	if !isInterface || !facts.HoldsValues(iface) {
		return nil, false
	}
	return iface, true
}
