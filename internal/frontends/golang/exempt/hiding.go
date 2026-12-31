package exempt

import (
	"cmp"
	"go/types"
	"reflect"
	"slices"
	"strings"
)

// A field may do its work by its name alone. It hides a field or a method that an
// embedded type would give the struct, so deleting it gives the struct that member:
// an encoder then writes one more name, or the value satisfies one more interface.

// hiddenKeys are the tag keys whose encoders write a field of an embedded struct under
// the struct itself and let a shallower field of the same name win
// (https://pkg.go.dev/encoding/json#Marshal, https://pkg.go.dev/encoding/xml#Marshal).
// The YAML packages refuse a struct that names one key twice.
var hiddenKeys = []tagKeys{jsonKey, jsonV2Key, xmlKey, tomlKey}

// namedField is one field an encoder may write under a struct, the name it writes it
// under, whether a tag gives that name, and how many embedded structs it is promoted
// through.
type namedField struct {
	field  *types.Var
	name   string
	depth  int
	tagged bool
}

// hiders is each field of st, or of a struct st embeds, without which an encoder of k
// writes another field under the field's name. Zero keys, which name no encoder, stand
// for each encoder that promotes fields.
func (k tagKeys) hiders(st *types.Struct) []*types.Var {
	if !embedsAny(st) {
		return nil
	}
	var found []*types.Var
	for _, key := range hiddenKeys {
		if k == 0 || k&key != 0 {
			found = append(found, hidersOf(key.promoted(st, 0, make(map[*types.Struct]bool)))...)
		}
	}
	return found
}

// hidersOf is each of the fields one encoder may write under a struct without which
// another of them is the one it writes under that name.
func hidersOf(written []namedField) []*types.Var {
	byName := make(map[string][]namedField, len(written))
	for _, one := range written {
		byName[one.name] = append(byName[one.name], one)
	}
	var found []*types.Var
	for _, one := range written {
		group := byName[one.name]
		others := slices.DeleteFunc(slices.Clone(group), func(other namedField) bool { return other.field == one.field })
		if shown := dominant(others); shown != nil && shown != dominant(group) {
			found = append(found, one.field)
		}
	}
	return found
}

// promoted is each field the encoder of one key may write under st, those of the
// structs it embeds without a name of their own among them.
func (k tagKeys) promoted(st *types.Struct, depth int, above map[*types.Struct]bool) []namedField {
	if above[st] {
		return nil
	}
	above[st] = true
	defer delete(above, st)
	var found []namedField
	for i := range st.NumFields() {
		field, tag := st.Field(i), st.Tag(i)
		if !k.visits(field, tag) {
			continue
		}
		name, _, _ := strings.Cut(reflect.StructTag(tag).Get(tagNames[k]), ",")
		if inner, isStruct := embeddedStruct(field); isStruct && name == "" {
			found = append(found, k.promoted(inner, depth+1, above)...)
			continue
		}
		found = append(found, namedField{field: field, name: cmp.Or(name, field.Name()), depth: depth, tagged: name != ""})
	}
	return found
}

// dominant is the field an encoder writes of several under one name: the shallowest,
// of several the one whose name a tag gives, and none where that leaves more than one.
func dominant(group []namedField) *types.Var {
	var best []namedField
	for _, one := range group {
		if len(best) > 0 {
			if order := cmp.Or(cmp.Compare(one.depth, best[0].depth), byTag(one, best[0])); order > 0 {
				continue
			} else if order < 0 {
				best = best[:0]
			}
		}
		best = append(best, one)
	}
	if len(best) != 1 {
		return nil
	}
	return best[0].field
}

// byTag orders a field whose name a tag gives before one named by its declaration.
func byTag(a, b namedField) int {
	switch {
	case a.tagged == b.tagged:
		return 0
	case a.tagged:
		return -1
	}
	return 1
}

// methodHiders is each member by which t, or a struct it embeds, lacks a method of an
// embedded type: the field without which its values have the method, and where that
// field is embedded, the member of its type that has the method's name as well.
func methodHiders(t types.Type, above map[*types.Struct]bool) []answer {
	st, isStruct := structOf(t)
	if !isStruct || above[st] || !embedsAny(st) {
		return nil
	}
	above[st] = true
	var found []answer
	_, isPointer := types.Unalias(t).Underlying().(*types.Pointer)
	promoted := methodSetOf(st, isPointer, (*types.Var).Embedded)
	for field := range st.Fields() {
		switch {
		case field.Embedded():
			found = append(found, hiddenBeside(t, st, field, isPointer)...)
			found = append(found, methodHiders(field.Type(), above)...)
		case promoted.Lookup(field.Pkg(), field.Name()) != nil:
			found = append(found, answer{method: field})
		}
	}
	return found
}

// hiddenBeside is what [methodHiders] answers of one embedded field of st, the struct t
// is or points to.
func hiddenBeside(t types.Type, st *types.Struct, field *types.Var, isPointer bool) []answer {
	var found []answer
	has := types.NewMethodSet(t)
	for m := range methodSetOf(st, isPointer, func(other *types.Var) bool { return other != field }).Methods() {
		if has.Lookup(m.Obj().Pkg(), m.Obj().Name()) == nil {
			found = append(found, hiderOf(field, m.Obj()))
		}
	}
	return found
}

// methodSetOf is the method set of a struct with those fields of st that keep holds for,
// or of a pointer to it.
func methodSetOf(st *types.Struct, isPointer bool, keep func(*types.Var) bool) *types.MethodSet {
	var fields []*types.Var
	for field := range st.Fields() {
		if keep(field) {
			fields = append(fields, field)
		}
	}
	var t types.Type = types.NewStruct(fields, nil)
	if isPointer {
		t = types.NewPointer(t)
	}
	return types.NewMethodSet(t)
}

// hiderOf is the member by which one embedded field hides a method: the field itself where
// it has the method's name, and else the member of its type that has.
func hiderOf(field *types.Var, method types.Object) answer {
	if field.Name() != method.Name() {
		if member, index, _ := types.LookupFieldOrMethod(field.Type(), true, method.Pkg(), method.Name()); member != nil {
			return answer{method: member, through: append([]*types.Var{field}, embeddedPath(field.Type(), index)...)}
		}
	}
	return answer{method: field}
}

// embedsAny reports whether a struct has an embedded field.
func embedsAny(st *types.Struct) bool {
	for field := range st.Fields() {
		if field.Embedded() {
			return true
		}
	}
	return false
}

// embeddedStruct is the struct an embedded field holds, or points to.
func embeddedStruct(field *types.Var) (*types.Struct, bool) {
	if !field.Embedded() {
		return nil, false
	}
	return structOf(field.Type())
}

// structOf is the struct a type is, or points to.
func structOf(t types.Type) (*types.Struct, bool) {
	if pointer, isPointer := types.Unalias(t).Underlying().(*types.Pointer); isPointer {
		t = pointer.Elem()
	}
	st, isStruct := types.Unalias(t).Underlying().(*types.Struct)
	return st, isStruct
}
