package liveness

import (
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
)

// configured returns what the three passes would have returned for each of
// configs configurations of the hand-built graph, given which configurations hold
// each declaration.
//
// A reference belongs to every configuration holding both the declaration that
// makes it and the declaration it names, and a root to every configuration
// holding the symbol it names, which is what a load produces: a file another
// platform does not compile makes no reference and declares no root there.
func (b *graphBuilder) configured(configs int, in func(config int, name string) bool) []Configured {
	per := make([]Configured, configs)
	for config := range configs {
		holds := func(id inventory.SymbolID) bool { return in(config, b.named[id]) }
		for _, s := range b.sorted() {
			if holds(s.ID) {
				per[config].Symbols = append(per[config].Symbols, s)
			}
		}
		for _, r := range b.refs {
			if holds(r.From) && holds(r.To) {
				per[config].References = append(per[config].References, r)
			}
		}
		for _, r := range b.roots {
			if holds(r.ID) {
				per[config].Roots = append(per[config].Roots, r)
			}
		}
	}
	return per
}

// handTests is the hand-built graph's test classes, under which its support file's
// package is test support.
var handTests = roots.TestClasses{Support: map[load.PackageID]bool{handPackageOf(handSupportFile): true}}

// The prefix every reference of the matrix fixture's one package carries.
const matrixPackage = "go://example.com/matrix#"

// linuxAmd64 and windowsAmd64 are the two configurations the matrix fixtures are
// loaded under: two platforms whose constrained files are both in the tree, which
// is what makes the two loads different sets of source.
func linuxAmd64() load.Configuration {
	return load.Configuration{ID: "linux-amd64", OS: "linux", Arch: "amd64"}
}

func windowsAmd64() load.Configuration {
	return load.Configuration{ID: "windows-amd64", OS: "windows", Arch: "amd64"}
}

// configuredOf runs over one configuration of one directory the three passes the
// sweep reads, so a matrix is assembled from the production pipeline rather than
// from an inventory written by hand.
func configuredOf(t *testing.T, dir string, c load.Configuration, opts roots.RootOptions) Configured {
	t.Helper()

	result, target := loadDirUnder(t.Context(), t, dir, c)
	symbols, rs, err := inventoryOf(result, target, os.ReadFile)
	if err != nil {
		t.Fatalf("Setup: Symbols(%s): %v", c.ID, err)
	}
	refs, _, err := facts.References(result, rs, symbols, roots.TestClasses{})
	if err != nil {
		t.Fatalf("Setup: References(%s): %v", c.ID, err)
	}
	roots, _ := roots.Roots(result, rs, symbols, opts)
	return Configured{Symbols: symbols, References: refs, Roots: roots}
}

func TestMergeRefusesAMatrixItCannotKeyAConfigurationOf(t *testing.T) {
	t.Parallel()
	cases := map[string]int{
		"no configuration":                 0,
		"one configuration past the bound": inventory.MaxConfigurations + 1,
	}
	for name, count := range cases {
		t.Run(name, func(t *testing.T) {
			per := make([]Configured, count)
			if _, err := Merge(per, handTests); !errors.Is(err, ErrMatrix) {
				t.Errorf("Merge over %d configurations = _, %v, want %v", count, err, ErrMatrix)
			}
		})
	}
}

func TestMergeKeepsOneSymbolPerPositionWithTheFirstConfigurationsFields(t *testing.T) {
	t.Parallel()
	b := newGraphBuilder(t).add("first", "second")
	per := b.configured(2, func(int, string) bool { return true })

	// The second configuration's copy of one declaration carries fields of its
	// own, which one source position cannot produce and the merge therefore
	// decides by the lowest configuration index.
	per[1].Symbols[0].EndLine = 99
	merged, err := Merge(per, handTests)
	if err != nil {
		t.Fatalf("Merge = _, %v, want no error", err)
	}

	if len(merged.Symbols) != len(per[0].Symbols) {
		t.Fatalf("Merge over two configurations of one inventory returned %d symbols, want %d",
			len(merged.Symbols), len(per[0].Symbols))
	}
	if got := merged.Symbols[0].EndLine; got != per[0].Symbols[0].EndLine {
		t.Errorf("Merge kept EndLine %d for %s, want the first configuration's %d",
			got, merged.Symbols[0].ID, per[0].Symbols[0].EndLine)
	}
	if got := merged.Symbols[0].Configs.Indexes(); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("Merge named configurations %v for %s, want [0 1]", got, merged.Symbols[0].ID)
	}
}

func TestMergeCarriesEveryConfigurationsReferencesAndRoots(t *testing.T) {
	t.Parallel()
	b := newGraphBuilder(t).add("caller", "target")
	b.ref("caller", "target")
	b.root("caller", roots.RootMain)
	per := b.configured(2, func(int, string) bool { return true })

	merged, err := Merge(per, handTests)
	if err != nil {
		t.Fatalf("Merge = _, %v, want no error", err)
	}

	// Each configuration's reference and root come through with the
	// configuration they were seen in, which the merge is what keys.
	if got := configsOfRefs(merged.References); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("Merge over two configurations returned references of configurations %v, want [0 1]", got)
	}
	if got := configsOfRoots(merged.Roots); !slices.Equal(got, []int{0, 1}) {
		t.Errorf("Merge over two configurations returned roots of configurations %v, want [0 1]", got)
	}
}

// configsOfRefs lists the configuration of every reference, in the order given.
func configsOfRefs(refs []facts.Reference) []int {
	found := make([]int, 0, len(refs))
	for _, r := range refs {
		found = append(found, r.Configs.Indexes()...)
	}
	return found
}

// configsOfRoots lists the configuration of every root, in the order given.
func configsOfRoots(roots []roots.Root) []int {
	found := make([]int, 0, len(roots))
	for _, r := range roots {
		found = append(found, r.Config)
	}
	return found
}

func TestMergeCarriesEveryConfigurationsUnmatchedStrings(t *testing.T) {
	t.Parallel()
	b := newGraphBuilder(t).add("only")
	per := b.configured(2, func(int, string) bool { return true })
	per[0].Unmatched = []roots.Unmatched{{Source: "first"}}
	per[1].Unmatched = []roots.Unmatched{{Source: "second"}}

	merged, err := Merge(per, handTests)
	if err != nil {
		t.Fatalf("Merge = _, %v, want no error", err)
	}

	want := []roots.Unmatched{{Source: "first"}, {Source: "second"}}
	if !reflect.DeepEqual(merged.Unmatched, want) {
		t.Errorf("Merge over two configurations returned unmatched %+v, want %+v", merged.Unmatched, want)
	}
}

func TestConfigSetHoldsEveryConfigurationInTheMatrixAndNoneOutsideIt(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		set  inventory.ConfigSet
		want []int
	}{
		"no configuration":               {set: 0, want: []int{}},
		"the first":                      {set: inventory.ConfigSet(0).With(0), want: []int{0}},
		"the first and the last":         {set: inventory.ConfigSet(0).With(0).With(inventory.MaxConfigurations - 1), want: []int{0, inventory.MaxConfigurations - 1}},
		"one configuration past the set": {set: inventory.ConfigSet(0).With(inventory.MaxConfigurations), want: []int{}},
		"a negative configuration":       {set: inventory.ConfigSet(0).With(-1), want: []int{}},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			if got := test.set.Indexes(); !slices.Equal(got, test.want) {
				t.Errorf("ConfigSet(%d).Indexes() = %v, want %v", test.set, got, test.want)
			}
			for _, config := range []int{-1, inventory.MaxConfigurations, inventory.MaxConfigurations + 1} {
				if test.set.Has(config) {
					t.Errorf("ConfigSet(%d).has(%d) = true, want false", test.set, config)
				}
			}
		})
	}
}

// mergedMatrix is one archive loaded under several configurations and merged, with
// the names a failure message reads by.
type mergedMatrix struct {
	byID   map[inventory.SymbolID]inventory.Symbol
	byRef  map[string]inventory.SymbolID
	merged Merged
	ids    []string // per configuration, its identifier
}

// matrixOf extracts one archive, runs the three passes over every configuration
// named and merges them in that order.
func matrixOf(t *testing.T, archive string, opts roots.RootOptions, configs ...load.Configuration) *mergedMatrix {
	t.Helper()

	dir := extract(t, archive)
	per := make([]Configured, 0, len(configs))
	x := &mergedMatrix{
		byID:  make(map[inventory.SymbolID]inventory.Symbol),
		byRef: make(map[string]inventory.SymbolID),
		ids:   make([]string, 0, len(configs)),
	}
	for _, c := range configs {
		per = append(per, configuredOf(t, dir, c, opts))
		x.ids = append(x.ids, c.ID)
	}

	merged, err := Merge(per, roots.TestClasses{})
	if err != nil {
		t.Fatalf("Merge(%s) = _, %v, want no error", archive, err)
	}
	x.merged = merged
	for _, s := range merged.Symbols {
		x.byID[s.ID] = s
		// A blank declaration carries its container's reference rather than one
		// of its own, so no reference names it.
		if !s.Blank {
			x.byRef[s.Ref] = s.ID
		}
	}
	return x
}

// configurations names the configurations one set holds, in matrix order.
func (x *mergedMatrix) configurations(set inventory.ConfigSet) string {
	found := make([]string, 0, len(x.ids))
	for _, at := range set.Indexes() {
		found = append(found, x.ids[at])
	}
	return strings.Join(found, " ")
}

// existsIn names the configurations one declaration of the merged inventory
// exists in.
func (x *mergedMatrix) existsIn(t *testing.T, ref string) string {
	t.Helper()
	id, held := x.byRef[ref]
	if !held {
		t.Fatalf("the merged inventory holds no symbol whose reference is %s", ref)
	}
	return x.configurations(x.byID[id].Configs)
}

func TestMergeNamesTheConfigurationsEachDeclarationExistsIn(t *testing.T) {
	t.Parallel()
	x := matrixOf(t, "matrix.txtar", roots.RootOptions{PublishedAPI: true}, linuxAmd64(), windowsAmd64())

	cases := map[string]string{
		"a declaration every configuration compiles":         "linux-amd64 windows-amd64",
		"a declaration the first configuration alone holds":  "linux-amd64",
		"a declaration the second configuration alone holds": "windows-amd64",
	}
	refs := map[string]string{
		"a declaration every configuration compiles":         matrixPackage + "usedOnWindowsOnly",
		"a declaration the first configuration alone holds":  matrixPackage + "render_linux.go:file",
		"a declaration the second configuration alone holds": matrixPackage + "windowsOnlyDeadCaller",
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			if got := x.existsIn(t, refs[name]); got != want {
				t.Errorf("Merge(matrix.txtar)[%s].Configs names %q, want %q", refs[name], got, want)
			}
		})
	}
}
