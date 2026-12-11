package core

import (
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// facts is every fact in graph.md's order; a factSet bit is its index here.
var facts = []graph.Fact{
	graph.FactReached, graph.FactTest, graph.FactEvaluated, graph.FactEscaped, graph.FactWhole,
	graph.FactPassed, graph.FactUsed, graph.FactGenerated, graph.FactHeld,
}

const nfacts = 9

type factSet uint16

const allFacts factSet = 1<<nfacts - 1

// bindingFacts are the facts a binds or uses endpoint fires on: never
// generated or held, so only hand-written code binds a generated declaration.
var bindingFacts = setOf([]graph.Fact{graph.FactReached, graph.FactTest, graph.FactEvaluated, graph.FactEscaped, graph.FactWhole, graph.FactPassed, graph.FactUsed})

var (
	factReached = slices.Index(facts, graph.FactReached)
	factTest    = slices.Index(facts, graph.FactTest)
	factWhole   = slices.Index(facts, graph.FactWhole)
	factUsed    = slices.Index(facts, graph.FactUsed)
	factHeld    = slices.Index(facts, graph.FactHeld)
	factGen     = slices.Index(facts, graph.FactGenerated)
)

func setOf(fs []graph.Fact) factSet {
	var s factSet
	for _, f := range fs {
		s |= 1 << slices.Index(facts, f)
	}
	return s
}

func (s factSet) has(f int) bool { return s&(1<<f) != 0 }

// The tiers, strongest first, and none for a fact a node does not hold.
const (
	tierCaller uint8 = iota
	tierExemption
	tierMark
	none
)

var tiers = []graph.Tier{graph.TierCaller, graph.TierExemption, graph.TierMark}

// tierOf is t's place in tiers; a builder-checked tier is always one of them.
func tierOf(t graph.Tier) uint8 {
	for i, x := range tiers {
		if x == t {
			return uint8(i)
		}
	}
	return none
}

// hazards is every hazard; a node's hazard bit is its index here.
var hazards = []graph.Hazard{graph.HazardInitializer, graph.HazardPositional, graph.HazardExternalResult, graph.HazardSignature}
