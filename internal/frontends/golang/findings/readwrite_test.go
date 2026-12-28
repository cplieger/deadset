package findings

import (
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
)

func TestEnumGroupMembersReadsAnIotaGroupTheWayTheExemptionDoes(t *testing.T) {
	t.Parallel()
	in := inputOf(t, "readwrite-enum.txtar", libraryConfig(), Consumers{})

	var named []string
	for id, owner := range mustPass(t, in).enumerated {
		symbol := mustPass(t, in).symbol(id)
		if symbol == nil {
			t.Fatalf("enumGroupMembers names %s, which the inventory does not hold", id)
		}
		named = append(named, symbol.Name+" of "+owner)
	}
	slices.Sort(named)
	want := []string{
		"levelHigh of level", "levelLow of level",
		"modeRead of mode", "modeWrite of mode",
		"stateBusy of state", "stateDone of state", "stateIdle of state",
	}
	if !slices.Equal(named, want) {
		t.Errorf("enumGroupMembers over readwrite-enum.txtar = %v, want %v", named, want)
	}
}

func TestUnusedTypeParameterTakesNoSubjectFromATypeDeclaration(t *testing.T) {
	t.Parallel()
	for name, owner := range map[string]*inventory.Symbol{
		"none":     nil,
		"function": {Kind: inventory.KindFunc},
		"method":   {Kind: inventory.KindMethod},
		"type":     {Kind: inventory.KindType},
		"variable": {Kind: inventory.KindVar},
	} {
		t.Run(name, func(t *testing.T) {
			want := name == "function" || name == "method"
			if got := declaresTypeParameters(owner); got != want {
				t.Errorf("declaresTypeParameters(a %s container) = %t, want %t", name, got, want)
			}
		})
	}

	in := inputOf(t, "readwrite-typeparam.txtar", applicationConfig(), Consumers{})
	for i := range in.Merged.Symbols {
		symbol := &in.Merged.Symbols[i]
		if symbol.Kind != inventory.KindTypeParam {
			continue
		}
		if !declaresTypeParameters(mustPass(t, in).container(symbol)) {
			t.Errorf("the inventory holds %s, a type parameter of a container whose parameters nothing reports",
				symbol.Name)
		}
	}
}
