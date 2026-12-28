package document

import (
	"slices"
	"strconv"
	"strings"
)

// FirstRefusal returns the refusal of v a reader fixes first, nil for an
// instance of s: an object's refusal before any inside it, at one place an
// undeclared member, then a missing one, then any other, else the order of
// [Schema.CheckValue]. A oneOf no alternative matches is explained by the first
// refusal of the alternative v was written for: the one whose type admits it,
// or of several, the one declaring the most of an object's members, then the
// fewest. Where two remain, the refusal is the oneOf's own.
func (s *Schema) FirstRefusal(v any) *Error {
	refused := s.root.first(v, &place{})
	if refused != nil {
		refused.render()
	}
	return refused
}

// first is [Schema.FirstRefusal] of the value v at the place at.
func (n *node) first(v any, at *place) *Error {
	var found []Error
	n.check(v, at, &found)
	if len(found) == 0 {
		return nil
	}
	first := found[0]
	for _, other := range found[1:] {
		if before(&other, &first) {
			first = other
		}
	}
	if first.oneOf == nil {
		return &first
	}
	held := v
	for _, s := range first.at.steps[len(at.steps):] {
		held = s.of(held)
	}
	if alternative := closest(first.oneOf.oneOf, held); alternative != nil {
		if inner := alternative.first(held, first.at.here()); inner != nil {
			return inner
		}
	}
	return &first
}

// before reports whether a reader fixes a before b.
func before(a, b *Error) bool {
	if slices.Equal(a.at.steps, b.at.steps) {
		return rank(a) < rank(b)
	}
	return len(a.at.steps) < len(b.at.steps) && slices.Equal(a.at.steps, b.at.steps[:len(a.at.steps)])
}

// rank orders the refusals of one place: an undeclared member, a missing one,
// then any other.
func rank(e *Error) int {
	switch e.Keyword {
	case additionalKeyword, namesKeyword:
		return 0
	case requiredKeyword:
		return 1
	default:
		return 2
	}
}

// applied returns the nodes checked at one place when n is: n, the node its
// $ref names, the members of its allOf, and the branch its if takes for v.
func (n *node) applied(v any) []*node {
	held := []*node{n}
	if n.ref != nil {
		held = append(held, n.ref.applied(v)...)
	}
	for _, each := range n.allOf {
		held = append(held, each.applied(v)...)
	}
	if n.ifNode == nil {
		return held
	}
	branch := n.elseNode
	if n.ifNode.matches(v, &place{}) {
		branch = n.thenNode
	}
	if branch != nil {
		held = append(held, branch.applied(v)...)
	}
	return held
}

// of is the value the step names inside v, or nil.
func (s step) of(v any) any {
	switch held := v.(type) {
	case map[string]any:
		if s.index < 0 {
			return held[s.name]
		}
	case []any:
		if s.index >= 0 && s.index < len(held) {
			return held[s.index]
		}
	}
	return nil
}

// valueAt is the value one JSON Pointer segment names inside v, or nil.
func valueAt(v any, segment string) any {
	switch held := v.(type) {
	case map[string]any:
		return held[segment]
	case []any:
		index, err := strconv.Atoi(segment)
		if err != nil || index < 0 || index >= len(held) {
			return nil
		}
		return held[index]
	default:
		return nil
	}
}

// closest returns the alternative a value matching none of them was written
// for, or nil where none or two remain. An alternative counts every node
// applied with it at v: each one's type must admit v, and its members are all
// of theirs.
func closest(alternatives []*node, v any) *node {
	var typed []*node
	for _, each := range alternatives {
		if admitsType(each.applied(v), v) {
			typed = append(typed, each)
		}
	}
	object, isObject := v.(map[string]any)
	if len(typed) == 1 || !isObject {
		return onlyOne(typed)
	}
	return onlyOne(mostDeclaring(typed, object))
}

// admitsType reports whether every type constraint of the nodes admits v.
func admitsType(nodes []*node, v any) bool {
	for _, n := range nodes {
		if len(n.types) > 0 && !hasAnyType(v, n.types) {
			return false
		}
	}
	return true
}

// mostDeclaring returns the alternatives declaring the most of an object's
// members, and of those, the ones declaring the fewest members in all.
func mostDeclaring(alternatives []*node, object map[string]any) []*node {
	var best []*node
	most, fewest := -1, 0
	for _, alternative := range alternatives {
		named, declared := declares(alternative, object)
		switch {
		case named > most || named == most && declared < fewest:
			best, most, fewest = append(best[:0], alternative), named, declared
		case named == most && declared == fewest:
			best = append(best, alternative)
		}
	}
	return best
}

// declares counts the object's members the alternative declares, with every
// node applied with it, and the members it declares in all.
func declares(alternative *node, object map[string]any) (named, declared int) {
	properties := map[string]bool{}
	for _, at := range alternative.applied(object) {
		for name := range at.properties {
			properties[name] = true
		}
	}
	for name := range object {
		if properties[name] {
			named++
		}
	}
	return named, len(properties)
}

func onlyOne(alternatives []*node) *node {
	if len(alternatives) != 1 {
		return nil
	}
	return alternatives[0]
}

// hasAnyType reports whether v is of one of the JSON Schema types.
func hasAnyType(v any, types []string) bool {
	for _, name := range types {
		if hasType(v, name) {
			return true
		}
	}
	return false
}

// segments are the member names and indexes of a JSON Pointer, unescaped.
func segments(pointer string) []string {
	if pointer == "" {
		return nil
	}
	split := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	for i, segment := range split {
		split[i] = strings.ReplaceAll(strings.ReplaceAll(segment, "~1", "/"), "~0", "~")
	}
	return split
}
