package findings

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// deprecatedPrefix opens the paragraph of a doc comment that marks a declaration
// deprecated, which is the convention the standard Go tools recognise.
const deprecatedPrefix = "Deprecated:"

// testOfDeadCodeMessage states, after the test's name, the rule the test-of-dead-code
// kind applies, which the Contract requires the message to say rather than leave to
// a reader.
const testOfDeadCodeMessage = " references only target symbols that are reported dead"

// unusedMessage is what one unused-declaration finding says, in the reader's words:
// what the subject is, and what the analysis found about its references: none at
// all, or where reached, references every one of which a dead declaration or a
// test makes, about which saying "no reference" would be false.
func (in *pass) unusedMessage(id inventory.SymbolID, code vocab.Code, reached bool) string {
	word := in.named(id)
	switch code {
	case vocab.TestOnlyUse:
		if reached {
			return word + " is referenced only from test files and from declarations that are themselves dead"
		}
		return word + " is referenced only from test files and never from production code"
	case vocab.DeprecatedUnused:
		return "deprecated " + word + " has no production reference"
	default:
	}

	visibility := "unexported "
	if symbol := in.symbol(id); symbol != nil && symbol.Exported {
		visibility = "exported "
	}
	if reached {
		return visibility + word + " is referenced only from declarations that are themselves dead"
	}
	if visibility == "exported " {
		return visibility + word + " has no reference in the target and none from any loaded consumer"
	}
	return visibility + word + " has no reference in the target"
}

// testReached reports whether production code only tests reach declares one symbol
// of the merged inventory ([roots.MatrixTests]).
func (in *pass) testReached(symbol *inventory.Symbol) bool {
	return in.Merged.Tests.Reached[symbol.Package]
}

// markDeprecated records every declaration of one file whose doc comment carries
// the deprecation paragraph.
//
// A declaration group's own comment marks every declaration in it, which is how
// the convention reads for a grouped constant or variable, and a member carries its
// own. A name the resolver does not answer for is a declaration the inventory does
// not hold, a local variable above all, and marks nothing.
func markDeprecated(file *ast.File, rs *resolve.Resolver, marked map[inventory.SymbolID]bool) {
	ast.Inspect(file, func(n ast.Node) bool {
		for _, name := range deprecatedNames(n) {
			if id, held := rs.At(name.Pos()); held {
				marked[id] = true
			}
		}
		return true
	})
}

// deprecatedNames is every name one node of the syntax declares as deprecated, and
// nothing for a node whose doc comment carries no marker.
func deprecatedNames(n ast.Node) []*ast.Ident {
	switch d := n.(type) {
	case *ast.FuncDecl:
		return named(d.Doc, d.Name)
	case *ast.GenDecl:
		if !deprecatedDoc(d.Doc) {
			return nil
		}
		var names []*ast.Ident
		for _, spec := range d.Specs {
			names = append(names, specNames(spec)...)
		}
		return names
	case *ast.TypeSpec:
		return named(d.Doc, d.Name)
	case *ast.ValueSpec:
		return group(d.Doc, d.Names)
	case *ast.Field:
		return group(d.Doc, d.Names)
	default:
		return nil
	}
}

// named is one name where its own doc comment carries the marker.
func named(doc *ast.CommentGroup, name *ast.Ident) []*ast.Ident {
	if !deprecatedDoc(doc) {
		return nil
	}
	return []*ast.Ident{name}
}

// group is every name of one declaration where its doc comment carries the marker.
func group(doc *ast.CommentGroup, names []*ast.Ident) []*ast.Ident {
	if !deprecatedDoc(doc) {
		return nil
	}
	return names
}

// specNames is every name one specification of a declaration group declares.
func specNames(spec ast.Spec) []*ast.Ident {
	switch s := spec.(type) {
	case *ast.TypeSpec:
		return []*ast.Ident{s.Name}
	case *ast.ValueSpec:
		return s.Names
	default:
		return nil
	}
}

// deprecatedDoc reports whether one doc comment carries the deprecation marker: a
// paragraph beginning with the marker, anywhere in the comment rather than in its
// last paragraph alone.
func deprecatedDoc(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	paragraph := true
	for line := range strings.SplitSeq(doc.Text(), "\n") {
		if strings.TrimSpace(line) == "" {
			paragraph = true
			continue
		}
		if paragraph && strings.HasPrefix(line, deprecatedPrefix) {
			return true
		}
		paragraph = false
	}
	return false
}

// localDeclaration is one constant or type a function body declares, with the
// specification that declares it and whether the body references it outside it.
// A constant also carries the constants of its block whose value deleting its
// specification changes ([inventory.Dependents]), and whether deleting it
// replaces its name with `_` ([inventory.BlankedNames]).
type localDeclaration struct {
	name       *ast.Ident
	spec       ast.Spec
	kind       string
	dependents []*ast.Ident
	used       bool
	blanked    bool
}

// positional reports whether a local constant has a dependent the body
// references, which makes it a positional member.
func (local *localDeclaration) positional(byObject map[types.Object]*localDeclaration, info *types.Info) bool {
	return slices.ContainsFunc(local.dependents, func(n *ast.Ident) bool {
		dependent := byObject[info.Defs[n]]
		return dependent != nil && dependent.used
	})
}

// localsOf records every local declaration of one walked function its body does not
// reference.
func (in *pass) localsOf(c int, w *walk, fn *walked, held *parts) error {
	symbol := in.symbol(fn.id)
	if symbol == nil {
		return nil
	}
	declared, byObject := localDeclarations(fn.info, fn.root())
	for _, local := range declared {
		retained := in.RetainedLocals[w.one.Resolve.Positions().Offset(local.name.Pos())]
		if err := in.intra.addLocal(c, w.one, symbol, local, retained); err != nil {
			return err
		}
		if local.used || retained != "" {
			continue
		}
		at, err := w.one.Resolve.Render(local.name.Pos())
		if err != nil {
			return err
		}
		found := newPart(vocab.UnusedUnexported, symbol.Ref, local.kind, local.name.Name, at,
			local.kind+" "+local.name.Name+" of "+namedSymbol(symbol)+" is never referenced in the body that declares it")
		found.blanked, found.positional = local.blanked, local.positional(byObject, fn.info)
		held.hold(c, w.one, local.name.Pos(), fn.id, found)
	}
	return nil
}

// addLocal adds one local declaration of owner's body, walked under
// configuration c, to the declarations the graph sends.
func (g *intrafunc) addLocal(c int, one *Configured, owner *inventory.Symbol, local *localDeclaration, retained string) error {
	positions := one.Resolve.Positions()
	id, err := positions.ID(local.name.Pos())
	if err != nil {
		return err
	}
	if at, seen := g.localAt[id]; seen {
		held := &g.locals[at]
		held.Symbol.Configs, held.Used = held.Symbol.Configs.With(c), held.Used || local.used
		return nil
	}
	pos, err := one.Resolve.Render(local.name.Pos())
	if err != nil {
		return err
	}
	end, err := one.Resolve.Render(local.spec.End())
	if err != nil {
		return err
	}
	dependents := make([]inventory.SymbolID, 0, len(local.dependents))
	for _, n := range local.dependents {
		d, err := positions.ID(n.Pos())
		if err != nil {
			return err
		}
		dependents = append(dependents, d)
	}
	kind := inventory.KindType
	if local.kind == symbolKinds[inventory.KindConst] {
		kind = inventory.KindConst
	}
	g.localAt[id] = len(g.locals)
	message := local.kind + " " + local.name.Name + " of " + namedSymbol(owner) + " is never referenced in the body that declares it"
	if local.blanked {
		message += blankedHint
	}
	g.locals = append(g.locals, Local{Retained: retained, Used: local.used, Message: message, Symbol: inventory.Symbol{
		ID: id, Ref: owner.Ref, Name: local.name.Name, PkgPath: owner.PkgPath, Parents: []inventory.SymbolID{owner.ID},
		File: positions.File(local.name.Pos()), Dependents: dependents, Package: owner.Package, Pos: pos, EndLine: end.Line,
		Line: positions.Line(local.name.Pos()), Configs: inventory.ConfigSet(0).With(c), Kind: kind, Local: true,
		Blanked: local.blanked, InTestFile: owner.InTestFile, TestSupport: owner.TestSupport,
	}})
	return nil
}

// localDeclarations is every named constant and type one body declares, in source
// order, each marked used where an identifier outside its specification denotes it,
// and each by the object it defines.
func localDeclarations(info *types.Info, root ast.Node) (declared []*localDeclaration, byObject map[types.Object]*localDeclaration) {
	declared = declaredLocals(info, root)
	if len(declared) == 0 {
		return nil, nil
	}
	byObject = make(map[types.Object]*localDeclaration, len(declared))
	for _, local := range declared {
		byObject[info.Defs[local.name]] = local
	}
	ast.Inspect(root, func(n ast.Node) bool {
		name, isName := n.(*ast.Ident)
		if !isName {
			return true
		}
		local := byObject[info.Uses[name]]
		if local != nil && (name.Pos() < local.spec.Pos() || name.Pos() >= local.spec.End()) {
			local.used = true
		}
		return true
	})
	return declared, byObject
}

// declaredLocals is every named constant and type the declaration statements of
// one body declare, in source order.
func declaredLocals(info *types.Info, root ast.Node) []*localDeclaration {
	var declared []*localDeclaration
	ast.Inspect(root, func(n ast.Node) bool {
		if group := localGroup(n); group != nil {
			declared = append(declared, groupLocals(info, group)...)
		}
		return true
	})
	return declared
}

// groupLocals is every named declaration one constant or type declaration of a
// body makes, a constant carrying its dependents and whether deleting it leaves
// a blank name.
func groupLocals(info *types.Info, group *ast.GenDecl) []*localDeclaration {
	var dependents [][]*ast.Ident
	if group.Tok == token.CONST {
		dependents = inventory.Dependents(info, group)
	}
	blanked := inventory.BlankedNames(group)
	var declared []*localDeclaration
	at := 0
	for _, spec := range group.Specs {
		held := specLocals(info, spec)
		for _, local := range held {
			local.blanked = at < len(blanked) && local.name == blanked[at]
			if at < len(dependents) {
				local.dependents = dependents[at]
			}
		}
		declared = append(declared, held...)
		if _, isValue := spec.(*ast.ValueSpec); isValue {
			at++
		}
	}
	return declared
}

// localGroup is the constant or type declaration one statement makes, and nil for
// any other node.
func localGroup(n ast.Node) *ast.GenDecl {
	statement, isDecl := n.(*ast.DeclStmt)
	if !isDecl {
		return nil
	}
	group, isGroup := statement.Decl.(*ast.GenDecl)
	if !isGroup || group.Tok != token.CONST && group.Tok != token.TYPE {
		return nil
	}
	return group
}

// specLocals is every named declaration one constant or type specification makes.
func specLocals(info *types.Info, spec ast.Spec) []*localDeclaration {
	var declared []*localDeclaration
	for _, name := range specNames(spec) {
		if object := info.Defs[name]; object != nil && name.Name != blankName {
			declared = append(declared, &localDeclaration{name: name, spec: spec, kind: localKind(object)})
		}
	}
	return declared
}

func localKind(object types.Object) string {
	if _, isConst := object.(*types.Const); isConst {
		return symbolKinds[inventory.KindConst]
	}
	return symbolKinds[inventory.KindType]
}
