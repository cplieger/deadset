package liveness

import (
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
)

// sorted returns the symbols in the order the graph holds them.
func (b *graphBuilder) sorted() []inventory.Symbol {
	symbols := slices.Clone(b.symbols)
	slices.SortFunc(symbols, inventory.BySite)
	return symbols
}
