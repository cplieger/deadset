package exempt

import (
	"cmp"
	"go/token"
	"go/types"
	"slices"
	"strconv"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// ErrorsDuckTypingDetector retains, on every type reachable as an error, the methods
// the error helpers call by duck typing: Is(error) bool, As(any) bool, Unwrap() error
// and Unwrap() []error, matched by name and signature. A type a site of the program
// converts to error retains each method once, at its first site by rendered position.
// A type entering another interface, from which a chain of sites leads to error,
// retains each method once per chain, held by every declaration holding a site of it.
func ErrorsDuckTypingDetector(in *Program) ([]Exemption, error) {
	scan := &errorsDuckScan{in: in, held: make(map[string]bool)}
	scan.build()

	all := slices.Concat(in.allConversions, in.published)
	sites, err := scan.sites(all)
	if err != nil {
		return nil, err
	}
	for i := range sites {
		if err := scan.conversion(&sites[i]); err != nil {
			return nil, err
		}
	}
	if err := scan.chains(all); err != nil {
		return nil, err
	}

	slices.SortStableFunc(scan.found, func(a, b errorsDuckRetained) int { return inventory.ByPosition(a.at, b.at) })
	found := make([]Exemption, 0, len(scan.found))
	for i := range scan.found {
		found = append(found, scan.found[i].exemption)
	}
	return found, nil
}

// errorsDuckScan accumulates the methods one configuration retains.
type errorsDuckScan struct {
	in         *Program
	held       map[string]bool // what is retained, by method, holders and whether test code holds the evidence
	errorIface *types.Interface
	forms      []errorsDuckForm
	found      []errorsDuckRetained
}

// errorsDuckForm is one signature the standard error helpers call, the name a
// method must carry to be that form, and the clause an exemption records.
type errorsDuckForm struct {
	signature *types.Signature
	name      string
	detail    string
}

// errorsDuckRetained is one retained method and the rendered position of its own
// declaration, which is what orders the answer.
type errorsDuckRetained struct {
	at        token.Position
	exemption Exemption
}

// errorsDuckSite is one conversion to error and what it retains, but for the
// method, held by declarations where it is derived from sites several hold.
type errorsDuckSite struct {
	from types.Type
	Exemption
}

// build assembles the four forms the helpers call and the interface the
// conversion set is read for. A type may declare Unwrap under either of its two
// forms, never both.
func (s *errorsDuckScan) build() {
	errorType := types.Universe.Lookup("error").Type()
	anyType := types.Universe.Lookup("any").Type()
	boolType := types.Typ[types.Bool]

	s.errorIface, _ = errorType.Underlying().(*types.Interface)
	s.forms = []errorsDuckForm{
		{
			name: "Is", detail: "implements Is(error) bool",
			signature: s.signature([]types.Type{errorType}, []types.Type{boolType}),
		},
		{
			name: "As", detail: "implements As(any) bool",
			signature: s.signature([]types.Type{anyType}, []types.Type{boolType}),
		},
		{
			name: "Unwrap", detail: "implements Unwrap() error",
			signature: s.signature(nil, []types.Type{errorType}),
		},
		{
			name: "Unwrap", detail: "implements Unwrap() []error",
			signature: s.signature(nil, []types.Type{types.NewSlice(errorType)}),
		},
	}
}

// signature builds one form's signature from its parameter and result types.
func (s *errorsDuckScan) signature(params, results []types.Type) *types.Signature {
	return types.NewSignatureType(nil, nil, nil, s.tuple(params), s.tuple(results), false)
}

// tuple builds the unnamed tuple of one signature's parameters or results.
func (*errorsDuckScan) tuple(list []types.Type) *types.Tuple {
	vars := make([]*types.Var, 0, len(list))
	for _, t := range list {
		vars = append(vars, types.NewVar(token.NoPos, nil, "", t))
	}
	return types.NewTuple(vars...)
}

// sites keeps the conversions of a concrete value whose interface is error and that
// the program writes, each with its position rendered, ordered so that the first
// site of a type is the same site whatever order the load parsed the files in. A
// site the mode holds comes first, because a method keeps only its first site and a
// test file's site retains nothing. A site an assertion derives is a chain's
// ([errorsDuckScan.chains]).
func (s *errorsDuckScan) sites(conversions []facts.Conversion) ([]errorsDuckSite, error) {
	sites := make([]errorsDuckSite, 0, len(conversions))
	for i := range conversions {
		c := &conversions[i]
		if c.To == nil || !types.Identical(c.To, s.errorIface) || types.IsInterface(c.From) || len(c.Held) > 0 {
			continue
		}
		site, err := s.in.evidence(c.Site)
		if err != nil {
			return nil, err
		}
		sites = append(sites, errorsDuckSite{from: c.From, Exemption: site})
	}
	rank := func(site *errorsDuckSite) int {
		if holdsInMode(&site.Exemption, s.in.Mode) {
			return 0
		}
		return 1
	}
	slices.SortFunc(sites, func(a, b errorsDuckSite) int {
		return cmp.Or(cmp.Compare(rank(&a), rank(&b)), inventory.ByPosition(a.Site, b.Site))
	})
	return sites, nil
}

// chains retains the matching methods of each concrete type a site the program
// writes, or one an assertion derives, brings to an interface from which a chain of
// sites leads to error, once per chain, held by the declarations holding the sites.
// A method a site to error retains unheld is not retained again.
func (s *errorsDuckScan) chains(all []facts.Conversion) error {
	chains := facts.NewChains(s.in.Result.Fset, all, func(i int) string {
		holder, _ := s.in.declarationAt(&all[i], all[i].Site)
		return string(holder) + "\x00" + strconv.FormatBool(s.in.testCode(all[i].Site))
	})
	for i := range all {
		c := &all[i]
		if c.To == nil || types.IsInterface(c.From) {
			continue
		}
		direct := types.Identical(c.To, s.errorIface)
		if direct && len(c.Held) == 0 {
			continue
		}
		if err := s.throughChains(chains, c); err != nil {
			return err
		}
	}
	return nil
}

// throughChains retains the matching methods of one site's concrete type once per
// chain from the site's interface to error.
func (s *errorsDuckScan) throughChains(chains *facts.Chains, c *facts.Conversion) error {
	start := c.Held
	if len(start) == 0 {
		start = []token.Pos{c.Site}
	}
	for _, route := range chains.Routes(c.To, s.errorIface) {
		positions := append(slices.Clone(start), route...)
		// A chain one of whose sites test code holds is a test's evidence.
		at := c.Site
		if i := slices.IndexFunc(positions, s.in.testCode); i >= 0 {
			at = positions[i]
		}
		site, err := s.in.evidence(at)
		if err != nil {
			return err
		}
		site.Holder, site.CoHolders = s.in.holdersAt(c, positions)
		if err := s.conversion(&errorsDuckSite{from: c.From, Exemption: site}); err != nil {
			return err
		}
	}
	return nil
}

// conversion retains the matching methods of one conversion's concrete type: once
// per method for a site the program writes to error, and once per method and set
// of holders for a held one.
func (s *errorsDuckScan) conversion(c *errorsDuckSite) error {
	named := s.named(c.from)
	if named == nil {
		return nil
	}
	for method := range named.Methods() {
		detail, matched := s.form(method)
		if !matched {
			continue
		}
		id, held := s.in.Resolve.Object(method)
		if !held {
			continue
		}
		if !s.first(id, c) {
			continue
		}
		at, err := s.in.Resolve.Render(method.Pos())
		if err != nil {
			return err
		}
		one := c.Exemption
		one.ID, one.Class, one.Detail = id, string(vocab.ErrorsDuckTyping), detail
		s.found = append(s.found, errorsDuckRetained{at: at, exemption: one})
	}
	return nil
}

// first reports whether one method is retained for the first time at one site: once
// per method unheld, and once per method and set of holders held, a test's evidence
// and the program's each for themselves. A method retained unheld is never retained
// again.
func (s *errorsDuckScan) first(id inventory.SymbolID, c *errorsDuckSite) bool {
	unheld := string(id) + "\x00" + strconv.FormatBool(holdsInMode(&c.Exemption, s.in.Mode))
	key := unheld + "\x00" + string(c.Holder) + "\x00" + joinedIDs(c.CoHolders)
	if s.held[unheld] || s.held[key] {
		return false
	}
	if c.Holder == "" {
		key = unheld
	}
	s.held[key] = true
	return true
}

// form returns the clause of the helper form one method matches. The name
// decides first, then the signature: types.Identical compares parameters and
// results and ignores the receiver, which is what makes one set of four
// signatures serve every type.
func (s *errorsDuckScan) form(method *types.Func) (string, bool) {
	for _, f := range s.forms {
		if method.Name() == f.name && types.Identical(method.Signature(), f.signature) {
			return f.detail, true
		}
	}
	return "", false
}

// named returns the defined type a conversion's concrete type names, through a
// pointer and through an instantiation, and nil when the type is not a defined
// one. A generic type's origin is what carries the methods a file declares.
func (*errorsDuckScan) named(t types.Type) *types.Named {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return nil
	}
	if origin := named.Origin(); origin != nil {
		return origin
	}
	return named
}
