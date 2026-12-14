package liveness

import (
	"errors"
	"fmt"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/exempt"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
)

// ErrMatrix reports a matrix the merge cannot key a configuration of.
var ErrMatrix = errors.New("liveness: unmergeable matrix")

// Configured is what the passes returned for one build configuration: the
// declarations that configuration holds, the references made to them by that
// configuration's files and by every consumer loaded with it, the roots that seed
// it, and the configured strings its root detection matched nothing with.
type Configured struct {
	Symbols    []inventory.Symbol
	References []facts.Reference
	Roots      []roots.Root
	Unmatched  []roots.Unmatched
	Interfaces []facts.Interface
}

// Merged is one matrix's inventory. Symbols holds every declaration any
// configuration declares, once per identifier and by site, each carrying the
// set of configurations it exists in. References and Roots hold every
// configuration's own, each carrying the configuration it was seen in. Unmatched
// holds one row per configuration that left a string unmatched, with no
// configuration: only how many configurations left it is read.
type Merged struct {
	// InterfaceMethods is every method an interface of the target declares, with
	// what every configuration holds about it ([facts.InterfaceMethods]).
	InterfaceMethods map[inventory.SymbolID]*facts.InterfaceMethod

	// Uncalled is interface satisfaction's rule over the matrix's uncalled
	// interface methods.
	Uncalled exempt.Uncalled

	Tests          roots.TestClasses // the matrix's, [MatrixTests]
	Symbols        []inventory.Symbol
	References     []facts.Reference
	Roots          []roots.Root
	Unmatched      []roots.Unmatched
	Configurations int
}

// Merge combines what the passes returned for each configuration of a matrix into
// one inventory, per's order being the configuration index, under the matrix's test
// classes ([roots.MatrixTests]). A declaration is keyed by its identifier
// ([inventory.SymbolID]): the first configuration that declares it gives its fields,
// tests its test support, and each one that declares it adds its bit and containers,
// but a package's Pos, EndLine, File and Line come from the first-sorting of its
// configurations' anchors ([anchoredFirst]). A declaration one configuration alone
// holds is analyzed under that configuration rather than skipped.
func Merge(per []Configured, tests roots.TestClasses) (Merged, error) {
	if len(per) == 0 {
		return Merged{}, fmt.Errorf("%w: no configuration", ErrMatrix)
	}
	if len(per) > inventory.MaxConfigurations {
		return Merged{}, fmt.Errorf("%w: %d configurations, at most %d",
			ErrMatrix, len(per), inventory.MaxConfigurations)
	}

	m := Merged{Configurations: len(per), Tests: tests}
	ifaces := make([][]facts.Interface, len(per))
	at := make(map[inventory.SymbolID]int)
	for config, one := range per {
		for i := range one.Symbols {
			if held, ok := at[one.Symbols[i].ID]; ok {
				m.Symbols[held].Configs = m.Symbols[held].Configs.With(config)
				m.Symbols[held].Parents = withParents(m.Symbols[held].Parents, one.Symbols[i].Parents)
				anchoredFirst(&m.Symbols[held], &one.Symbols[i])
				continue
			}
			s := one.Symbols[i]
			s.Configs = inventory.ConfigSet(0).With(config)
			s.TestSupport = tests.Support[s.Package]
			at[s.ID] = len(m.Symbols)
			m.Symbols = append(m.Symbols, s)
		}
		for i := range one.References {
			r := one.References[i]
			r.Configs = inventory.ConfigSet(0).With(config)
			m.References = append(m.References, r)
		}
		for i := range one.Roots {
			r := one.Roots[i]
			r.Config = config
			m.Roots = append(m.Roots, r)
		}
		m.Unmatched = append(m.Unmatched, one.Unmatched...)
		ifaces[config] = one.Interfaces
	}
	m.InterfaceMethods = facts.InterfaceMethods(ifaces)
	m.Uncalled = exempt.UncalledMethods(m.InterfaceMethods, m.References, func(id inventory.SymbolID) bool {
		i, held := at[id]
		return held && !m.Symbols[i].InTestFile
	})
	slices.SortFunc(m.Symbols, inventory.BySite)
	return m, nil
}

// anchoredFirst places a package at the first-sorting of the files each
// configuration anchors it at, so its position does not depend on the order the
// matrix lists its configurations in.
func anchoredFirst(held, added *inventory.Symbol) {
	if held.Kind == inventory.KindPackage && inventory.ByPosition(added.Pos, held.Pos) < 0 {
		held.Pos, held.EndLine, held.File, held.Line = added.Pos, added.EndLine, added.File, added.Line
	}
}

// withParents is held with every container of added it lacks, in identifier order,
// so the merge's answer does not depend on the order the matrix lists its
// configurations in.
func withParents(held, added []inventory.SymbolID) []inventory.SymbolID {
	for _, id := range added {
		if !slices.Contains(held, id) {
			held = append(slices.Clone(held), id)
			slices.Sort(held)
		}
	}
	return held
}
