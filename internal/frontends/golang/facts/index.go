package facts

import (
	"go/ast"
	"go/token"
	"iter"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/resolve"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"golang.org/x/tools/go/packages"
)

// Index is one loaded configuration's syntax in the one walk order, and the
// generated files it holds, built once per configuration. Every pass after the
// load reads the target's packages and files through it.
type Index struct {
	outside    outside
	fset       *token.FileSet
	published  *Published
	instances  *Instantiations
	callees    *Callees
	readings   *Readings
	consumers  map[*load.Consumer][]*packages.Package
	packages   []*packages.Package
	order      []*load.Consumer
	generated  []Generated
	interfaces []Interface
}

// Generated is one generated file of the target: its target-relative path, which a
// line directive does not move, and the site of its package clause.
type Generated struct {
	Path string
	Site token.Position
}

// NewIndex indexes r, library reporting whether code outside the program may call the
// published API of the target. A generated file's package clause that does not render is
// [inventory.ErrSource].
func NewIndex(r *load.Result, rs *resolve.Resolver, library bool) (*Index, error) {
	referencing := r.Referencing()
	x := &Index{
		fset:      r.Fset,
		readings:  readingsOver(r.Fset),
		packages:  inventory.Packages(r.Packages, r.Fset),
		consumers: make(map[*load.Consumer][]*packages.Package, len(referencing)),
	}
	for i := range referencing {
		x.consumers[&referencing[i]] = inventory.Packages(referencing[i].Packages, r.Fset)
		x.order = append(x.order, &referencing[i])
	}
	for _, f := range x.Sources() {
		if !ast.IsGenerated(f) {
			continue
		}
		site, err := rs.Render(f.Package)
		if err != nil {
			return nil, err
		}
		x.generated = append(x.generated, Generated{Site: site, Path: rs.Positions().File(f.Package)})
	}
	slices.SortFunc(x.generated, func(a, b Generated) int { return scope.Order(a.Path, b.Path) })
	x.generated = slices.CompactFunc(x.generated, func(a, b Generated) bool { return scope.SameName(a.Path, b.Path) })
	x.interfaces = interfacesOf(x, rs)
	x.outside = outsideOf(x)
	x.instances = instantiationsOf(x.Program(), rs.Positions())
	x.callees = calleesOf(x.Program(), rs.Positions(), library)
	x.published = publishedOf(x, rs)
	return x, nil
}

// Packages is every package variant of the target, in the walk order.
func (x *Index) Packages() []*packages.Package { return x.packages }

// Typed is every package variant of the target the type checker read, in the
// walk order.
func (x *Index) Typed() iter.Seq[*packages.Package] {
	return func(yield func(*packages.Package) bool) {
		for _, p := range x.packages {
			if p.Types != nil && p.TypesInfo != nil && !yield(p) {
				return
			}
		}
	}
}

// Files is one package variant's syntax trees in the walk order.
func (x *Index) Files(p *packages.Package) []*ast.File { return inventory.Files(p, x.fset) }

// Sources yields every source file of the target once, with the first variant
// that compiles it.
func (x *Index) Sources() iter.Seq2[*packages.Package, *ast.File] {
	return inventory.Sources(x.packages, x.fset)
}

// Program is every package variant of the analysed program: the target's, then
// every loaded consumer's in [load.Result.Referencing] order.
func (x *Index) Program() []*packages.Package {
	found := slices.Clone(x.packages)
	for i := range x.order {
		found = append(found, x.consumers[x.order[i]]...)
	}
	return found
}

// Instantiations is every type argument each type parameter takes in an
// instantiation the program holds.
func (x *Index) Instantiations() *Instantiations { return x.instances }

// Callees is which functions each call of the program reaches.
func (x *Index) Callees() *Callees { return x.callees }

// Readings compares the types of the configuration's readings of one package.
func (x *Index) Readings() *Readings { return x.readings }

// Generated is every generated file of the target, by path.
func (x *Index) Generated() []Generated { return x.generated }
