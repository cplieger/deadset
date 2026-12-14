package run

import (
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// implementers is, per served method, the hand-written methods outside test code
// that the production sweep's interface-satisfaction exemption retains as
// answering it, whatever site converts their type (grammar/analysis/bindings.md
// bindings.8). A method the generated Unimplemented type supplies is declared in a
// generated file, so it is none. Every served method is a key.
func (p *Prepared) implementers(served map[inventory.SymbolID][]facts.Binding, generated map[string]bool) map[inventory.SymbolID][]inventory.SymbolID {
	symbols := make(map[inventory.SymbolID]*inventory.Symbol, len(p.Merged.Symbols))
	for i := range p.Merged.Symbols {
		symbols[p.Merged.Symbols[i].ID] = &p.Merged.Symbols[i]
	}
	answering := make(map[inventory.SymbolID][]inventory.SymbolID, len(served))
	for method := range served {
		answering[method] = nil
	}
	for i := range p.Exemptions {
		e := &p.Exemptions[i]
		method := symbols[e.ID]
		if _, ok := served[e.Via]; !ok || e.Class != string(vocab.InterfaceSatisfaction) || method == nil ||
			method.Kind != inventory.KindMethod || method.InTestFile || method.TestSupport || generated[method.File] ||
			slices.Contains(answering[e.Via], e.ID) {
			continue
		}
		answering[e.Via] = append(answering[e.Via], e.ID)
	}
	return answering
}
