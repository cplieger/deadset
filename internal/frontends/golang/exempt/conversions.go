package exempt

import (
	"go/types"
	"slices"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
)

// concrete is the sites of a conversion set that convert a value of a concrete type.
func concrete(sites []facts.Conversion) []facts.Conversion {
	return slices.DeleteFunc(slices.Clone(sites), func(c facts.Conversion) bool { return types.IsInterface(c.From) })
}
