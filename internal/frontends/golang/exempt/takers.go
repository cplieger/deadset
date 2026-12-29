package exempt

import (
	"go/types"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
)

// takers answers which packages outside the program take a value the program holds as
// one interface type, from the sites that convert or pass on a value of an interface
// type.
type takers struct {
	resolve *resolve.Resolver
	outside func(*types.Package) bool
	keys    map[types.Type]string // [resolve.Resolver.TypeKey]'s answers, which spell the type
	taken   map[string][]*types.Package
	onward  map[string][]string
	found   map[string][]*types.Package
}

// newTakers reads the sites, outside reporting whether a package is outside the
// program.
func newTakers(r *resolve.Resolver, sites []facts.Conversion, outside func(*types.Package) bool) *takers {
	t := &takers{
		resolve: r, outside: outside, keys: make(map[types.Type]string), taken: make(map[string][]*types.Package),
		onward: make(map[string][]string), found: make(map[string][]*types.Package),
	}
	for i := range sites {
		c := &sites[i]
		if !types.IsInterface(c.From) {
			continue
		}
		from := t.key(c.From)
		if outside(c.Callee) {
			t.taken[from] = withPackage(t.taken[from], c.Callee)
		} else if to := t.key(c.Interface); !slices.Contains(t.onward[from], to) {
			t.onward[from] = append(t.onward[from], to)
		}
	}
	return t
}

// of is every package that takes a value of the interface type held, or of one the
// program converts such a value to and keeps, at any remove.
func (t *takers) of(held types.Type) []*types.Package {
	start := t.key(held)
	if found, known := t.found[start]; known {
		return found
	}
	var found []*types.Package
	reached := []string{start}
	for i := 0; i < len(reached); i++ {
		for _, pkg := range t.taken[reached[i]] {
			found = withPackage(found, pkg)
		}
		for _, next := range t.onward[reached[i]] {
			if !slices.Contains(reached, next) {
				reached = append(reached, next)
			}
		}
	}
	t.found[start] = found
	return found
}

// key is the identity of one type.
func (t *takers) key(of types.Type) string {
	key, known := t.keys[of]
	if !known {
		key = t.resolve.TypeKey(of)
		t.keys[of] = key
	}
	return key
}

// withPackage is pkgs with pkg among them, one per import path.
func withPackage(pkgs []*types.Package, pkg *types.Package) []*types.Package {
	if slices.ContainsFunc(pkgs, func(p *types.Package) bool { return p.Path() == pkg.Path() }) {
		return pkgs
	}
	return append(pkgs, pkg)
}
