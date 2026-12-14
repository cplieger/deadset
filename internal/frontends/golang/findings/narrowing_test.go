package findings

import (
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
)

// narrowedIDOf answers the identifier of the declaration whose reference is ref.
func narrowedIDOf(t *testing.T, in *Input, ref string) inventory.SymbolID {
	t.Helper()

	if id := mustPass(t, in).byRef[ref]; id != "" {
		return id
	}
	t.Fatalf("Setup: the inventory holds no declaration whose reference is %q", ref)
	return ""
}
