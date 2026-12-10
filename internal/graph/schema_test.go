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

// fields is the JSON member names of a struct type, and those it always writes.
func fields(typ reflect.Type) (all, required []string) {
	for f := range typ.Fields() {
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
	inputsPart := reflect.TypeFor[struct {
		Files        []FileDigest `json:"files"`
		Settings     []Setting    `json:"settings"`
		Dependencies []FileDigest `json:"dependencies"`
		Lookups      []Lookup     `json:"lookups"`
	}]()
	types := map[string]reflect.Type{
		"record-fragment":    reflect.TypeFor[Fragment](),
		"record-inputs-part": inputsPart,
		"record-node":        reflect.TypeFor[Node](),
		"record-edge":        reflect.TypeFor[Edge](),
		"record-root":        reflect.TypeFor[Root](),
		"record-candidate":   reflect.TypeFor[Candidate](),
		"record-question":    reflect.TypeFor[Question](),
		"record-unread":      reflect.TypeFor[Unread](),
		"record-mark":        reflect.TypeFor[Mark](),
		"record-note":        reflect.TypeFor[Note](),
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
		{"fact", enumAt(defs["fact"].(map[string]any)), str(Facts)},
		{"tier", enumAt(defs["tier"].(map[string]any)), str(Tiers)},
		{"use", enumAt(defs["use"].(map[string]any)), str(Uses)},
		{"edge kind", enumAt(record("edge"), "properties", "kind"), str(EdgeKinds)},
		{"caller", enumAt(record("root"), "properties", "caller"), str(Callers)},
		{"hazard", enumAt(record("node"), "properties", "hazards", "items"), str(Hazards)},
		{"predicate", enumAt(record("candidate"), "properties", "condition", "items", "properties", "op"), str(Ops)},
		{"state", enumAt(defs["coverage_entry"].(map[string]any), "properties", "state"), str(States)},
	}
	endpoint := defs["endpoint"].(map[string]any)["oneOf"].([]any)[2].(map[string]any)
	cases = append(cases, struct {
		name string
		got  []string
		want []string
	}{"role", enumAt(endpoint, "properties", "boundary", "properties", "role"), str(Roles)})
	for _, c := range cases {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("graph.schema.json %s %v, the Go list %v", c.name, c.got, c.want)
		}
	}
}
