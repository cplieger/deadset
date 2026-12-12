package core

import (
	"slices"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// facts is every fact in graph.md's order; a factSet bit is its index here.
var facts = graph.Facts()

var nfacts = len(facts)

type factSet uint16

var allFacts factSet = 1<<nfacts - 1

// bindingFacts are the facts a binds or uses endpoint fires on: never
// generated or held, so only hand-written code binds a generated declaration.
var bindingFacts = setOf([]graph.Fact{graph.FactReached, graph.FactTest, graph.FactEvaluated, graph.FactEscaped, graph.FactWhole, graph.FactPassed, graph.FactUsed})

var (
	factReached = slices.Index(facts, graph.FactReached)
	factTest    = slices.Index(facts, graph.FactTest)
	factWhole   = slices.Index(facts, graph.FactWhole)
	factUsed    = slices.Index(facts, graph.FactUsed)
	factHeld    = slices.Index(facts, graph.FactHeld)
)

func setOf(fs []graph.Fact) factSet {
	var s factSet
	for _, f := range fs {
		s |= 1 << slices.Index(facts, f)
	}
	return s
}

func (s factSet) has(f int) bool { return s&(1<<f) != 0 }

// tiers is every tier, strongest first; a tier's number is its index here,
// and none, one past the last, stands for a fact a node does not hold.
var tiers = graph.Tiers()

var (
	tierCaller    = tierOf(graph.TierCaller)
	tierExemption = tierOf(graph.TierExemption)
	tierMark      = tierOf(graph.TierMark)
	none          = tierOf("")
)

// tierOf is t's place in tiers, or none for a tier outside them; a
// builder-checked tier is always one of them.
func tierOf(t graph.Tier) uint8 {
	var i uint8
	for int(i) < len(tiers) && tiers[i] != t {
		i++
	}
	return i
}

// hazards is every hazard; a node's hazard bit is its index here.
var hazards = graph.Hazards()
