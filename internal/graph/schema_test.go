package graph

import (
	"encoding/json"
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
)

func graphSchema(t *testing.T) map[string]any {
	t.Helper()
	data, err := fs.ReadFile(contract.FS, "contract/graph.schema.json")
	if err != nil {
		t.Fatalf("Setup: read graph.schema.json: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatalf("Setup: decode graph.schema.json: %v", err)
	}
	return schema
}

// fields is the JSON member names of a struct type, embedded structs
// flattened as encoding/json does, and those it always writes.
func fields(typ reflect.Type) (all, required []string) {
	for f := range typ.Fields() {
		if f.Anonymous {
			a, r := fields(f.Type)
			all, required = append(all, a...), append(required, r...)
			continue
		}
		tag := f.Tag.Get("json")
		name, opts, _ := strings.Cut(tag, ",")
		all = append(all, name)
		if !strings.Contains(opts, "omitempty") && !strings.Contains(opts, "omitzero") {
			required = append(required, name)
		}
	}
	slices.Sort(all)
	slices.Sort(required)
	return all, required
}

func members(def map[string]any) (all, required []string) {
	props, _ := def["properties"].(map[string]any)
	all = slices.Sorted(maps.Keys(props))
	for _, r := range def["required"].([]any) {
		required = append(required, r.(string))
	}
	slices.Sort(required)
	return all, required
}

// TestTheGraphSchemaDescribesTheGoTypes ties every record and shared shape of
// contract/graph.schema.json to the Go type the builder takes: the same members,
// and the same required set, a record's type member aside.
func TestTheGraphSchemaDescribesTheGoTypes(t *testing.T) {
	t.Parallel()
	defs := graphSchema(t)["$defs"].(map[string]any)
	types := map[string]reflect.Type{
		"record-fragment":    reflect.TypeFor[Fragment](),
		"record-inputs-part": reflect.TypeFor[InputsPart](),
		"record-node":        reflect.TypeFor[Node](),
		"record-edge":        reflect.TypeFor[Edge](),
		"record-root":        reflect.TypeFor[Root](),
		"record-candidate":   reflect.TypeFor[Candidate](),
		"record-question":    reflect.TypeFor[Question](),
		"record-unread":      reflect.TypeFor[Unread](),
		"record-mark":        reflect.TypeFor[Mark](),
		"record-note":        reflect.TypeFor[Note](),
		"record-report":      reflect.TypeFor[ReportItem](),
		"spelling":           reflect.TypeFor[Spelling](),
		"report_target":      reflect.TypeFor[ReportTarget](),
		"inputs":             reflect.TypeFor[Inputs](),
		"span":               reflect.TypeFor[Span](),
		"site":               reflect.TypeFor[Site](),
		"counts":             reflect.TypeFor[Counts](),
		"coverage_entry":     reflect.TypeFor[CoverageEntry](),
		"file_digest":        reflect.TypeFor[FileDigest](),
		"setting":            reflect.TypeFor[Setting](),
		"lookup":             reflect.TypeFor[Lookup](),
	}
	for name, typ := range types {
		def, ok := defs[name].(map[string]any)
		if !ok {
			t.Errorf("graph.schema.json has no $defs/%s for %s", name, typ)
			continue
		}
		gotAll, gotRequired := members(def)
		wantAll, wantRequired := fields(typ)
		if strings.HasPrefix(name, "record-") {
			gotAll = slices.DeleteFunc(gotAll, func(s string) bool { return s == "type" })
			gotRequired = slices.DeleteFunc(gotRequired, func(s string) bool { return s == "type" })
		}
		if !slices.Equal(gotAll, wantAll) {
			t.Errorf("$defs/%s members %v, %s has %v", name, gotAll, typ, wantAll)
		}
		if !slices.Equal(gotRequired, wantRequired) {
			t.Errorf("$defs/%s requires %v, %s always writes %v", name, gotRequired, typ, wantRequired)
		}
	}
}

// TestTheGraphSchemaNamesTheGoVocabularies ties each closed vocabulary of the
// schema to the Go list the builder checks against.
func TestTheGraphSchemaNamesTheGoVocabularies(t *testing.T) {
	t.Parallel()
	defs := graphSchema(t)["$defs"].(map[string]any)
	enumAt := func(def map[string]any, path ...string) []string {
		node := def
		for _, p := range path {
			node = node[p].(map[string]any)
		}
		var out []string
		for _, v := range node["enum"].([]any) {
			out = append(out, v.(string))
		}
		return out
	}
	str := func(v any) []string {
		var out []string
		for _, x := range reflect.ValueOf(v).Seq2() {
			out = append(out, x.String())
		}
		return out
	}
	record := func(name string) map[string]any { return defs["record-"+name].(map[string]any) }
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"fact", enumAt(defs["fact"].(map[string]any)), str(allFacts)},
		{"tier", enumAt(defs["tier"].(map[string]any)), str(allTiers)},
		{"use", enumAt(defs["use"].(map[string]any)), str(allUses)},
		{"edge kind", enumAt(record("edge"), "properties", "kind"), str(allEdgeKinds)},
		{"caller", enumAt(record("root"), "properties", "caller"), str(allCallers)},
		{"hazard", enumAt(record("node"), "properties", "hazards", "items"), str(allHazards)},
		{"predicate", sortedStrings(enumAt(record("candidate"), "properties", "condition", "items", "properties", "op")), conditionOps()},
		{"state", enumAt(defs["coverage_entry"].(map[string]any), "properties", "state"), str(allStates)},
	}
	endpoint := defs["endpoint"].(map[string]any)["oneOf"].([]any)[2].(map[string]any)
	cases = append(cases, struct {
		name string
		got  []string
		want []string
	}{"role", enumAt(endpoint, "properties", "boundary", "properties", "role"), str(allRoles)})
	for _, c := range cases {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("graph.schema.json %s %v, the Go list %v", c.name, c.got, c.want)
		}
	}
}

func sortedStrings(s []string) []string { return slices.Sorted(slices.Values(s)) }

// conditionOps is every predicate the conditions table uses, sorted.
func conditionOps() []string {
	var out []string
	for _, conj := range conditions {
		for _, p := range conj {
			if !slices.Contains(out, string(p.Op)) {
				out = append(out, string(p.Op))
			}
		}
	}
	slices.Sort(out)
	return out
}

// TestTheConditionsTableIsGraphMd ties the builder's conditions to the code
// rows of contract/grammar/graph.md "Conditions": the same codes, host rows
// left out, each with the same predicates.
func TestTheConditionsTableIsGraphMd(t *testing.T) {
	t.Parallel()
	page, err := fs.ReadFile(contract.FS, "contract/grammar/graph.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(page), "\n## Conditions\n")
	section, _, _ = strings.Cut(section, "\n## ")
	got := map[string][]string{}
	for line := range strings.SplitSeq(section, "\n") {
		cells := strings.Split(strings.Trim(line, "| "), " | ")
		if len(cells) != 2 || !strings.HasPrefix(cells[0], "DS") || cells[1] == "host" {
			continue
		}
		for op := range strings.SplitSeq(cells[1], ", ") {
			got[cells[0]] = append(got[cells[0]], strings.Trim(op, "`"))
		}
	}
	want := map[string][]string{}
	for code, conj := range conditions {
		for _, p := range conj {
			want[code] = append(want[code], string(p.Op))
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("graph.md conditions %v, the builder's %v", got, want)
	}
}
