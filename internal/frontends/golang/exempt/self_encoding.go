package exempt

import (
	"go/types"
	"slices"
)

// selfEncoder is one method an encoder calls instead of walking fields, with the
// parameter and result counts its signature has, the last result an error. some is
// whether only some encoders of the direction call it, the others never.
type selfEncoder struct {
	name            string
	params, results int
	some            bool
}

// meeting is one defined type a walk of values meets, whether it meets a value of it that
// is not addressable, so that a method with a pointer receiver is not called, and whether
// it meets one that is.
type meeting struct {
	named       *types.Named
	plain       bool
	addressable bool
}

// addressing is every defined type a walk of several values meets, by its spelling, the
// walk entering every field as [encodingFlow.encodedTypes] does. A value is
// addressable where it is met through a pointer, as a slice element, or as an array
// element or a field of an addressable value, and not as the value itself, a map key
// or value, or a value an interface holds (https://pkg.go.dev/reflect#Value.CanAddr).
func (f *encodingFlow) addressing(values []types.Type, by *reach, tests bool) map[string]*meeting {
	type step struct {
		spelled     string
		addressable bool
	}
	spell := f.graph.stored.spell
	met := make(map[string]*meeting)
	seen := make(map[step]bool)
	stack := make([]walkStep, 0, len(values))
	for _, t := range values {
		stack = append(stack, walkStep{t: t})
	}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur.t == nil {
			continue
		}
		key := step{spelled: spell(cur.t), addressable: cur.addressable}
		if seen[key] {
			continue
		}
		seen[key] = true
		named, isNamed := types.Unalias(cur.t).(*types.Named)
		if isNamed && meets(met, key.spelled, &meeting{named: named, plain: !cur.addressable, addressable: cur.addressable}, by.encoders) {
			continue
		}
		stack = append(stack, f.beneath(cur, by.keys, tests)...)
	}
	return met
}

// meets adds how one value meets its defined type to met, and reports whether the value
// encodes itself.
func meets(met map[string]*meeting, spelled string, as *meeting, directions methodReach) bool {
	if one := met[spelled]; one != nil {
		one.plain, one.addressable = one.plain || as.plain, one.addressable || as.addressable
	} else {
		both := *as
		met[spelled] = &both
	}
	return encodesItself(as, directions)
}

// walkStep is one type [encodingFlow.addressing] meets, and whether the value met is
// addressable.
type walkStep struct {
	t           types.Type
	addressable bool
}

// beneath is the steps one step of [encodingFlow.addressing] leads to.
func (f *encodingFlow) beneath(cur walkStep, keys tagKeys, tests bool) []walkStep {
	switch u := types.Unalias(cur.t).(type) {
	case *types.Named:
		if !types.IsInterface(u) {
			return []walkStep{{t: u.Underlying(), addressable: cur.addressable}}
		}
	case *types.Pointer:
		return []walkStep{{t: u.Elem(), addressable: true}}
	case *types.Slice:
		return []walkStep{{t: u.Elem(), addressable: true}}
	case *types.Array:
		return []walkStep{{t: u.Elem(), addressable: cur.addressable}}
	case *types.Map:
		return []walkStep{{t: u.Key()}, {t: u.Elem()}}
	case *types.Struct:
		var next []walkStep
		for i := range u.NumFields() {
			field := u.Field(i)
			if !keys.enter(field, u.Tag(i)) {
				continue
			}
			for _, stored := range f.graph.stored.of(field, tests) {
				next = append(next, walkStep{t: stored})
			}
			if !types.IsInterface(field.Type()) {
				next = append(next, walkStep{t: field.Type(), addressable: cur.addressable})
			}
		}
		return next
	}
	return nil
}

// keepPromoting keeps the encoding method an encoder calls on a type that encodes
// itself, the first of its direction's [selfEncoders] the type has, and each embedded
// field through which the type has it, because calling the method reads that field.
// A method only some encoders call ([selfEncoder.some]) leaves the others to go on to
// the next.
func (f *encodingFlow) keepPromoting(named *types.Named, site *evidence, d *destination) {
	set := types.NewMethodSet(types.NewPointer(named))
	for direction, methods := range selfEncoders {
		if d.reach.encoders&direction == 0 {
			continue
		}
		for _, m := range methods {
			sel := declares(set, m)
			if sel == nil {
				continue
			}
			f.kept.promoted(named, sel, site, d.detail)
			if !m.some {
				break
			}
		}
	}
}

// promoted keeps, for a method t has by promotion, the method and each embedded
// field its selection crosses from t, because calling it on t reads those fields.
// A method t declares itself keeps nothing here.
func (r *retention) promoted(t types.Type, sel *types.Selection, site *evidence, detail string) {
	path := sel.Index()
	if len(path) < 2 {
		return
	}
	for _, i := range path[:len(path)-1] {
		if pointer, isPointer := t.Underlying().(*types.Pointer); isPointer {
			t = pointer.Elem()
		}
		st, isStruct := t.Underlying().(*types.Struct)
		if !isStruct {
			return
		}
		r.record(st.Field(i), site, detail)
		t = st.Field(i).Type()
	}
	r.record(sel.Obj(), site, detail)
}

// encodesItself reports whether a type met by a walk of standard encoders encodes itself
// in every one of the directions: its own method set holds a method of [selfEncoders] for the
// direction, or a pointer's does where every value of it the walk meets is addressable.
func encodesItself(met *meeting, directions methodReach) bool {
	if met == nil || directions == 0 {
		return false
	}
	for direction, methods := range selfEncoders {
		if directions&direction == 0 {
			continue
		}
		if !declaresAny(met.named, methods) && (met.plain || !declaresAny(types.NewPointer(met.named), methods)) {
			return false
		}
	}
	return true
}

// declaresAny reports whether the method set of t holds one of the methods with the
// signature its row gives.
func declaresAny(t types.Type, methods []selfEncoder) bool {
	set := types.NewMethodSet(t)
	return slices.ContainsFunc(methods, func(m selfEncoder) bool { return declares(set, m) != nil })
}

// declares is the selection of m in a method set where it has the signature m's row
// gives, nil where it has not.
func declares(set *types.MethodSet, m selfEncoder) *types.Selection {
	selection := set.Lookup(nil, m.name)
	if selection == nil {
		return nil
	}
	sig, isSignature := selection.Type().(*types.Signature)
	if !isSignature || sig.Params().Len() != m.params || sig.Results().Len() != m.results ||
		!types.Identical(sig.Results().At(m.results-1).Type(), types.Universe.Lookup("error").Type()) {
		return nil
	}
	return selection
}
