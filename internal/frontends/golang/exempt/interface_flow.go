package exempt

import (
	"go/token"
	"go/types"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
)

// interfaceFlow follows the values of the program from one interface type to another,
// by the sites that convert or pass on a value: which packages outside the program
// take a value the program holds as one interface type, and which types a value of one
// can have.
type interfaceFlow struct {
	in      *Program
	program map[string]bool
	keys    map[types.Type]string // [resolve.Resolver.TypeKey]'s answers, which spell the type

	taken  map[string][]taking // the packages that take a value of the type
	onward map[string][]string // the types the program converts one to and keeps

	holds map[string][]types.Type // the types converted to it, but where only an encoder or a printing function takes the value
	into  map[string][]string     // the interface types converted to it, by the same rule

	takersOf map[string][]taking
	typesOf  map[string][]types.Type
}

// taking is one package outside the program that takes a value the program holds, and
// the site where one declaration hands it over, or no site where more than
// [maxTakings] do or the value is converted to another interface type first.
type taking struct {
	pkg  *types.Package
	site token.Pos
}

// maxTakings is how many declarations handing values of one type to one package are
// told apart: with more of them, or none, the value counts as handed over whichever
// of them is live, which retains more.
const maxTakings = 8

// newInterfaceFlow reads the conversion sites of one program.
func newInterfaceFlow(in *Program) *interfaceFlow {
	g := &interfaceFlow{
		in: in, program: programPaths(in), keys: make(map[types.Type]string),
		taken: make(map[string][]taking), onward: make(map[string][]string),
		holds: make(map[string][]types.Type), into: make(map[string][]string),
		takersOf: make(map[string][]taking), typesOf: make(map[string][]types.Type),
	}
	given := make(map[handover]bool)
	for _, sites := range [][]facts.Conversion{in.allConversions, in.published} {
		for i := range sites {
			g.read(&sites[i], given)
		}
	}
	return g
}

// handover is one declaration handing values of one type to one package.
type handover struct {
	from, to string
	holder   inventory.SymbolID
}

// read adds one site. What an encoder or a printing function takes, the
// encoding-reflection and format-verb classes follow to it.
func (g *interfaceFlow) read(c *facts.Conversion, given map[handover]bool) {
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
	switch row := destinationOf(c.Callee); {
	case !outside:
		g.onward[from] = withKey(g.onward[from], to)
	case row.methods == 0 && row.prints == nil:
		holder, _ := g.in.Resolve.Holder(c.Site)
		if one := (handover{from: from, to: c.Callee.Path(), holder: holder}); !given[one] {
			given[one] = true
			g.taken[from] = append(g.taken[from], taking{pkg: c.Callee, site: c.Site})
		}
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
// held, or of one the program converts such a value to and keeps, at any remove, in the
// order of their sites.
func (g *interfaceFlow) takers(held types.Type) []taking {
	start := g.key(held)
	found, known := g.takersOf[start]
	if known {
		return found
	}
	count := make(map[string]int)
	for i, key := range reached(g.onward, start) {
		for _, one := range g.taken[key] {
			if i > 0 {
				one.site = token.NoPos
			}
			if count[one.pkg.Path()]++; one.site == token.NoPos {
				count[one.pkg.Path()] = maxTakings + 1
			}
			found = append(found, one)
		}
	}
	for i := range found {
		if count[found[i].pkg.Path()] > maxTakings {
			found[i].site = token.NoPos
		}
	}
	seen := make(map[string]bool)
	found = slices.DeleteFunc(found, func(t taking) bool {
		again := !t.site.IsValid() && seen[t.pkg.Path()]
		seen[t.pkg.Path()] = true
		return again
	})
	g.takersOf[start] = found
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
	found, seen := []string{start}, map[string]bool{start: true}
	for i := 0; i < len(found); i++ {
		for _, next := range edges[found[i]] {
			if !seen[next] {
				seen[next] = true
				found = append(found, next)
			}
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
