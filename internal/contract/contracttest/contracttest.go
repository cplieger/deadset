// Package contracttest finds the example documents of the repository checkout
// the tests were built from.
package contracttest

import "github.com/cplieger/deadset/v2/internal/contract"

// Examples holds examples/: the documents that illustrate the schemas, and the
// negative documents a conforming validator refuses.
func Examples() contract.Tree {
	return contract.Checkout("examples", "internal", "contract", "testdata", "examples")
}
