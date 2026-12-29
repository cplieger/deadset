package exempt

import (
	"go/types"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
)

// interfaceFlow follows the values of the program from one interface type to another,
// by the sites that convert or pass on a value: which packages outside the program
// take a value the program holds as one interface type, and which types a value of one
// can have.
type interfaceFlow struct {
	in      *Program
	program map[string]bool
	keys    map[types.Type]string // [resolve.Resolver.TypeKey]'s answers, which spell the type

	taken  map[string][]*types.Package // the packages that take a value of the type
	onward map[string][]string         // the types the program converts one to and keeps

	holds map[string][]types.Type // the types converted to it, but where only an encoder or a printing function takes the value
	into  map[string][]string     // the interface types converted to it, by the same rule

	takersOf map[string][]*types.Package
	typesOf  map[string][]types.Type
}

// newInterfaceFlow reads the conversion sites of one program.
func newInterfaceFlow(in *Program) *interfaceFlow {
	g := &interfaceFlow{
		in: in, program: programPaths(in), keys: make(map[types.Type]string),
		taken: make(map[string][]*types.Package), onward: make(map[string][]string),
		holds: make(map[string][]types.Type), into: make(map[string][]string),
		takersOf: make(map[string][]*types.Package), typesOf: make(map[string][]types.Type),
	}
	for _, sites := range [][]facts.Conversion{in.allConversions, in.published} {
		for i := range sites {
			g.read(&sites[i])
		}
	}
	return g
}

// read adds one site.
func (g *interfaceFlow) read(c *facts.Conversion) {
	outside := g.outside(c.Callee)
	kept := !outside || !namedDestination(c.Callee.Path())
	to := g.key(c.Interface)
	if !types.IsInterface(c.From) {
		if _, basic := types.Unalias(c.From).(*types.Basic); kept && !basic {
			g.holds[to] = append(g.holds[to], c.From)
		}
		return
	}
	from := g.key(c.From)
	if outside {
		g.taken[from] = withPackage(g.taken[from], c.Callee)
	} else {
		g.onward[from] = withKey(g.onward[from], to)
	}
	if kept {
		g.into[to] = withKey(g.into[to], from)
	}
}

// outside reports whether pkg is a package outside the program.
func (g *interfaceFlow) outside(pkg *types.Package) bool {
	return pkg != nil && !g.program[pkg.Path()]
}

// takers is every package outside the program that takes a value of the interface type
// held, or of one the program converts such a value to and keeps, at any remove.
func (g *interfaceFlow) takers(held types.Type) []*types.Package {
	start := g.key(held)
	found, known := g.takersOf[start]
	if !known {
		for _, key := range reached(g.onward, start) {
			for _, pkg := range g.taken[key] {
				found = withPackage(found, pkg)
			}
		}
		g.takersOf[start] = found
	}
	return found
}

// dynamicTypes is every type a value of the interface type held can have: each one the
// program converts to it, or to an interface type a value of which it converts to it,
// at any remove.
func (g *interfaceFlow) dynamicTypes(held types.Type) []types.Type {
	start := g.key(held)
	found, known := g.typesOf[start]
	if !known {
		seen := make(map[string]bool)
		for _, key := range reached(g.into, start) {
			for _, t := range g.holds[key] {
				if spelled := g.key(t); !seen[spelled] {
					seen[spelled] = true
					found = append(found, t)
				}
			}
		}
		g.typesOf[start] = found
	}
	return found
}

// key is the identity of one type.
func (g *interfaceFlow) key(of types.Type) string {
	key, known := g.keys[of]
	if !known {
		key = g.in.Resolve.TypeKey(of)
		g.keys[of] = key
	}
	return key
}

// reached is start and every key a chain of edges leads to from it.
func reached(edges map[string][]string, start string) []string {
	found := []string{start}
	for i := 0; i < len(found); i++ {
		for _, next := range edges[found[i]] {
			found = withKey(found, next)
		}
	}
	return found
}

// withKey is keys with key among them.
func withKey(keys []string, key string) []string {
	if slices.Contains(keys, key) {
		return keys
	}
	return append(keys, key)
}

// withPackage is pkgs with pkg among them, one per import path.
func withPackage(pkgs []*types.Package, pkg *types.Package) []*types.Package {
	if slices.ContainsFunc(pkgs, func(p *types.Package) bool { return p.Path() == pkg.Path() }) {
		return pkgs
	}
	return append(pkgs, pkg)
}
