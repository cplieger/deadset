package document

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ErrMalformed reports a document that is not one strict JSON value: a syntax
// error, data after the value, or an object naming one member twice.
var ErrMalformed = errors.New("the document is not one strict JSON value")

// Error is one value a document is refused for: the JSON Pointer (RFC 6901) of
// the value, the empty string for the whole document, the keyword or the rule
// that refuses it, and why. Member is the name of the member a required,
// additionalProperties or propertyNames refusal is about, the object being at
// Pointer; it is empty for every other keyword.
type Error struct {
	// oneOf is the node whose oneOf no alternative matches, for a oneOf
	// refusal, so [Schema.FirstRefusal] explains that oneOf and not another
	// one checked at the same place.
	oneOf *node
	// at is the place Pointer spells, kept as steps until the refusal
	// leaves the package.
	at      *place
	Pointer string
	Keyword string
	Reason  string
	Member  string
}

// Error renders the refusal as one line.
func (e *Error) Error() string {
	at := e.Pointer
	if at == "" {
		at = "the document"
	}
	return fmt.Sprintf("%s: %s: %s", at, e.Keyword, e.Reason)
}

// Refusals is what a schema refuses in one value, in the order it checks the
// value. A refusal's Pointer is spelled only when [Refusals.At] takes it, so
// a check costs no copy of a long member name per refusal.
type Refusals struct {
	found []Error
}

// CheckValue returns what s refuses in v, a value decoded with its numbers
// kept as [json.Number]; none means v is an instance.
func (s *Schema) CheckValue(v any) Refusals {
	var found Refusals
	s.root.check(v, &place{}, &found.found)
	return found
}

// Len is the number of refusals.
func (r Refusals) Len() int { return len(r.found) }

// At returns refusal i with its Pointer spelled.
func (r Refusals) At(i int) *Error {
	refused := r.found[i]
	refused.render()
	return &refused
}

// IsAt reports whether refusal i is at the value the JSON Pointer names,
// spelling none of its steps.
func (r Refusals) IsAt(i int, pointer string) bool {
	steps := r.found[i].at.steps
	names := segments(pointer)
	if len(names) != len(steps) {
		return false
	}
	for j, s := range steps {
		if s.index >= 0 && names[j] != strconv.Itoa(s.index) || s.index < 0 && names[j] != s.name {
			return false
		}
	}
	return true
}

// Decode reads data as one strict JSON value with its numbers kept exact, the
// value [Schema.CheckValue] reads. A refusal wraps [ErrMalformed].
func Decode(data []byte) (any, error) {
	v, err := decode(data)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return v, nil
}

// Unmarshal reads data as one strict JSON instance of s into v. A document
// that is not strict JSON is refused wrapping [ErrMalformed], and one s
// refuses as the [*Error] [Schema.FirstRefusal] names.
func (s *Schema) Unmarshal(data []byte, v any) error {
	value, err := Decode(data)
	if err != nil {
		return err
	}
	if refused := s.FirstRefusal(value); refused != nil {
		return refused
	}
	return json.Unmarshal(data, v)
}

// render spells Pointer from the place the refusal was found at.
func (e *Error) render() {
	if e.at != nil {
		e.Pointer = pointer(e.at.steps)
	}
}

// step is one member name, or one array index when index is not -1.
type step struct {
	name  string
	index int
}

// place is where a walk is, one step per level entered. A walk enters and
// leaves each value on the same steps, so a step costs no copy of the pointer
// however long a member name is; a refusal copies the steps and one leaving
// the package renders them.
type place struct {
	steps []step
}

func (p *place) member(name string) { p.steps = append(p.steps, step{name: name, index: -1}) }

func (p *place) item(index int) { p.steps = append(p.steps, step{index: index}) }

func (p *place) leave() { p.steps = p.steps[:len(p.steps)-1] }

// here is a copy of the place, for a refusal found at it.
func (p *place) here() *place { return &place{steps: slices.Clone(p.steps)} }

// pointer spells steps as a JSON Pointer (RFC 6901).
func pointer(steps []step) string {
	var b strings.Builder
	for _, s := range steps {
		b.WriteByte('/')
		if s.index >= 0 {
			b.WriteString(strconv.Itoa(s.index))
			continue
		}
		b.WriteString(escape(s.name))
	}
	return b.String()
}

// escape spells one member name as a JSON Pointer token.
func escape(name string) string {
	return strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
}
