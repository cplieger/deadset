package exempt

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strconv"
)

// encoderWalk retains what the places that read values in one way read of them: each
// defined type a value leads to once, at the first of those places that reaches it, since
// [Compute] keeps the first site of each fact for the program's code, for a test's and for
// a consumer's.
type encoderWalk struct {
	f     *encodingFlow
	d     *destination
	tests bool // the places are in test code, whose own stores count
	from  []sitedArrival

	read   visits[string, evidence] // the defined types read, by their spelling
	itself map[string]bool          // the ones among them read as types that encode themselves
	met    map[string]*meeting      // how a standard encoder meets each type
}

// visits is the places that have read one thing.
type visits[K, P comparable] map[K][]P

// add records one more place, and reports whether it is new and no more than most have.
func (v visits[K, P]) add(read K, place P, most int) bool {
	if len(v[read]) == most || slices.Contains(v[read], place) {
		return false
	}
	v[read] = append(v[read], place)
	return true
}

// places is how many places read each thing: the first, and where a place may fill what
// it reads a second, because each such read needs the decoder of another place
// ([unwrittenRead.filledBy]).
func (w *encoderWalk) places() int {
	if w.d.reach.fills {
		return 2
	}
	return 1
}

// sitedArrival is one arrival with its evidence.
type sitedArrival struct {
	*arrival
	site evidence
}

// reachedType is one defined type a walk reaches, and where test code stores the value
// that leads to it, where only test code does.
type reachedType struct {
	named *types.Named
	at    token.Pos
}

// walkKey is one step of a walk, with tests one that reads what test code stores in a
// field too, by the encoders of keys ([tagKeys.enter]).
type walkKey struct {
	t     types.Type
	keys  tagKeys
	tests bool
}

// retainAll retains what every arrival reaches, one walk for the arrivals of each kind
// ([destination.key]), in the order of their sites.
func (f *encodingFlow) retainAll(arrivals []arrival) error {
	sited := make([]sitedArrival, 0, len(arrivals))
	for i := range arrivals {
		if len(arrivals[i].types) == 0 {
			continue
		}
		site, err := f.kept.site(arrivals[i].at)
		if err != nil {
			return err
		}
		sited = append(sited, sitedArrival{arrival: &arrivals[i], site: site})
	}
	slices.SortStableFunc(sited, func(a, b sitedArrival) int {
		return bySite(&Exemption{Consumer: a.site.consumer, File: a.site.file, Site: a.site.at}, &Exemption{Consumer: b.site.consumer, File: b.site.file, Site: b.site.at})
	})
	var walks []*encoderWalk
	kinds := make(map[string]*encoderWalk)
	for i := range sited {
		a := &sited[i]
		kind := strconv.Itoa(i) // a template's names are like no other's
		if a.d.named == nil {
			kind = a.d.key() + fmt.Sprint("\x00", a.site.consumer, a.site.build, a.site.testCode())
		}
		w := kinds[kind]
		if w == nil {
			w = &encoderWalk{f: f, d: &a.d, tests: f.kept.in.testCode(a.at), read: make(visits[string, evidence]), itself: make(map[string]bool)}
			kinds[kind] = w
			walks = append(walks, w)
		}
		w.from = append(w.from, *a)
	}
	for _, w := range walks {
		if err := w.retain(); err != nil {
			return err
		}
	}
	return nil
}

// retain walks from every value, and once more for the program's own code, over what test
// code stores in the fields it reads.
func (w *encoderWalk) retain() error {
	w.meet(w.tests)
	values := make(visits[types.Type, evidence])
	for i := range w.from {
		for _, t := range w.from[i].types {
			if values.add(t, w.from[i].site, w.places()) {
				w.value(t, &w.from[i].site)
			}
		}
	}
	if w.tests || w.d.reach.storesOnly() {
		return nil
	}
	return w.retainTests()
}

// value retains what one value of type t reads: the fields of each struct type with no
// name it is composed of, which are symbols of the type that holds it, and each defined
// type it leads to.
func (w *encoderWalk) value(t types.Type, site *evidence) {
	if w.d.reach.storesOnly() {
		for _, named := range concreteTypes(namedTypesReached(t)) {
			w.members(named, site)
		}
		return
	}
	_, unnamed := typesReached(t)
	for _, st := range unnamed {
		w.f.fields(st, site, w.d)
	}
	for queue := w.f.encodedTypes(t, w.d.reach.keys, w.tests); len(queue) > 0; queue = queue[1:] {
		if named := queue[0].named; w.members(named, site) {
			queue = append(queue, w.next(named, w.tests)...)
		}
	}
}

// retainTests retains, as evidence of the test code that stores it, each type the values
// of the program's own code lead to only by what tests store in a field.
func (w *encoderWalk) retainTests() error {
	w.meet(true)
	passed := make(visits[string, token.Pos])
	for i := range w.from {
		for _, t := range w.from[i].types {
			for queue := w.f.encodedTypes(t, w.d.reach.keys, true); len(queue) > 0; queue = queue[1:] {
				if !passed.add(w.f.graph.stored.spell(queue[0].named), queue[0].at, w.places()+1) {
					continue
				}
				if err := w.storedByTest(&queue[0]); err != nil {
					return err
				}
				queue = append(queue, w.after(&queue[0])...)
			}
		}
	}
	return nil
}

// storedByTest retains one type only a store of test code leads to, at that store, also
// where the program's own code reads the type only as one that encodes itself and the
// stored value does not.
func (w *encoderWalk) storedByTest(one *reachedType) error {
	spelled := w.f.graph.stored.spell(one.named)
	byProgram := slices.ContainsFunc(w.read[spelled], func(site evidence) bool { return !site.testCode() })
	if !one.at.IsValid() || byProgram && !w.opened(spelled) {
		return nil
	}
	site, err := w.f.kept.site(one.at)
	if err != nil {
		return err
	}
	w.members(one.named, &site)
	return nil
}

// after is each type one type leads to by what tests store too: where only test code
// leads to the one, only test code leads to the next.
func (w *encoderWalk) after(one *reachedType) []reachedType {
	next := slices.Clone(w.next(one.named, true))
	for i := range next {
		if !next[i].at.IsValid() {
			next[i].at = one.at
		}
	}
	return next
}

// members retains what the walk reads of one defined type, for as many places as read it
// ([encoderWalk.places]), and reports whether it does now.
func (w *encoderWalk) members(named *types.Named, site *evidence) bool {
	spelled := w.f.graph.stored.spell(named)
	if opened := w.opened(spelled); !w.read.add(spelled, *site, w.places()) && !opened {
		return false
	}
	w.itself[spelled] = encodesItself(w.met[spelled], w.d.reach.encoders)
	w.f.members(named, site, w.d, w.met[spelled])
	return true
}

// opened reports whether a type read as one that encodes itself is met now by a value
// that does not.
func (w *encoderWalk) opened(spelled string) bool {
	return w.itself[spelled] && !encodesItself(w.met[spelled], w.d.reach.encoders)
}

// next is each defined type one reached type leads to: the ones its members are composed
// of, a type that encodes itself having none, and the ones the results of the methods the
// destination calls on it are.
func (w *encoderWalk) next(named *types.Named, tests bool) []reachedType {
	var next []reachedType
	if !encodesItself(w.met[w.f.graph.stored.spell(named)], w.d.reach.encoders) {
		next = w.f.membersReached(named, w.d.reach.keys, tests)
	}
	if w.d.reach.results {
		next = append(slices.Clone(next), w.f.resultsCalled(named, w.d, tests)...)
	}
	return next
}

// meet finds how the standard encoders among the places meet each type the values lead
// to, with tests by what tests store in a field too.
func (w *encoderWalk) meet(tests bool) {
	if w.d.reach.encoders == 0 {
		return
	}
	var values []types.Type
	for i := range w.from {
		values = append(values, w.from[i].types...)
	}
	w.met = w.f.addressing(values, &w.d.reach, tests)
}
