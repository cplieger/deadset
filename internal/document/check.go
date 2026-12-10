package document

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// decode reads one strict JSON value with its numbers kept exact: data after
// it, or an object naming one member twice, is refused. Member names compare
// as bytes, as the Contract compares keys, so Foo and foo are two members.
func decode(body []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	v, err := decodeValue(dec, &place{})
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("data follows the value")
	}
	return v, nil
}

// decodeValue reads the value at dec's position, which at names.
func decodeValue(dec *json.Decoder, at *place) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		return decodeObject(dec, at)
	case json.Delim('['):
		return decodeArray(dec, at)
	}
	return tok, nil
}

// decodeObject reads the members of the object whose opening brace dec has
// read, and its closing brace.
func decodeObject(dec *json.Decoder, at *place) (map[string]any, error) {
	members := map[string]any{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, isName := tok.(string)
		if !isName {
			return nil, fmt.Errorf("want a member name, got %v", tok)
		}
		if _, held := members[name]; held {
			where := "the document"
			if len(at.steps) > 0 {
				where = "the object at " + pointer(at.steps)
			}
			return nil, fmt.Errorf("%s names the member %q twice", where, name)
		}
		at.member(name)
		members[name], err = decodeValue(dec, at)
		at.leave()
		if err != nil {
			return nil, err
		}
	}
	_, err := dec.Token()
	return members, err
}

// decodeArray reads the items of the array whose opening bracket dec has
// read, and its closing bracket.
func decodeArray(dec *json.Decoder, at *place) ([]any, error) {
	items := []any{}
	for i := 0; dec.More(); i++ {
		at.item(i)
		v, err := decodeValue(dec, at)
		at.leave()
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	_, err := dec.Token()
	return items, err
}

// check appends what n refuses in v to found.
func (n *node) check(v any, at *place, found *[]Error) {
	if n.ref != nil {
		n.ref.check(v, at, found)
	}
	if n.never {
		*found = append(*found, Error{Keyword: "false", at: at.here(), Reason: "no value is allowed here"})
		return
	}
	if len(n.types) > 0 && !slices.ContainsFunc(n.types, func(t string) bool { return hasType(v, t) }) {
		*found = append(*found, Error{
			Keyword: typeKeyword, at: at.here(),
			Reason: fmt.Sprintf("the value is %s, want %v", typeOf(v), n.types),
		})
		return
	}
	n.checkValue(v, at, found)
	switch value := v.(type) {
	case string:
		n.checkString(value, at, found)
	case json.Number:
		n.checkNumber(value, at, found)
	case map[string]any:
		n.checkObject(value, at, found)
	case []any:
		n.checkArray(value, at, found)
	}
	n.checkApplicators(v, at, found)
}

// checkValue applies enum and const.
func (n *node) checkValue(v any, at *place, found *[]Error) {
	if n.enum == nil && n.constant == nil {
		return
	}
	encoded := canonical(v)
	if n.enum != nil && !slices.Contains(n.enum, encoded) {
		*found = append(*found, Error{
			Keyword: "enum", at: at.here(),
			Reason: encoded + " is not one of the values the schema lists",
		})
	}
	if n.constant != nil && *n.constant != encoded {
		*found = append(*found, Error{
			Keyword: "const", at: at.here(),
			Reason: fmt.Sprintf("%s is not %s", encoded, *n.constant),
		})
	}
}

// visiblePattern is a pattern as a refusal states it: each rune past ASCII that is
// a control, a format character or a space written as an RE2 escape, so the
// message is one line of visible text and still names the same expression.
func visiblePattern(pattern string) string {
	var b strings.Builder
	for _, r := range pattern {
		if r > unicode.MaxASCII && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Z) {
			fmt.Fprintf(&b, `\x{%04X}`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// checkString applies pattern and minLength.
func (n *node) checkString(v string, at *place, found *[]Error) {
	if n.pattern != nil && !n.pattern.MatchString(v) {
		*found = append(*found, Error{
			Keyword: "pattern", at: at.here(),
			Reason: fmt.Sprintf("%q does not match %s", v, visiblePattern(n.pattern.String())),
		})
	}
	if utf8.RuneCountInString(v) < n.minLen {
		*found = append(*found, Error{
			Keyword: "minLength", at: at.here(),
			Reason: fmt.Sprintf("%q is shorter than %d characters", v, n.minLen),
		})
	}
}

// checkNumber applies minimum and maximum.
func (n *node) checkNumber(v json.Number, at *place, found *[]Error) {
	if n.minimum == nil && n.maximum == nil {
		return
	}
	value, parsed := new(big.Rat).SetString(v.String())
	if !parsed {
		return
	}
	if n.minimum != nil && value.Cmp(n.minimum) < 0 {
		*found = append(*found, Error{
			Keyword: "minimum", at: at.here(),
			Reason: fmt.Sprintf("%s is below %s", v, n.minimum.RatString()),
		})
	}
	if n.maximum != nil && value.Cmp(n.maximum) > 0 {
		*found = append(*found, Error{
			Keyword: "maximum", at: at.here(),
			Reason: fmt.Sprintf("%s is above %s", v, n.maximum.RatString()),
		})
	}
}

// checkObject applies required, minProperties, propertyNames and every member
// keyword.
func (n *node) checkObject(v map[string]any, at *place, found *[]Error) {
	for _, name := range slices.Sorted(maps.Keys(v)) {
		n.checkName(name, at, found)
		n.checkMember(name, v[name], at, found)
	}
	for _, name := range n.required {
		if _, held := v[name]; !held {
			*found = append(*found, missing(name, at))
		}
	}
	n.checkMembers(len(v), at, found)
}

// checkName applies propertyNames to one member name of the object at at.
func (n *node) checkName(name string, at *place, found *[]Error) {
	if n.names == nil {
		return
	}
	var refused []Error
	n.names.check(name, at, &refused)
	if len(refused) > 0 {
		*found = append(*found, Error{
			Keyword: namesKeyword, at: at.here(), Member: name,
			Reason: "the member name " + strconv.Quote(name) + ": " + refused[0].Reason,
		})
	}
}

// checkMembers applies minProperties to an object of length members.
func (n *node) checkMembers(length int, at *place, found *[]Error) {
	if length < n.minProps {
		*found = append(*found, Error{
			Keyword: "minProperties", at: at.here(),
			Reason: fmt.Sprintf("the object holds %d members, fewer than %d", length, n.minProps),
		})
	}
}

// checkMember applies properties, patternProperties and additionalProperties to one
// member of an object.
func (n *node) checkMember(name string, v any, at *place, found *[]Error) {
	at.member(name)
	declared, named := n.properties[name]
	if named {
		declared.check(v, at, found)
	}
	for _, p := range n.patterns {
		if p.pattern.MatchString(name) {
			named = true
			p.schema.check(v, at, found)
		}
	}
	switch {
	case named || n.additional == nil:
	case n.additional.never:
		at.leave()
		*found = append(*found, unknown(name, at))
		return
	default:
		n.additional.check(v, at, found)
	}
	at.leave()
}

// missing is the violation of one required member that is absent.
func missing(name string, at *place) Error {
	return Error{Keyword: requiredKeyword, at: at.here(), Member: name, Reason: "the member " + strconv.Quote(name) + " is absent"}
}

// unknown is the violation of one member the schema does not declare.
func unknown(name string, at *place) Error {
	return Error{
		Keyword: additionalKeyword, at: at.here(), Member: name,
		Reason: "the member " + strconv.Quote(name) + " is not one the schema declares",
	}
}

// checkArray applies items, minItems, maxItems and uniqueItems.
func (n *node) checkArray(v []any, at *place, found *[]Error) {
	if n.items != nil {
		for i, item := range v {
			at.item(i)
			n.items.check(item, at, found)
			at.leave()
		}
	}
	n.checkCount(len(v), at, found)
	if !n.unique {
		return
	}
	seen := make(map[string]bool, len(v))
	for _, item := range v {
		encoded := canonical(item)
		if seen[encoded] {
			*found = append(*found, Error{
				Keyword: "uniqueItems", at: at.here(),
				Reason: encoded + " is listed twice",
			})
			return
		}
		seen[encoded] = true
	}
}

// checkCount applies minItems and maxItems to an array of length n.
func (n *node) checkCount(length int, at *place, found *[]Error) {
	if length < n.minItems {
		*found = append(*found, Error{
			Keyword: "minItems", at: at.here(),
			Reason: fmt.Sprintf("the array holds %d items, fewer than %d", length, n.minItems),
		})
	}
	if n.maxItems != nil && length > *n.maxItems {
		*found = append(*found, Error{
			Keyword: "maxItems", at: at.here(),
			Reason: fmt.Sprintf("the array holds %d items, more than %d", length, *n.maxItems),
		})
	}
}

// checkApplicators applies allOf, anyOf, oneOf, not and if, then and else. A failed
// anyOf, oneOf or not is one violation of its own keyword, because no single branch
// is the one the value should have matched.
func (n *node) checkApplicators(v any, at *place, found *[]Error) {
	for _, each := range n.allOf {
		each.check(v, at, found)
	}
	if n.anyOf != nil && countMatching(n.anyOf, v, at) == 0 {
		*found = append(*found, Error{Keyword: "anyOf", at: at.here(), Reason: "the value matches none of the alternatives"})
	}
	if n.oneOf != nil {
		if matched := countMatching(n.oneOf, v, at); matched != 1 {
			refused := Error{
				Keyword: oneOfKeyword, at: at.here(),
				Reason: fmt.Sprintf("the value matches %d of the alternatives, want exactly one", matched),
			}
			if matched == 0 {
				refused.oneOf = n
			}
			*found = append(*found, refused)
		}
	}
	if n.not != nil && n.not.matches(v, at) {
		*found = append(*found, Error{Keyword: "not", at: at.here(), Reason: n.not.forbidden()})
	}
	if n.ifNode == nil {
		return
	}
	branch := n.elseNode
	if n.ifNode.matches(v, at) {
		branch = n.thenNode
	}
	if branch != nil {
		branch.check(v, at, found)
	}
}

// forbidden says what a value matching a not schema holds. A not over required alone
// names the members, which is the shape of a rule forbidding a member.
func (n *node) forbidden() string {
	if n.ref == nil && len(n.required) > 0 && len(n.types) == 0 && n.properties == nil && n.allOf == nil && n.anyOf == nil {
		return fmt.Sprintf("the value holds %v, which the schema forbids here", n.required)
	}
	return "the value matches a schema it must not match"
}

// matches reports whether v is an instance of n.
func (n *node) matches(v any, at *place) bool {
	var found []Error
	n.check(v, at, &found)
	return len(found) == 0
}

// countMatching counts the schemas of a list v is an instance of.
func countMatching(list []*node, v any, at *place) int {
	matched := 0
	for _, each := range list {
		if each.matches(v, at) {
			matched++
		}
	}
	return matched
}

// hasType reports whether v is of one JSON Schema type.
func hasType(v any, name string) bool {
	switch value := v.(type) {
	case nil:
		return name == "null"
	case bool:
		return name == "boolean"
	case string:
		return name == "string"
	case map[string]any:
		return name == objectType
	case []any:
		return name == arrayType
	case json.Number:
		if name == "number" {
			return true
		}
		n, parsed := new(big.Rat).SetString(value.String())
		return name == "integer" && parsed && n.IsInt()
	}
	return false
}

// typeOf names the JSON type of v for a message.
func typeOf(v any) string {
	for _, name := range []string{"null", "boolean", "string", objectType, arrayType, "integer", "number"} {
		if hasType(v, name) {
			return name
		}
	}
	return fmt.Sprintf("%T", v)
}

// canonical is one value's encoding with object members sorted, so two equal values
// encode alike.
func canonical(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(encoded)
}
