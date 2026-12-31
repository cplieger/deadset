package exempt

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// retained is what one class's detector recorded over a shared analysis.
func retained(t *testing.T, shared *sharedAnalysis, class vocab.Exemption) []Exemption {
	t.Helper()
	found, err := shared.detect(t, class)
	if err != nil {
		t.Fatalf("detector error: %v", err)
	}
	return found
}

// retainedRefs is the reference of every symbol one class's detector held back, once
// each, sorted.
func retainedRefs(t *testing.T, shared *sharedAnalysis, class vocab.Exemption) []string {
	t.Helper()
	symbols := shared.inventory(t)
	refs := make(map[inventory.SymbolID]string, len(symbols))
	for i := range symbols {
		refs[symbols[i].ID] = symbols[i].Ref
	}
	var got []string
	for _, e := range retained(t, shared, class) {
		ref, held := refs[e.ID]
		if !held {
			t.Errorf("exemption at %s names %s, which the inventory does not hold", e.Site, e.ID)
			continue
		}
		got = append(got, ref)
	}
	slices.Sort(got)
	return slices.Compact(got)
}

// evidenceSites is the file and line of each piece of evidence one class's detector
// holds a symbol back by, per the symbol's reference, sorted.
func evidenceSites(t *testing.T, shared *sharedAnalysis, class vocab.Exemption) map[string][]string {
	t.Helper()
	symbols := shared.inventory(t)
	refs := make(map[inventory.SymbolID]string, len(symbols))
	for i := range symbols {
		refs[symbols[i].ID] = symbols[i].Ref
	}
	sites := make(map[string][]string)
	for _, one := range retained(t, shared, class) {
		sites[refs[one.ID]] = append(sites[refs[one.ID]], fmt.Sprintf("%s:%d", filepath.Base(one.Site.Filename), one.Site.Line))
	}
	for ref := range sites {
		slices.Sort(sites[ref])
	}
	return sites
}

// membersOf keeps the references naming a member of one type.
func membersOf(refs []string, typeName string) []string {
	var got []string
	for _, ref := range refs {
		if strings.Contains(ref, "#"+typeName+".") {
			got = append(got, ref)
		}
	}
	return got
}

// qualify spells the references of one type's members in one fixture module.
func qualify(module, typeName string, members ...string) []string {
	want := make([]string, 0, len(members))
	for _, m := range members {
		want = append(want, "go://"+module+"#"+typeName+"."+m)
	}
	slices.Sort(want)
	return want
}

// flowRefs spells the references of one type's members in the flow fixture.
func flowRefs(typeName string, members ...string) []string {
	return qualify("example.com/flow", typeName, members...)
}

// What the class retains is per destination: the tagged and exported fields of the
// value for every one of them, and the exported methods only where the destination
// reaches a method. Reflection reads fields alone in a program that finds no method
// through it, and a structured-logging call resolves LogValue alone.
func TestEncodingReflectionRetainsWhatEachDestinationReads(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-firing.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)

	for _, test := range []struct {
		destination string
		typeName    string
		want        []string
	}{
		{
			destination: "encoding/json",
			typeName:    "JSONPayload",
			want:        flowRefs("JSONPayload", "Extra", "Name", "secret"),
		},
		{
			destination: "encoding/xml",
			typeName:    "XMLPayload",
			want:        flowRefs("XMLPayload", "Extra", "Name", "secret"),
		},
		{
			destination: "encoding/gob",
			typeName:    "GobPayload",
			want:        flowRefs("GobPayload", "Extra", "Name", "secret"),
		},
		{
			destination: "text/template",
			typeName:    "TextPayload",
			want:        flowRefs("TextPayload", "Describe", "Extra", "Name", "secret"),
		},
		{
			destination: "html/template",
			typeName:    "HTMLPayload",
			want:        flowRefs("HTMLPayload", "Describe", "Extra", "Name", "secret"),
		},
		{
			destination: "reflect",
			typeName:    "ReflectPayload",
			want:        flowRefs("ReflectPayload", "Extra", "Name", "secret"),
		},
		{
			destination: "the comparison of two values by reflection",
			typeName:    "ComparedPayload",
			want:        flowRefs("ComparedPayload", "Extra", "Name", "secret"),
		},
		{
			destination: "the scan target of one row",
			typeName:    "SQLPayload",
			want:        flowRefs("SQLPayload", "Extra", "Name", "secret"),
		},
		{
			destination: "the scan target of a row set",
			typeName:    "RowsPayload",
			want:        flowRefs("RowsPayload", "Extra", "Name", "secret"),
		},
		{
			destination: "a scan argument that is a value rather than a pointer",
			typeName:    "ValuePayload",
			want:        nil,
		},
		{
			destination: "a conversion to sort.Interface, which interface satisfaction answers",
			typeName:    "SortPayload",
			want:        nil,
		},
		{
			destination: "a structured-logging call",
			typeName:    "LogPayload",
			want:        flowRefs("LogPayload", "Extra", "LogValue", "Name", "secret"),
		},
		{
			destination: "a map of slices of pointers",
			typeName:    "Deep",
			want:        flowRefs("Deep", "Extra", "Inner", "Name", "secret"),
		},
		{
			destination: "the writer of a template execution",
			typeName:    "Sink",
			want:        flowRefs("Sink", "Buffer", "Extra", "Write"),
		},
		{
			destination: "the field of a type an encoder reaches",
			typeName:    "Inner",
			want:        flowRefs("Inner", "Label"),
		},
	} {
		t.Run(strings.ReplaceAll(test.destination, " ", "_"), func(t *testing.T) {
			got := membersOf(refs, test.typeName)
			if !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-firing.txtar) retained, for %s reaching %s,\ngot  %v\nwant %v",
					test.typeName, test.destination, got, test.want)
			}
		})
	}
}

// methodRefs spells the references of one type's members in the methods fixture.
func methodRefs(typeName string, members ...string) []string {
	return qualify("example.com/methods", typeName, members...)
}

// An encoder resolves a closed set of methods by name on a value it walks, so a
// destination of that family retains those methods. What it retains is the direction
// it is: an entry point that encodes reads fields and resolves no method that decodes,
// one that decodes fills fields through reflection and so retains none, one that names
// neither direction retains both, and a method of neither set is retained by nothing.
func TestEncodingReflectionRetainsTheMethodsAnEncoderResolvesByName(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-methods.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)

	for _, test := range []struct {
		destination string
		typeName    string
		want        []string
	}{
		{
			destination: "the JSON encoder",
			typeName:    "Marshalled",
			want:        methodRefs("Marshalled", "AppendText", "MarshalJSON", "MarshalJSONTo", "MarshalText"),
		},
		{
			destination: "the JSON decoder",
			typeName:    "Unmarshalled",
			want:        methodRefs("Unmarshalled", "UnmarshalJSON", "UnmarshalText"),
		},
		{
			destination: "the XML encoder",
			typeName:    "Element",
			want:        methodRefs("Element", "MarshalXML", "MarshalXMLAttr"),
		},
		{
			destination: "the gob encoder",
			typeName:    "Record",
			want:        methodRefs("Record", "GobEncode", "MarshalBinary"),
		},
		{
			destination: "a wrapper that forwards its erased parameter to the JSON encoder",
			typeName:    "Wrapped",
			want:        methodRefs("Wrapped", "MarshalJSON"),
		},
		{
			destination: "an entry point that names neither direction",
			typeName:    "Registered",
			want:        methodRefs("Registered", "GobDecode", "GobEncode", "Name"),
		},
	} {
		t.Run(strings.ReplaceAll(test.destination, " ", "_"), func(t *testing.T) {
			got := membersOf(refs, test.typeName)
			if !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-methods.txtar) retained, for %s reaching %s,\ngot  %v\nwant %v",
					test.typeName, test.destination, got, test.want)
			}
		})
	}
}

// A program that makes its JSON decoder refuse a document naming a member the type
// lacks retains, at a JSON decoding entry point, the fields an encoder reads, because
// deleting one then changes which documents decode. A decoder of another package is
// unaffected.
func TestEncodingReflectionRetainsTheFieldsARefusingJSONDecoderReads(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-unknown-members.txtar", Options{}), vocab.EncodingReflection)

	for typeName, want := range map[string][]string{
		"Strict": qualify("example.com/strict", "Strict", "Extra", "Name"),
		"Loose":  nil,
	} {
		if got := membersOf(refs, typeName); !slices.Equal(got, want) {
			t.Errorf("EncodingReflectionDetector(encoding-reflection-unknown-members.txtar) retained, for %s,\ngot  %v\nwant %v",
				typeName, got, want)
		}
	}
}

// A program that finds a method of a reflected value by name may call any exported
// method of a value it hands to reflection, so each such value keeps them.
func TestEncodingReflectionRetainsTheExportedMethodsWhereReflectionFindsMethods(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-method-finder.txtar", Options{}), vocab.EncodingReflection)

	want := qualify("example.com/finder", "Found", "Describe", "Extra", "Name")
	if got := membersOf(refs, "Found"); !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-method-finder.txtar) retained, for Found,\ngot  %v\nwant %v", got, want)
	}
}

// An outside package's import closure names an interface only where implementing it
// is decidable: a generic interface no instantiation names, and an interface whose
// type set is not its method set, a type term or comparable among them, only
// constrain a type parameter.
func TestDeclaredInterfacesKeepsTheInterfacesAValueCanSatisfy(t *testing.T) {
	t.Parallel()
	const source = `package p

type Plain interface{ M() }
type Generic[T any] interface{ M() T }
type Terms interface{ ~int; M() }
type Comparable interface{ comparable; M() }
type Empty interface{}
type Alias = Plain
type hidden interface{ N() }
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", source, 0)
	if err != nil {
		t.Fatalf("Setup: parse: %v", err)
	}
	pkg, err := new(types.Config).Check("example.com/p", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatalf("Setup: check: %v", err)
	}
	for _, tc := range []struct {
		want  []string
		every bool
	}{
		{every: false, want: []string{"interface{M()}"}},
		{every: true, want: []string{"interface{M()}", "interface{N()}"}},
	} {
		var got []string
		for _, iface := range declaredInterfaces(pkg, tc.every) {
			got = append(got, types.TypeString(iface, nil))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("declaredInterfaces(example.com/p, %t) = %v, want %v", tc.every, got, tc.want)
		}
	}
}

// reachRefs spells the references of one type's members in the reach fixture.
func reachRefs(typeName string, members ...string) []string {
	return qualify("example.com/reach", typeName, members...)
}

func TestEncodingReflectionReachesTheTypesTheMembersOfAnArgumentCarry(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-reach.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)

	for _, test := range []struct {
		reached  string
		typeName string
		want     []string
	}{
		{
			reached:  "the argument of the encoder",
			typeName: "Root",
			want:     reachRefs("Root", "Mid", "Opaque", "Printer"),
		},
		{
			reached:  "one struct level below the argument",
			typeName: "Middle",
			want:     reachRefs("Middle", "Count", "Leaf"),
		},
		{
			reached:  "two struct levels below the argument",
			typeName: "Leaf",
			want:     reachRefs("Leaf", "Extra", "Label"),
		},
		{
			reached:  "the value the program stores in a field typed as the empty interface",
			typeName: "Opaque",
			want:     reachRefs("Opaque", "Extra", "Label"),
		},
		{
			reached:  "the value the program stores in a field typed as an interface",
			typeName: "Printed",
			want:     reachRefs("Printed", "Extra", "Label"),
		},
		{
			reached:  "a value appended to a field holding interface elements",
			typeName: "Appended",
			want:     reachRefs("Appended", "Extra", "Label"),
		},
		{
			reached:  "a value stored at an index of a map field holding interface values",
			typeName: "Indexed",
			want:     reachRefs("Indexed", "Extra", "Label"),
		},
		{
			reached:  "an element of a slice literal stored in a field",
			typeName: "Listed",
			want:     reachRefs("Listed", "Extra", "Label"),
		},
		{
			reached:  "an argument a parameter stored in a field stands for, through a second function",
			typeName: "Relayed",
			want:     reachRefs("Relayed", "Extra", "Label"),
		},
		{
			reached:  "a value only a parameter no call passes would store",
			typeName: "Ignored",
			want:     nil,
		},
		{
			reached:  "an argument carrying an embedded field",
			typeName: "Wrapper",
			want:     reachRefs("Wrapper", "Count", "Embedded"),
		},
		{
			reached:  "the type embedded in an argument",
			typeName: "Embedded",
			want:     reachRefs("Embedded", "Extra", "Tag"),
		},
		{
			reached:  "a generic argument",
			typeName: "Box",
			want:     reachRefs("Box", "Count", "V"),
		},
		{
			reached:  "the type a generic argument is instantiated at",
			typeName: "Boxed",
			want:     reachRefs("Boxed", "Extra", "Label"),
		},
		{
			reached:  "a type that holds a value of itself",
			typeName: "Node",
			want:     reachRefs("Node", "Label", "Next"),
		},
	} {
		t.Run(strings.ReplaceAll(test.reached, " ", "_"), func(t *testing.T) {
			got := membersOf(refs, test.typeName)
			if !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-reach.txtar) retained, for %s reaching %s,\ngot  %v\nwant %v",
					test.typeName, test.reached, got, test.want)
			}
		})
	}
}

func TestEncodingReflectionReachesTheTypesStoredInAContainerArgument(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-container.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)
	containerRefs := func(typeName string, members ...string) []string {
		return qualify("example.com/container", typeName, members...)
	}

	for _, test := range []struct {
		reached  string
		typeName string
		want     []string
	}{
		{
			reached:  "a value a setter stores in a map field a renderer passes on",
			typeName: "Pagination",
			want:     containerRefs("Pagination", "HasNext", "LastOffset"),
		},
		{
			reached:  "a value of the map literal stored in that field",
			typeName: "Menu",
			want:     containerRefs("Menu", "Label", "Title"),
		},
		{
			reached:  "a value stored at an index of a local map",
			typeName: "Indexed",
			want:     containerRefs("Indexed", "Name", "Upper"),
		},
		{
			reached:  "an element of a slice literal written at the call",
			typeName: "Listed",
			want:     containerRefs("Listed", "Name", "Upper"),
		},
		{
			reached:  "a value stored in a map no destination receives",
			typeName: "Unrendered",
			want:     nil,
		},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			got := membersOf(refs, test.typeName)
			if !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-container.txtar) retained, for %s reaching %s,\ngot  %v\nwant %v",
					test.typeName, test.reached, got, test.want)
			}
		})
	}
}

func TestEncodingReflectionReachesTheTypesAnArgumentWritesOrConverts(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-argument-reach.txtar", Options{}), vocab.EncodingReflection)
	reachRefs := func(typeName string, members ...string) []string {
		return qualify("example.com/reach", typeName, members...)
	}

	for _, test := range []struct {
		reached  string
		typeName string
		want     []string
	}{
		{reached: "a type converted to the argument's defined interface", typeName: "square", want: reachRefs("square", "Side")},
		{reached: "a type converted to any alone", typeName: "circle"},
		{reached: "the literal behind the address operator", typeName: "wrapper", want: reachRefs("wrapper", "V")},
		{reached: "a value a nested literal writes into an interface position", typeName: "inner", want: reachRefs("inner", "Depth")},
		{reached: "a type the function whose call is the argument returns as an error", typeName: "failure", want: reachRefs("failure", "Code")},
		{reached: "a decoded struct whose written pointer field the decoder reads", typeName: "target", want: reachRefs("target", "Out")},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-argument-reach.txtar) retained, for %s (%s),\ngot  %v\nwant %v",
					test.typeName, test.reached, got, test.want)
			}
		})
	}
}

func TestEncodingReflectionRetainsNothingWhereNoTypeReachesADestination(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-quiet.txtar", Options{})
	if got := retainedRefs(t, shared, vocab.EncodingReflection); len(got) > 0 {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-quiet.txtar) retained %v, want nothing", got)
	}
}

func TestEncodingReflectionNamesTheClassTheDestinationAndTheSite(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-firing.txtar", Options{})
	symbols := shared.inventory(t)
	refs := make(map[inventory.SymbolID]string, len(symbols))
	for i := range symbols {
		refs[symbols[i].ID] = symbols[i].Ref
	}

	type record struct{ ref, class, site, detail string }
	var got []record
	for _, e := range retained(t, shared, vocab.EncodingReflection) {
		if !strings.HasPrefix(refs[e.ID], "go://example.com/flow#JSONPayload.") &&
			!strings.HasPrefix(refs[e.ID], "go://example.com/flow#LogPayload.") {
			continue
		}
		got = append(got, record{ref: refs[e.ID], class: e.Class, site: e.Site.String(), detail: e.Detail})
	}

	want := []record{
		{"go://example.com/flow#JSONPayload.Name", "encoding-reflection", "json.go:18:70", "passed to encoding/json.Marshal"},
		{"go://example.com/flow#JSONPayload.Extra", "encoding-reflection", "json.go:18:70", "passed to encoding/json.Marshal"},
		{"go://example.com/flow#JSONPayload.secret", "encoding-reflection", "json.go:18:70", "passed to encoding/json.Marshal"},
		{"go://example.com/flow#LogPayload.LogValue", "encoding-reflection", "logging.go:21:68", "passed to log/slog.Info"},
		{"go://example.com/flow#LogPayload.Name", "encoding-reflection", "logging.go:21:68", "passed to log/slog.Info"},
		{"go://example.com/flow#LogPayload.Extra", "encoding-reflection", "logging.go:21:68", "passed to log/slog.Info"},
		{"go://example.com/flow#LogPayload.secret", "encoding-reflection", "logging.go:21:68", "passed to log/slog.Info"},
	}
	slices.SortFunc(got, func(a, b record) int { return strings.Compare(a.ref+a.site, b.ref+b.site) })
	slices.SortFunc(want, func(a, b record) int { return strings.Compare(a.ref+a.site, b.ref+b.site) })
	if !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-firing.txtar) recorded, for the two types,\ngot  %+v\nwant %+v", got, want)
	}
}

// opaqueRefs spells the references of one type's members in the opaque fixture.
func opaqueRefs(typeName string, members ...string) []string {
	return qualify("example.com/opaque", typeName, members...)
}

// A value that crosses out of the analysed program through a parameter typed as the
// empty interface keeps its fields and the methods the callee's package can name: the
// methods by which it satisfies an interface of that package's import closure, and
// every exported method where that closure holds a template engine. A function of the
// target that hands such a parameter on is a destination of its own, to a fixpoint. A
// parameter typed as the value's own type is not one at all, and neither is one typed
// as an interface that declares a method, which interface-satisfaction answers.
func TestEncodingReflectionRetainsWhatCrossesOutOfTheProgram(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-opaque.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)

	for _, test := range []struct {
		crossing string
		typeName string
		want     []string
	}{
		{
			crossing: "a parameter typed as an interface that declares a method",
			typeName: "Copied",
			want:     nil,
		},
		{
			crossing: "a method of a package the load did not read",
			typeName: "Crossing",
			want:     opaqueRefs("Crossing", "Extra", "Inner", "Name", "secret"),
		},
		{
			crossing: "a type the crossing value's fields reach",
			typeName: "Nested",
			want:     opaqueRefs("Nested", "Label", "hidden"),
		},
		{
			crossing: "a function of the target that hands its own erased parameter to such a method",
			typeName: "Wrapped",
			want:     opaqueRefs("Wrapped", "Extra", "Name", "secret"),
		},
		{
			crossing: "the same method as a pointer",
			typeName: "Pointed",
			want:     opaqueRefs("Pointed", "Extra", "Name", "secret"),
		},
		{
			crossing: "a type parameter of a function of a package the load did not read",
			typeName: "Sought",
			want:     nil,
		},
		{
			crossing: "a function of the target that hands its parameter to such a function",
			typeName: "Chained",
			want:     opaqueRefs("Chained", "Extra", "Name", "secret"),
		},
		{
			crossing: "a function of the target that hands its parameter to an encoder",
			typeName: "Encoded",
			want:     opaqueRefs("Encoded", "Extra", "Name", "secret"),
		},
		{
			crossing: "a method of a package declaring an interface the value satisfies",
			typeName: "Locked",
			want:     opaqueRefs("Locked", "Lock", "Name", "Unlock"),
		},
		{
			crossing: "a function of a package whose import closure holds a template engine",
			typeName: "Served",
			want:     opaqueRefs("Served", "Hello", "Name", "Other"),
		},
		{
			crossing: "a function of the target typed as the value's own type",
			typeName: "Concrete",
			want:     nil,
		},
		{
			crossing: "the formatting package, whose destinations another class names",
			typeName: "Printed",
			want:     nil,
		},
	} {
		t.Run(strings.ReplaceAll(test.crossing, " ", "_"), func(t *testing.T) {
			got := membersOf(refs, test.typeName)
			if !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-opaque.txtar) retained, for %s crossing into %s,\ngot  %v\nwant %v",
					test.typeName, test.crossing, got, test.want)
			}
		})
	}
}

// keysRefs spells the references of one type's members in the keys fixture.
func keysRefs(typeName string, members ...string) []string {
	return qualify("example.com/keys", typeName, members...)
}

// An encoder skips a field whose tag names the key -, and encodes one whose tag names
// "-," under the name -. An XML decoder reads the XMLName field to match the element
// and only writes the others. A struct crosses out of the program inside a slice, an
// array or a map the way it crosses alone.
func TestEncodingReflectionRetainsWhatAnEncoderReadsByKey(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-keys.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)

	for _, test := range []struct {
		desc     string
		typeName string
		want     []string
	}{
		{desc: "a field tagged with the key - is skipped", typeName: "Record", want: keysRefs("Record", "Dash", "ID")},
		{desc: "a decoded XMLName field is read", typeName: "Feed", want: keysRefs("Feed", "XMLName")},
		{desc: "the element of a slice crosses", typeName: "Listed", want: keysRefs("Listed", "Name")},
		{desc: "the value of a map crosses", typeName: "Mapped", want: keysRefs("Mapped", "ID")},
		{desc: "a slice that crosses nothing", typeName: "Kept", want: nil},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-keys.txtar) retained, for %s (%s),\ngot  %v\nwant %v",
					test.typeName, test.desc, got, test.want)
			}
		})
	}
}

// anonymousRefs spells the references of one type's members in the anonymous fixture.
func anonymousRefs(typeName string, members ...string) []string {
	return qualify("example.com/anonymous", typeName, members...)
}

// An encoder walks the fields of a struct type with no name as it walks a defined
// struct's, at the value handed to it and in a field of a type it reaches.
func TestEncodingReflectionWalksTheFieldsOfAStructTypeWithNoName(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-anonymous.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)

	for _, test := range []struct {
		desc     string
		typeName string
		want     []string
	}{
		{desc: "a field of the value decoded into", typeName: "Keys", want: anonymousRefs("Keys", "UnmarshalJSON")},
		{desc: "a field of a field of the value encoded", typeName: "Stamp", want: anonymousRefs("Stamp", "MarshalText")},
		{desc: "a field of a defined type's field", typeName: "Mark", want: anonymousRefs("Mark", "MarshalText")},
		{desc: "the fields of a defined type's field, and none of a skipped one", typeName: "Envelope", want: anonymousRefs("Envelope", "Inner", "Inner.Count", "Inner.Mark")},
		{desc: "a value no destination reaches", typeName: "Unused", want: nil},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-anonymous.txtar) retained, for %s (%s),\ngot  %v\nwant %v",
					test.typeName, test.desc, got, test.want)
			}
		})
	}
}

// A dependency's function is read under the build context the run loads with, its
// tags and cgo disabled, so the body a constraint selects decides whether the
// function only decodes.
func TestEncodingReflectionReadsADependencyUnderTheConfigurationsTags(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		desc string
		tags []string
		want []string
	}{
		{desc: "the body that also prints", want: qualify("example.com/tagged", "Settings", "String", "Theme")},
		{desc: "the body that only decodes", tags: []string{"wrapped"}},
	} {
		t.Run(test.desc, func(t *testing.T) {
			t.Parallel()
			in := inputOf(t, "encoding-reflection-tagged.txtar", Options{}, test.tags...)
			found, err := EncodingReflectionDetector(in)
			if err != nil {
				t.Fatalf("EncodingReflectionDetector(encoding-reflection-tagged.txtar, tags %v): %v", test.tags, err)
			}
			refs := make(map[inventory.SymbolID]string, len(in.Symbols))
			for i := range in.Symbols {
				refs[in.Symbols[i].ID] = in.Symbols[i].Ref
			}
			var got []string
			for _, e := range found {
				got = append(got, refs[e.ID])
			}
			slices.Sort(got)
			if got = slices.Compact(got); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-tagged.txtar, tags %v) retained\ngot  %v\nwant %v",
					test.tags, got, test.want)
			}
		})
	}
}

// outsideRefs spells the references of one type's members in the outside fixture.
func outsideRefs(typeName string, members ...string) []string {
	return qualify("example.com/outside", typeName, members...)
}

// A value crossing into a dependency keeps the methods by which it satisfies an
// exported interface of the callee's package or of a package that imports it, and not
// one of an unexported interface. A value returned through a method of an interface
// the dependency declares crosses the same way. A value only decoded into is written,
// so it keeps nothing; one the callee also hands to a destination keeps what that
// destination reads. A function that never uses its parameter, or has no body, is no
// decoder, so a value handed to it crosses.
func TestEncodingReflectionRetainsWhatADependencyCanName(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-outside.txtar", Options{})
	refs := retainedRefs(t, shared, vocab.EncodingReflection)

	for _, test := range []struct {
		desc     string
		typeName string
		want     []string
	}{
		{desc: "registered with a function taking the empty interface", typeName: "Record", want: outsideRefs("Record", "Describe", "Label", "Name", "Weight")},
		{desc: "returned through a method of the dependency's interface", typeName: "Service", want: outsideRefs("Service", "Addr", "Label", "Name")},
		{desc: "decoded through a method that only decodes", typeName: "Settings", want: nil},
		{desc: "decoded through a method that also prints", typeName: "Profile", want: outsideRefs("Profile", "Email", "String")},
		{desc: "handed to a function that never uses its parameter", typeName: "Ignored", want: outsideRefs("Ignored", "Label", "Note")},
		{desc: "handed to a function with no body", typeName: "Discarded", want: outsideRefs("Discarded", "Label", "Note")},
		{desc: "handed to a function that only stores it", typeName: "Kept", want: outsideRefs("Kept", "Label", "Note")},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-outside.txtar) retained, for %s (%s),\ngot  %v\nwant %v",
					test.typeName, test.desc, got, test.want)
			}
		})
	}
}

// A standard container stores a value and hands it back to the program unchanged,
// so the value keeps no field and only the methods by which it satisfies an
// interface of the container's own package, whether the program stores it directly
// or through a function of its own.
func TestEncodingReflectionRetainsWhatAStandardContainerReads(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-standard-containers.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		desc     string
		typeName string
		want     []string
	}{
		{desc: "stored in a sync.Map", typeName: "entry", want: qualify("example.com/stored", "entry", "Lock", "Unlock")},
		{desc: "the type of a field of a stored value", typeName: "guard", want: nil},
		{desc: "stored in an atomic.Value", typeName: "role", want: nil},
		{desc: "the value of a context", typeName: "tracer", want: qualify("example.com/stored", "tracer", "String")},
		{desc: "stored through a function of the program", typeName: "boxed", want: qualify("example.com/stored", "boxed", "Lock", "Unlock")},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-standard-containers.txtar) retained, for %s (%s),\ngot  %v\nwant %v",
					test.typeName, test.desc, got, test.want)
			}
		})
	}
}

// The detail names the callee the value was handed to, which is the immediate one:
// a wrapper's caller reads the wrapper's name at its own call, the way the
// format-verb class names the print wrapper it found.
func TestEncodingReflectionNamesTheCalleeAValueCrossedInto(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-opaque.txtar", Options{})
	symbols := shared.inventory(t)
	refs := make(map[inventory.SymbolID]string, len(symbols))
	for i := range symbols {
		refs[symbols[i].ID] = symbols[i].Ref
	}

	got := make(map[string]string)
	for _, e := range retained(t, shared, vocab.EncodingReflection) {
		if ref, held := refs[e.ID]; held {
			got[ref] = e.Detail
		}
	}
	for ref, want := range map[string]string{
		"go://example.com/opaque#Crossing.Name": "passed to (*sync.Pool).Put",
		"go://example.com/opaque#Nested.Label":  "passed to (*sync.Pool).Put",
		"go://example.com/opaque#Wrapped.Name":  "passed to example.com/opaque.respond",
		"go://example.com/opaque#Chained.Name":  "passed to example.com/opaque.relay",
		"go://example.com/opaque#Encoded.Name":  "passed to example.com/opaque.keep",
	} {
		if got[ref] != want {
			t.Errorf("EncodingReflectionDetector(encoding-reflection-opaque.txtar) records %s with detail %q, want %q",
				ref, got[ref], want)
		}
	}
}

// A value the formatting package formats is recorded once, by the class whose
// destination table names that package. The two classes would otherwise spell one
// fact two ways, and two spellings of a detail are two records.
func TestFormatVerbContractAloneRecordsAnOperandOfTheFormattingPackage(t *testing.T) {
	t.Parallel()
	shared := analysisOf(t, "encoding-reflection-opaque.txtar", Options{})

	formatted := membersOf(retainedRefs(t, shared, vocab.FormatVerbContract), "Printed")
	if want := opaqueRefs("Printed", "String"); !slices.Equal(formatted, want) {
		t.Errorf("FormatVerbContractDetector(encoding-reflection-opaque.txtar) retained %v for Printed, want %v",
			formatted, want)
	}
	if encoded := membersOf(retainedRefs(t, shared, vocab.EncodingReflection), "Printed"); len(encoded) > 0 {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-opaque.txtar) retained %v for Printed, want nothing: the formatting package is a destination the format-verb class names",
			encoded)
	}
}

// The mechanism text of the class, as the Contract states it for this language. The
// class implements this text; a pin bump that moves it must be read against the
// destination table before this literal moves with it.
const encodingReflectionMechanismSHA256 = "1557afea35d79c81f3ee6e8d600761fcf96f233f833dc09a7ec1250b6ab334ad"

func TestEncodingReflectionImplementsTheContractsMechanismText(t *testing.T) {
	t.Parallel()
	body, err := contract.FS.ReadFile("contract/exemptions.json")
	if err != nil {
		t.Fatalf("Setup: read contract/exemptions.json from the contract: %v", err)
	}
	var document struct {
		Exemptions []struct {
			Class     string            `json:"class"`
			Mechanism map[string]string `json:"mechanism"`
		} `json:"exemptions"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("Setup: decode contract/exemptions.json: %v", err)
	}
	stated := ""
	for _, one := range document.Exemptions {
		if one.Class == string(vocab.EncodingReflection) {
			stated = one.Mechanism["go"]
		}
	}
	if stated == "" {
		t.Fatalf("Setup: contract/exemptions.json states no Go mechanism for %s, so this test pins nothing",
			vocab.EncodingReflection)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(stated)))
	if sum != encodingReflectionMechanismSHA256 {
		t.Errorf("the Contract's mechanism text moved; re-read it against encoding_reflection.go's destination table before updating this literal.\nsha256 %s, want %s\ntext:\n%s",
			sum, encodingReflectionMechanismSHA256, stated)
	}
}

// A type passed as a type argument to a generic of a package outside the program
// whose own imports name a decoder keeps its decoding methods, through the program's
// own generics, a generic method and a generic type, and the methods by which it
// satisfies an interface of that package's import closure, which the generic can
// read through reflect; a generic of a package naming no decoder keeps nothing, nor
// does a type with the same method that no such generic receives. A generic function of a destination package keeps what
// that destination reads of its type argument, and a value of a type parameter's
// type reaching a destination is a value of each type argument the program gives it.
func TestEncodingReflectionReadsTheTypeArgumentsADestinationReaches(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-type-arguments.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		typeName string
		want     []string
	}{
		{typeName: "flexA", want: qualify("example.com/typeargs", "flexA", "UnmarshalJSON")},
		{typeName: "flexB", want: qualify("example.com/typeargs", "flexB", "UnmarshalJSON")},
		{typeName: "flexC", want: qualify("example.com/typeargs", "flexC", "UnmarshalJSON")},
		{typeName: "flexD", want: nil},
		{typeName: "other", want: nil},
		{typeName: "flexE", want: qualify("example.com/typeargs", "flexE", "UnmarshalJSON")},
		{typeName: "flexF", want: nil},
		{typeName: "flexG", want: qualify("example.com/typeargs", "flexG", "UnmarshalJSON")},
		{typeName: "flexH", want: qualify("example.com/typeargs", "flexH", "UnmarshalJSON")},
		{typeName: "shadow", want: qualify("example.com/typeargs", "shadow", "Tagged")},
		{typeName: "id", want: qualify("example.com/typeargs", "id", "Range")},
		{typeName: "bound", want: nil},
		{typeName: "days", want: qualify("example.com/typeargs", "days", "Range")},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-type-arguments.txtar) retained, for %s,\ngot  %v\nwant %v",
					test.typeName, got, test.want)
			}
		})
	}
}

// A value reaches an encoder through an empty-interface parameter of the program's
// own function whatever its type, an embedded struct's field is read whether or not
// the embedded type is exported, and a value a function of the program returns as an
// interface reaches the encoder its caller hands the result to. A value returned the
// same way and never encoded keeps nothing.
func TestEncodingReflectionFollowsAValueThroughTheProgramsOwnInterfaces(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-flows.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		typeName string
		want     []string
	}{
		{typeName: "raw", want: qualify("example.com/flows", "raw", "MarshalJSON")},
		{typeName: "outer", want: qualify("example.com/flows", "outer", "inner")},
		{typeName: "inner", want: qualify("example.com/flows", "inner", "X")},
		{typeName: "ack", want: qualify("example.com/flows", "ack", "ID")},
		{typeName: "unsent", want: nil},
		{typeName: "closed", want: nil},
		{typeName: "replied", want: qualify("example.com/flows", "replied", "OK")},
		{typeName: "relayed", want: qualify("example.com/flows", "relayed", "ID")},
		{typeName: "made", want: qualify("example.com/flows", "made", "ID")},
		{typeName: "expressed", want: qualify("example.com/flows", "expressed", "ID")},
		{typeName: "direct", want: nil},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-flows.txtar) retained, for %s,\ngot  %v\nwant %v",
					test.typeName, got, test.want)
			}
		})
	}
}

// anyFlowRefs spells the references of one type's members in the any-flow fixture.
func anyFlowRefs(typeName string, members ...string) []string {
	return qualify("example.com/flow", typeName, members...)
}

// A value stored in a container of interface values reaches what reads the container:
// a map literal a function returns as any, a map literal assigned to an any field, and
// a map held by a variable and handed to an outside function. A call through an
// interface method returns what the program's implementation of it returns.
func TestEncodingReflectionFollowsContainersAndInterfaceMethodResults(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-any-flow.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		how      string
		typeName string
		want     []string
	}{
		{how: "a map literal a function returns as any", typeName: "Kernel", want: anyFlowRefs("Kernel", "OS")},
		{how: "a map literal assigned to an any field", typeName: "Node", want: anyFlowRefs("Node", "Label")},
		{how: "an interface method's implementation", typeName: "Deployment", want: anyFlowRefs("Deployment", "Replicas")},
		{how: "a call of two results an implementation returns", typeName: "Pod", want: anyFlowRefs("Pod", "Phase")},
		{how: "a map variable handed to an outside function", typeName: "Body", want: anyFlowRefs("Body", "Text")},
	} {
		t.Run(strings.ReplaceAll(test.how, " ", "_"), func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-any-flow.txtar) retained, for %s reaching the encoder through %s,\ngot  %v\nwant %v",
					test.typeName, test.how, got, test.want)
			}
		})
	}
}

// A value stored in an interface-typed field of a struct the program encodes reaches
// the encoder whatever expression stores it, and one stored in a struct nothing
// encodes reaches none.
func TestEncodingReflectionFollowsAValueIntoAnInterfaceTypedField(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-interface-field-flow.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		how      string
		typeName string
		want     []string
	}{
		{how: "a conversion to any", typeName: "Converted", want: anyFlowRefs("Converted", "A")},
		{how: "a call of two results", typeName: "Paired", want: anyFlowRefs("Paired", "B")},
		{how: "a map index a call of two results assigns", typeName: "Indexed", want: anyFlowRefs("Indexed", "C")},
		{how: "a slice a call returns", typeName: "Listed", want: anyFlowRefs("Listed", "D")},
		{how: "a variable", typeName: "Held", want: anyFlowRefs("Held", "E")},
		{how: "a struct nothing encodes", typeName: "Unsent"},
		{how: "a conversion to a type parameter, as itself", typeName: "Raw"},
		{how: "a conversion to a type parameter, as its argument", typeName: "Retyped", want: anyFlowRefs("Retyped", "G")},
	} {
		t.Run(strings.ReplaceAll(test.how, " ", "_"), func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-interface-field-flow.txtar) retained, for %s stored through %s,\ngot  %v\nwant %v",
					test.typeName, test.how, got, test.want)
			}
		})
	}
}

// A value a method takes as any and forwards to a generic function of the program,
// whose type parameter is then any, reaches the interface-typed field the generic
// stores the parameter in, as the generic's own type argument does. One forwarded the
// same way into a struct nothing encodes reaches no encoder.
func TestEncodingReflectionFollowsAValueForwardedThroughATypeParameter(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-type-parameter-forward.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		how      string
		typeName string
		want     []string
	}{
		{how: "an any parameter forwarded to a type parameter", typeName: "Forwarded", want: anyFlowRefs("Forwarded", "A")},
		{how: "the type argument itself", typeName: "Direct", want: anyFlowRefs("Direct", "B")},
		{how: "a struct nothing encodes", typeName: "Unsent"},
	} {
		t.Run(strings.ReplaceAll(test.how, " ", "_"), func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-type-parameter-forward.txtar) retained, for %s stored through %s,\ngot  %v\nwant %v",
					test.typeName, test.how, got, test.want)
			}
		})
	}
}

// A value of type-parameter type a generic hands to reflection, whose first field it
// then asserts to an interface, reaches every type the program defines: the
// arguments its callers pass for the parameter include ones no store records, such
// as an index of a map of any or the parameter of an inline function literal.
func TestEncodingReflectionReachesEveryTypeFromATypeParameterValueReflectionHolds(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-type-parameter-reflect.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		how      string
		typeName string
	}{
		{how: "a direct call", typeName: "inDirect"},
		{how: "an instantiation taken as a value", typeName: "inValued"},
		{how: "an index of a map of any", typeName: "inIndexed"},
		{how: "the any parameter of an inline function literal", typeName: "inClosured"},
	} {
		t.Run(strings.ReplaceAll(test.how, " ", "_"), func(t *testing.T) {
			want := anyFlowRefs(test.typeName, "Name")
			if got := membersOf(refs, test.typeName); !slices.Equal(got, want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-type-parameter-reflect.txtar) retained, for %s held by the first field of a value passed through %s,\ngot  %v\nwant %v",
					test.typeName, test.how, got, want)
			}
		})
	}
}

// A reflect.Type or reflect.Value of a program type that a value handed to a package
// outside the program can hold keeps, on that type and every type reachable from
// it, the methods by which each satisfies an interface that package declares,
// wherever the program holds the handle on the way. A method no such interface names
// keeps nothing, and neither does a type whose handle no such value can hold.
func TestEncodingReflectionKeepsWhatAReflectHandleAnOutsidePackageHoldsReaches(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-held-reflect-type.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		how      string
		typeName string
		kept     bool
	}{
		{how: "a map literal's value through a package variable", typeName: "mapValue", kept: true},
		{how: "a map literal's key", typeName: "mapKey", kept: true},
		{how: "a slice element", typeName: "sliceElement", kept: true},
		{how: "an array element", typeName: "arrayElement", kept: true},
		{how: "a struct field two literals and a pointer deep", typeName: "deepField", kept: true},
		{how: "a variadic argument", typeName: "variadic", kept: true},
		{how: "a return value", typeName: "returned", kept: true},
		{how: "a generic container's element", typeName: "generic", kept: true},
		{how: "a struct field written at the call", typeName: "directField", kept: true},
		{how: "reflect.TypeOf in a map literal's value", typeName: "typeOf", kept: true},
		{how: "a reflect.Value argument", typeName: "valueOf", kept: true},
		{how: "the receiver of a method", typeName: "receiver", kept: true},
		{how: "the result of a method answering an interface", typeName: "answered", kept: true},
		{how: "a variadic parameter forwarded", typeName: "forwarded", kept: true},
		{how: "a range variable", typeName: "ranged", kept: true},
		{how: "the result of a function value", typeName: "lazy", kept: true},
		{how: "a map no outside package is handed", typeName: "stayed"},
		{how: "a handle only named", typeName: "named"},
	} {
		t.Run(strings.ReplaceAll(test.how, " ", "_"), func(t *testing.T) {
			var want, wantField []string
			if test.kept {
				want = qualify("example.com/held", test.typeName, "Count")
				wantField = qualify("example.com/held", test.typeName+"Tally", "Range")
			}
			if got := membersOf(refs, test.typeName); !slices.Equal(got, want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-held-reflect-type.txtar) retained, for %s held as %s,\ngot  %v\nwant %v",
					test.typeName, test.how, got, want)
			}
			if got := membersOf(refs, test.typeName+"Tally"); !slices.Equal(got, wantField) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-held-reflect-type.txtar) retained, for the field type of %s held as %s,\ngot  %v\nwant %v",
					test.typeName, test.how, got, wantField)
			}
		})
	}
}

// A reflect handle handed to a package outside the program that the analysis cannot
// follow back to where it was made, received from a channel or returned by a function
// outside the program, may be any handle the program makes, so every type one
// describes keeps the methods satisfying that package's interfaces. A type no handle
// describes keeps nothing.
func TestEncodingReflectionKeepsEveryDescribedTypeWhereAHandedHandleIsNotFollowed(t *testing.T) {
	t.Parallel()
	for _, fixture := range []struct{ archive, module string }{
		{archive: "encoding-reflection-untracked-reflect-handle.txtar", module: "example.com/untracked"},
		{archive: "encoding-reflection-looked-up-reflect-handle.txtar", module: "example.com/looked"},
	} {
		refs := retainedRefs(t, analysisOf(t, fixture.archive, Options{}), vocab.EncodingReflection)
		for _, test := range []struct {
			typeName string
			kept     bool
		}{
			{typeName: "sent", kept: true},
			{typeName: "named", kept: true},
			{typeName: "plain"},
		} {
			t.Run(strings.TrimSuffix(fixture.archive, ".txtar")+"_"+test.typeName, func(t *testing.T) {
				var want, wantField []string
				if test.kept {
					want = qualify(fixture.module, test.typeName, "Count")
					wantField = qualify(fixture.module, test.typeName+"Tally", "Range")
				}
				if got := membersOf(refs, test.typeName); !slices.Equal(got, want) {
					t.Errorf("EncodingReflectionDetector(%s) retained, for %s,\ngot  %v\nwant %v", fixture.archive, test.typeName, got, want)
				}
				if got := membersOf(refs, test.typeName+"Tally"); !slices.Equal(got, wantField) {
					t.Errorf("EncodingReflectionDetector(%s) retained, for the field type of %s,\ngot  %v\nwant %v",
						fixture.archive, test.typeName, got, wantField)
				}
			})
		}
	}
}

// A function outside the program whose name says it fills its argument, and whose own
// body hands it to no reader of fields, retains no field of the value: the fields it
// fills are the class's filled fields, reported at possible. One that also prints its
// argument reads every field the program writes, and fills the others.
func TestEncodingReflectionFillsTheFieldsADecodingCalleeOutsideReceives(t *testing.T) {
	t.Parallel()
	in := inputOf(t, "encoding-reflection-any-flow.txtar", Options{})
	computed, err := Compute(in, map[vocab.Exemption]Detector{vocab.EncodingReflection: EncodingReflectionDetector})
	if err != nil {
		t.Fatalf("Compute(encoding-reflection-any-flow.txtar, encoding reflection) error: %v", err)
	}
	refOf := make(map[inventory.SymbolID]string, len(in.Symbols))
	for i := range in.Symbols {
		refOf[in.Symbols[i].ID] = in.Symbols[i].Ref
	}
	var kept, filled []string
	for _, e := range computed.Held {
		kept = append(kept, refOf[e.ID])
	}
	for _, e := range computed.Filled {
		filled = append(filled, refOf[e.ID]+" "+e.Detail)
	}
	slices.Sort(kept)
	kept = slices.Compact(kept)

	if got := membersOf(kept, "Request"); len(got) != 0 {
		t.Errorf("EncodingReflectionDetector retained %v of Request, which only a filling callee receives; want none", got)
	}
	if got, want := membersOf(kept, "Shown"), anyFlowRefs("Shown", "Count"); !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector retained %v of Shown, which a callee that also prints receives; want %v", got, want)
	}
	if got := membersOf(kept, "Relayed"); len(got) != 0 {
		t.Errorf("EncodingReflectionDetector retained %v of Relayed, which a function forwarding to a filling callee receives; want none", got)
	}
	want := []string{
		"go://example.com/flow#Relayed.Code passed to example.com/flow.bindInto",
		"go://example.com/flow#Request.Extra decoded by (*example.com/plugin.Context).BindJSON",
		"go://example.com/flow#Request.Name decoded by (*example.com/plugin.Context).BindJSON",
		"go://example.com/flow#Shown.Note passed to (*example.com/plugin.Context).DecodeAndPrint",
	}
	slices.Sort(filled)
	if !slices.Equal(filled, want) {
		t.Errorf("Compute(encoding-reflection-any-flow.txtar).Filled = %q, want %q", filled, want)
	}
}

// selfEncodingRefs spells the references of one type's members in the self-encoding
// fixture.
func selfEncodingRefs(typeName string, members ...string) []string {
	return qualify("example.com/selfenc", typeName, members...)
}

// An encoder calls the encoding method of a type that has one instead of walking its
// fields, so it reads none of them and walks no further: a pointer-receiver method
// counts only where every value the walk meets is addressable, and a promoted method
// counts on the type that embeds it, which then reads the embedded field the method
// comes through.
func TestEncodingReflectionReadsNoFieldOfATypeThatEncodesItself(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-self-encoding.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		how      string
		typeName string
		want     []string
	}{
		{how: "encoded through a pointer", typeName: "Pointed", want: selfEncodingRefs("Pointed", "MarshalJSON")},
		{how: "reached only through a type that encodes itself", typeName: "Unit", want: nil},
		{how: "encoded as a value with a pointer-receiver method", typeName: "Copied", want: selfEncodingRefs("Copied", "MarshalJSON", "Shown")},
		{how: "a map value with a value-receiver method", typeName: "Valued", want: selfEncodingRefs("Valued", "MarshalJSON")},
		{how: "promoting an embedded type's method", typeName: "Outer", want: selfEncodingRefs("Outer", "Self")},
	} {
		t.Run(strings.ReplaceAll(test.how, " ", "_"), func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-self-encoding.txtar) retained, for %s %s,\ngot  %v\nwant %v",
					test.typeName, test.how, got, test.want)
			}
		})
	}
}

// An assertion to an interface of a struct field's value that reflection reads
// converts every exported field type of the struct that implements the interface, so
// it retains the methods by which each does; an unexported field cannot be read so,
// and a value reflection holds that is no field is no field walk.
func TestEncodingReflectionRetainsWhatAFieldWalkAssertsEachFieldTo(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-field-walk.txtar", Options{}), vocab.EncodingReflection)

	want := []string{"go://example.com/walk#discord.Validate", "go://example.com/walk#plain.Validate", "go://example.com/walk#slack.Validate"}
	var got []string
	for _, ref := range refs {
		if strings.Contains(ref, ".Validate") || strings.Contains(ref, ".Unused") {
			got = append(got, ref)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-field-walk.txtar) retained methods %v, want %v", got, want)
	}
}

// An assertion the checker records no type for, in a package with type errors, is
// passed over by the field walk rather than failing the analysis.
func TestEncodingReflectionFieldWalkPassesOverAnAssertionWithNoType(t *testing.T) {
	t.Parallel()
	if _, err := analysisOf(t, "encoding-reflection-field-walk-undefined.txtar", Options{}).detect(t, vocab.EncodingReflection); err != nil {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-field-walk-undefined.txtar) = %v, want no error", err)
	}
}

func TestEncodingReflectionRetainsOnlyTheFieldsEveryTemplateTheProgramReadsNames(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-template-inventory.txtar", Options{}), vocab.EncodingReflection)

	var got []string
	for _, ref := range refs {
		if strings.Contains(ref, "#Page.") || strings.Contains(ref, "#Nav.") || strings.Contains(ref, "#Report.") ||
			strings.Contains(ref, "#Widget.") || strings.Contains(ref, "#Card.") {
			got = append(got, ref)
		}
	}
	want := []string{
		"go://example.com/site#Nav.Label",
		"go://example.com/site#Page.Nav",
		"go://example.com/site#Page.Title",
		"go://example.com/site/handed#Card.Back",
		"go://example.com/site/handed#Card.Front",
		"go://example.com/site/report#Report.Count",
		"go://example.com/site/report#Report.Total",
		"go://example.com/site/script#Widget.ID",
		"go://example.com/site/script#Widget.Label",
	}
	if !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-template-inventory.txtar) retained fields %v, want %v", got, want)
	}
}

func TestEncodingReflectionFollowsAValueReadBackFromAnInterfaceField(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-field-read.txtar", Options{}), vocab.EncodingReflection)

	var got []string
	for _, ref := range refs {
		if strings.Contains(ref, ".Name") || strings.Contains(ref, ".Label") || strings.Contains(ref, ".Note") {
			got = append(got, ref)
		}
	}
	want := []string{"go://example.com/fields#Stored.Name", "go://example.com/fields#Tabled.Label"}
	if !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-field-read.txtar) retained %v, want %v", got, want)
	}
}

// A template set the analysis reads whole retains the methods its templates name, the
// methods the engine prints a value through, and the members of what a named method
// returns that the templates name. A set holding an event-handler attribute is read as
// one it cannot read whole, and so is a set a function forwards its parameter to,
// which still reads what the methods it calls return.
func TestEncodingReflectionRetainsOnlyTheMethodsEveryTemplateTheProgramReadsNames(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-template-methods.txtar", Options{}), vocab.EncodingReflection)

	want := []string{
		"go://example.com/view#Status.String",
		"go://example.com/view#User.Name",
		"go://example.com/view#View.Shown",
		"go://example.com/view#View.State",
		"go://example.com/view#View.User",
		"go://example.com/view/handler#Gadget.ID",
		"go://example.com/view/handler#Gadget.Label",
		"go://example.com/view/handler#Gadget.Spare",
		"go://example.com/view/wrapped#Card.Owner",
		"go://example.com/view/wrapped#Owner.Handle",
	}
	if !slices.Equal(refs, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-template-methods.txtar) retained\ngot  %v\nwant %v", refs, want)
	}
}

// A context a log/slog call is given is no value it logs, whatever the context holds.
func TestEncodingReflectionReadsNoFieldOfALoggingCallsContext(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-log-context.txtar", Options{}), vocab.EncodingReflection)

	var got []string
	for _, ref := range refs {
		if strings.Contains(ref, ".Hidden") || strings.Contains(ref, ".Shown") || strings.Contains(ref, ".Outputs") {
			got = append(got, ref)
		}
	}
	if want := []string{"go://example.com/logctx#Logged.Shown"}; !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-log-context.txtar) retained %v, want %v", got, want)
	}
}

// A program that finds methods by reflection somewhere keeps the exported methods of
// the values whose reflection may reach a finder, and only fields where a reflect call
// heads a chain that finds none and ends outside reflection.
func TestEncodingReflectionKeepsMethodsOnlyWhereReflectionMayFindThem(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-method-finder-flow.txtar", Options{}), vocab.EncodingReflection)

	want := []string{
		"go://example.com/finder#Declared.Name",
		"go://example.com/finder#Held.Grow",
		"go://example.com/finder#Held.Size",
		"go://example.com/finder#Named.Name",
		"go://example.com/finder#Runner.Run",
		"go://example.com/finder#Runner.Speed",
		"go://example.com/finder#Split.Name",
	}
	if !slices.Equal(refs, want) {
		t.Errorf("EncodingReflectionDetector(encoding-reflection-method-finder-flow.txtar) retained\ngot  %v\nwant %v", refs, want)
	}
}

// A field a decoder fills is written for an encoder that reads it: a program that
// decodes a value and encodes it again sends the decoded fields on, whichever of the
// two calls the walk meets first. A field nothing writes or decodes is kept only at
// the class possible, because the encoder still emits its key.
func TestEncodingReflectionReadsTheFieldsADecoderFills(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		archive  string
		want     []string
		possible []string
	}{
		{"standard_decoder", "encoding-reflection-relayed-fields.txtar", []string{
			"go://example.com/relayed#Event.Kind",
			"go://example.com/relayed#Event.Seq",
		}, []string{
			"go://example.com/relayed#Probe.Ready",
			"go://example.com/relayed#Status.Spare",
		}},
		{"outside_callee_and_generic", "encoding-reflection-relayed-outside.txtar", []string{
			"go://example.com/relayed#Made.Label",
			"go://example.com/relayed#Row.Title",
		}, []string{
			"go://example.com/relayed#Made.Label",
			"go://example.com/relayed#Row.Title",
			"go://example.com/relayed#Status.Spare",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := inputOf(t, tt.archive, Options{})
			in.Mode = facts.Mode{Production: true}
			found, err := EncodingReflectionDetector(in)
			if err != nil {
				t.Fatalf("EncodingReflectionDetector(%s) error: %v", tt.archive, err)
			}
			refOf := make(map[inventory.SymbolID]string, len(in.Symbols))
			for i := range in.Symbols {
				refOf[in.Symbols[i].ID] = in.Symbols[i].Ref
			}
			got, possible := splitByConfidence(found, refOf)
			if !slices.Equal(possible, slices.Sorted(slices.Values(tt.possible))) {
				t.Errorf("EncodingReflectionDetector kept at the class possible %v, want %v", possible, tt.possible)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("EncodingReflectionDetector(%s) retained %v, want %v", tt.archive, got, tt.want)
			}
		})
	}
}

// An encoder reads the fields the program writes, and emits a field nothing writes,
// which is kept only at the class possible.
func TestEncodingReflectionReadsOnlyTheFieldsTheProgramWrites(t *testing.T) {
	t.Parallel()
	unwritten := []string{"go://example.com/written#Event.Draft", "go://example.com/written#Event.Never"}
	tests := []struct {
		name     string
		mode     facts.Mode
		want     []string
		possible []string
	}{
		{"the_plain_mode", facts.Mode{}, []string{
			"go://example.com/written#Draft.Title",
			"go://example.com/written#Event.Assigned",
			"go://example.com/written#Event.Counted",
			"go://example.com/written#Event.Keyed",
			"go://example.com/written#Event.TestOnly",
			"go://example.com/written#Point.X",
			"go://example.com/written#Point.Y",
			"go://example.com/written#Tag.Label",
		}, unwritten},
		{"a_production_run", facts.Mode{Production: true}, []string{
			"go://example.com/written#Draft.Title",
			"go://example.com/written#Event.Assigned",
			"go://example.com/written#Event.Counted",
			"go://example.com/written#Event.Keyed",
			"go://example.com/written#Point.X",
			"go://example.com/written#Point.Y",
			"go://example.com/written#Tag.Label",
		}, append([]string{"go://example.com/written#Event.TestOnly"}, unwritten...)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := inputOf(t, "encoding-reflection-written-fields.txtar", Options{})
			in.Mode = tt.mode
			found, err := EncodingReflectionDetector(in)
			if err != nil {
				t.Fatalf("EncodingReflectionDetector(encoding-reflection-written-fields.txtar) error: %v", err)
			}
			refOf := make(map[inventory.SymbolID]string, len(in.Symbols))
			for i := range in.Symbols {
				refOf[in.Symbols[i].ID] = in.Symbols[i].Ref
			}
			got, possible := splitByConfidence(found, refOf)
			if !slices.Equal(possible, slices.Sorted(slices.Values(tt.possible))) {
				t.Errorf("EncodingReflectionDetector kept at the class possible %v, want %v", possible, tt.possible)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-written-fields.txtar) retained %v, want %v", got, tt.want)
			}
		})
	}
}

// splitByConfidence is the refs of the exemptions that retain and of those of the
// class possible, each sorted and listed once.
func splitByConfidence(found []Exemption, refOf map[inventory.SymbolID]string) (held, possible []string) {
	for _, e := range found {
		if e.Confidence == vocab.Possible {
			possible = append(possible, refOf[e.ID])
		} else {
			held = append(held, refOf[e.ID])
		}
	}
	slices.Sort(held)
	slices.Sort(possible)
	return slices.Compact(held), slices.Compact(possible)
}

// A field of reflect metadata that holds a handle also holds what the program
// stores in it: a value of the program's own type stored in a StructField's Type
// field reaches the encoder its holder is handed to, which calls its MarshalJSON. A
// field that holds no handle, a struct field's name, carries none to a dependency,
// so the method that dependency calls on a handle stays unkept.
func TestEncodingReflectionReadsWhatAHandleFieldStoresAndNoHandleFromAName(t *testing.T) {
	t.Parallel()
	refs := retainedRefs(t, analysisOf(t, "encoding-reflection-handle-fields.txtar", Options{}), vocab.EncodingReflection)

	for _, test := range []struct {
		how      string
		typeName string
		want     []string
	}{
		{how: "a wrapper stored in a StructField's Type field", typeName: "wrapped", want: qualify("example.com/fields", "wrapped", "MarshalJSON")},
		{how: "a struct field's name boxed and handed on", typeName: "described", want: qualify("example.com/fields", "described", "X")},
	} {
		t.Run(strings.ReplaceAll(test.how, " ", "_"), func(t *testing.T) {
			if got := membersOf(refs, test.typeName); !slices.Equal(got, test.want) {
				t.Errorf("EncodingReflectionDetector(encoding-reflection-handle-fields.txtar) retained, for %s,\ngot  %v\nwant %v",
					test.how, got, test.want)
			}
		})
	}
}

// A callee outside the program may print the value it is given, which reads each field.
func TestAFieldOnlyAnOutsideCalleeMayPrintIsPossible(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-visited-fields.txtar"
	found := analysisOf(t, archive, Options{})
	symbols := found.inventory(t)
	class := make(map[string]vocab.Class)
	for _, one := range retained(t, found, vocab.EncodingReflection) {
		if at := slices.IndexFunc(symbols, func(s inventory.Symbol) bool { return s.ID == one.ID }); at >= 0 {
			class[symbols[at].Ref] = one.Confidence
		}
	}
	for _, field := range []string{"other.inner", "other.bare", "other.bare.count"} {
		if got, recorded := class["go://example.com/visited#"+field]; !recorded || got != vocab.Possible {
			t.Errorf("EncodingReflectionDetector(%s) keeps %s: %v at %q, want it at %q", archive, field, recorded, got, vocab.Possible)
		}
	}
}

// A package outside the program that prints may print whatever is put into its hands,
// which reads each field.
func TestWhatAnOutsidePackageMayPrintIsPossible(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-printed-outside.txtar"
	found := analysisOf(t, archive, Options{})
	symbols := found.inventory(t)
	class := make(map[string]vocab.Class)
	for _, one := range retained(t, found, vocab.EncodingReflection) {
		if at := slices.IndexFunc(symbols, func(s inventory.Symbol) bool { return s.ID == one.ID }); at >= 0 {
			class[symbols[at].Ref] = one.Confidence
		}
	}
	for _, field := range []string{"assigned.N", "literal.N", "listed.n", "indexed.N", "appended.N", "sent.N", "generic.N"} {
		if got, recorded := class["go://example.com/printed#"+field]; !recorded || got != vocab.Possible {
			t.Errorf("EncodingReflectionDetector(%s) keeps %s: %v at %q, want it at %q", archive, field, recorded, got, vocab.Possible)
		}
	}
	for method, want := range map[string]bool{"assigned.String": true, "generic.Format": true, "assigned.Unused": false} {
		if _, got := class["go://example.com/printed#"+method]; got != want {
			t.Errorf("EncodingReflectionDetector(%s) keeps %s: %v, want %v", archive, method, got, want)
		}
	}
	if got, recorded := class["go://example.com/printed#kept.N"]; recorded {
		t.Errorf("EncodingReflectionDetector(%s) keeps kept.N at %q, want nothing of a value a package that prints nothing holds", archive, got)
	}
}

// A value a method returns to a package outside the program leaves the analysis,
// however the method comes to it.
func TestAReturnedValueLeavesTheProgramHoweverItIsReturned(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-returned-value.txtar"
	refs := retainedRefs(t, analysisOf(t, archive, Options{}), vocab.EncodingReflection)
	for _, field := range []string{"direct.Kind", "full.Name", "short.Size", "named.Depth", "called.Width"} {
		if !slices.Contains(refs, "go://example.com/returned#"+field) {
			t.Errorf("EncodingReflectionDetector(%s) does not keep %s, which the outside package encodes", archive, field)
		}
	}
}

// An encoder reads nothing of what only a field it leaves out holds.
func TestAnEncoderReadsNothingBelowAFieldItDoesNotVisit(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-visited-fields.txtar"
	refs := retainedRefs(t, analysisOf(t, archive, Options{}), vocab.EncodingReflection)
	for member, want := range map[string]bool{
		"shown.Value": true, "promoted.Value": true, "visited.Value": true, "row.Value": true, "decoder.UnmarshalJSON": true,
		"packet.rows": true, "decoded.decoder": true,
		"hidden.Value": false, "skipped.Value": false, "stored.Value": false,
	} {
		holder, _, _ := strings.Cut(member, ".")
		if got := slices.Contains(membersOf(refs, holder), "go://example.com/visited#"+member); got != want {
			t.Errorf("EncodingReflectionDetector(%s) retains %s: %v, want %v", archive, member, got, want)
		}
	}
}

// The places of one kind share one walk, which reads a type at each place whose answer
// the others do not give.
func TestOneWalkAnswersForEveryPlaceOfAKind(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-one-walk.txtar"
	found := analysisOf(t, archive, Options{})

	filled := make(map[string]bool)
	symbols := found.inventory(t)
	for _, one := range retained(t, found, vocab.EncodingReflection) {
		at := slices.IndexFunc(symbols, func(s inventory.Symbol) bool { return s.ID == one.ID })
		if at >= 0 && one.Confidence != vocab.Possible {
			filled[symbols[at].Ref] = true
		}
	}
	for _, field := range []string{"row.Value", "cell.Value"} {
		if !filled["go://example.com/onewalk#"+field] {
			t.Errorf("EncodingReflectionDetector(%s) does not keep %s, which one call fills for the read of the other", archive, field)
		}
	}
	if got := membersOf(retainedRefs(t, found, vocab.EncodingReflection), "unrelated"); len(got) > 0 {
		t.Errorf("EncodingReflectionDetector(%s) retained %v, want nothing of a type the encoded field cannot hold", archive, got)
	}
	if got := membersOf(retainedRefs(t, found, vocab.EncodingReflection), "sealed"); slices.Contains(got, "go://example.com/onewalk#sealed.Value") {
		t.Errorf("EncodingReflectionDetector(%s) retained %v, want no field of a type each encoder calls the method of", archive, got)
	}
	sites := evidenceSites(t, found, vocab.EncodingReflection)
	for field, line := range map[string]string{"#opened.Value": "main_test.go:10", "/kinds#Nested.Value": "main_test.go:11"} {
		if got := sites["go://example.com/onewalk"+field]; !slices.Equal(slices.Compact(got), []string{line}) {
			t.Errorf("EncodingReflectionDetector(%s) retained %s at %v, want it at the test's store %s", archive, field, got, line)
		}
	}
}

// A value goes with the container that is the receiver of a method, however the program
// names the method.
func TestTheStoresFollowAValueInTheReceiverOfAMethod(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-followed-receivers.txtar"
	encoded := retainedRefs(t, analysisOf(t, archive, Options{}), vocab.EncodingReflection)

	for _, typeName := range []string{
		"direct", "added", "promoted", "dispatched", "viaExpression", "viaValue", "pointed", "addressed",
		"slotted", "inPair", "made", "boxed", "overOne", "inLiteral", "viaOuter", "viaPair", "viaPointers", "viaEmbedded",
	} {
		if got, want := membersOf(encoded, typeName), qualify("example.com/receivers", typeName, "A"); !slices.Contains(got, want[0]) {
			t.Errorf("EncodingReflectionDetector(%s) retained, for %s, %v, want %v", archive, typeName, got, want)
		}
	}
	if got := membersOf(encoded, "unread"); len(got) != 0 {
		t.Errorf("EncodingReflectionDetector(%s) retained %v of unread, which a function over an array of another length returns, want nothing", archive, got)
	}
}

// A value written into a container through one name of it is read through every other,
// and one a test stores or hands on is read by the test alone.
func TestTheStoresFollowAValueWrittenThroughAnotherName(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-followed-writes.txtar"
	found := analysisOf(t, archive, Options{})
	encoded, printed := retainedRefs(t, found, vocab.EncodingReflection), retainedRefs(t, found, vocab.FormatVerbContract)

	for _, typeName := range []string{
		"loaded", "viaTuple", "inInterface", "viaMethod", "viaFunction", "inner", "switched",
		"copied", "mapsCopied", "appended", "handedOn", "inArray", "returned", "viaExpression", "inFailures",
	} {
		if got, want := membersOf(encoded, typeName), qualify("example.com/writes", typeName, "A"); !slices.Equal(got, want) {
			t.Errorf("EncodingReflectionDetector(%s) retained, for %s, %v, want %v", archive, typeName, got, want)
		}
	}
	if got, want := membersOf(encoded, "logged"), qualify("example.com/writes", "logged", "A", "LogValue"); !slices.Equal(got, want) {
		t.Errorf("EncodingReflectionDetector(%s) retained, for logged, %v, want %v", archive, got, want)
	}
	for typeName, why := range map[string]string{"intoCopy": "is written into the copy of an array", "unread": "a function value of another signature returns", "besideFailure": "no error can be"} {
		if got := membersOf(slices.Concat(encoded, printed), typeName); len(got) != 0 {
			t.Errorf("the detectors retained %v of %s, which %s in %s, want nothing", got, typeName, why, archive)
		}
	}
	if got, want := membersOf(printed, "failure"), qualify("example.com/writes", "failure", "Error"); !slices.Equal(got, want) {
		t.Errorf("FormatVerbContractDetector(%s) retained, for failure, %v, want %v", archive, got, want)
	}
	for _, typeName := range []string{"incremented", "compound", "fromPair"} {
		if got, want := membersOf(printed, typeName), qualify("example.com/writes", typeName, "String"); !slices.Equal(got, want) {
			t.Errorf("FormatVerbContractDetector(%s) retained, for %s, %v, want %v", archive, typeName, got, want)
		}
	}
	for _, test := range []struct {
		class          vocab.Exemption
		typeName, want string
	}{
		{class: vocab.FormatVerbContract, typeName: "handedByTest", want: "main_test.go:6"},
		{class: vocab.FormatVerbContract, typeName: "storedByTest", want: "main_test.go:8"},
		{class: vocab.FormatVerbContract, typeName: "printedByTest", want: "main_test.go:9"},
		{class: vocab.EncodingReflection, typeName: "encodedByTest", want: "main_test.go:10"},
	} {
		got := evidenceSites(t, found, test.class)[qualify("example.com/writes", test.typeName, "A")[0]]
		if !slices.Equal(slices.Compact(got), []string{test.want}) {
			t.Errorf("%s retained, over %s, %s.A at %v, want it at the test's %s alone", test.class, archive, test.typeName, got, test.want)
		}
	}
}

// A value keeps the fields an encoder or a printing function reads, whatever place of
// the program it went through on the way, and a value nothing reads keeps none.
func TestTheStoresFollowAValueThroughEveryPlace(t *testing.T) {
	t.Parallel()
	const archive = "encoding-reflection-followed-values.txtar"
	found := analysisOf(t, archive, Options{})
	encoded, printed := retainedRefs(t, found, vocab.EncodingReflection), retainedRefs(t, found, vocab.FormatVerbContract)

	for _, typeName := range []string{
		"indexed", "switched", "asserted", "spread", "calledBack", "listed", "pointedTo", "named",
		"ranged", "returned", "bound", "sent", "mapped", "loaded", "inContext", "nested",
		"converted", "collected", "first", "recovered", "selected", "atomicEntry",
		"aliased", "added", "cast", "dispatched", "answered", "paired", "keyed", "viaGeneric",
	} {
		if got, want := membersOf(encoded, typeName), qualify("example.com/followed", typeName, "A"); !slices.Equal(got, want) {
			t.Errorf("EncodingReflectionDetector(%s) retained, for %s, %v, want %v", archive, typeName, got, want)
		}
	}
	for typeName, field := range map[string]string{"printed": "A", "printedInField": "A", "box": "V"} {
		if got, want := membersOf(printed, typeName), qualify("example.com/followed", typeName, field); !slices.Equal(got, want) {
			t.Errorf("FormatVerbContractDetector(%s) retained, for %s, %v, want %v", archive, typeName, got, want)
		}
	}
	for _, typeName := range []string{"kept", "besideAtomic", "beneath"} {
		if got := membersOf(slices.Concat(encoded, printed), typeName); len(got) != 0 {
			t.Errorf("the detectors retained %v of %s, a value nothing reads in %s, want nothing", got, typeName, archive)
		}
	}
	stored := qualify("example.com/followed", "testStored", "A")[0]
	if got, want := evidenceSites(t, found, vocab.FormatVerbContract)[stored], []string{"main_test.go:6"}; !slices.Equal(got, want) {
		t.Errorf("FormatVerbContractDetector(%s) retained testStored.A at %v, want it at the test's store %v", archive, got, want)
	}
}
