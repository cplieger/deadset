package document

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/contract/contracttest"
)

// compiled compiles one of the Contract's schemas from the published tree.
func compiled(t *testing.T, name string) *Schema {
	t.Helper()
	s, err := Compile(contract.FS, name)
	if err != nil {
		t.Fatalf("Setup: Compile(%s) = %v", name, err)
	}
	return s
}

func TestEveryContractSchemaCompiles(t *testing.T) {
	t.Parallel()

	names, err := fs.Glob(contract.FS, "contract/*.schema.json")
	if err != nil || len(names) == 0 {
		t.Fatalf("Setup: list the Contract's schemas: %v, %d found", err, len(names))
	}
	for _, name := range names {
		if _, err := Compile(contract.FS, name); err != nil {
			t.Errorf("Compile(%s) = %v, want the compiled schema", name, err)
		}
	}
}

func TestCheckAcceptsEveryExample(t *testing.T) {
	t.Parallel()

	for dir, name := range map[string]string{
		"examples/reports":  "contract/report.schema.json",
		"examples/findings": "contract/finding.schema.json",
		"examples/scope":    "contract/scope.schema.json",
		"examples/edges":    "contract/edges.schema.json",
		"examples/facts":    "contract/facts.schema.json",
		"examples/census":   "contract/census.schema.json",
	} {
		s := compiled(t, name)
		files, err := fs.Glob(contracttest.Examples(), dir+"/*.json")
		if err != nil || len(files) == 0 {
			t.Fatalf("Setup: list %s: %v, %d found", dir, err, len(files))
		}
		for _, file := range files {
			body, err := contracttest.Examples().ReadFile(file)
			if err != nil {
				t.Fatalf("Setup: read %s: %v", file, err)
			}
			found, err := checkAll(s, body)
			if err != nil || len(found) != 0 {
				t.Errorf("Check(%s against %s) = %v, %v, want no violation", file, name, found, err)
			}
		}
	}
}

// negative is one row of the example set's index of refused documents.
type negative struct {
	File       string `json:"file"`
	Schema     string `json:"schema"`
	Constraint string `json:"constraint"`
	Pointer    string `json:"instance_path"`
}

func TestCheckRefusesEveryNegativeAtItsConstraint(t *testing.T) {
	t.Parallel()

	body, err := contracttest.Examples().ReadFile("examples/negatives/index.json")
	if err != nil {
		t.Fatalf("Setup: read the negatives index: %v", err)
	}
	var index struct {
		Negatives []negative `json:"negatives"`
	}
	if err := json.Unmarshal(body, &index); err != nil || len(index.Negatives) == 0 {
		t.Fatalf("Setup: decode the negatives index: %v, %d rows", err, len(index.Negatives))
	}
	for _, row := range index.Negatives {
		document, err := contracttest.Examples().ReadFile(path.Join("examples/negatives", row.File))
		if err != nil {
			t.Fatalf("Setup: read %s: %v", row.File, err)
		}
		s := compiled(t, row.Schema)
		found, err := checkAll(s, document)
		if err != nil {
			t.Errorf("Check(%s) = %v, want the document read", row.File, err)
			continue
		}
		if !refusedAt(found, row) {
			t.Errorf("Check(%s) = %v, want violations at %q only, one of them %s",
				row.File, found, row.Pointer, row.Constraint)
		}
	}
}

// refusedAt reports whether every violation is at the row's instance path and one
// is the row's constraint.
func refusedAt(found []Error, row negative) bool {
	if len(found) == 0 {
		return false
	}
	for _, v := range found {
		if v.Pointer != row.Pointer {
			return false
		}
	}
	return slices.ContainsFunc(found, func(v Error) bool { return v.Keyword == row.Constraint })
}

func TestCompileRefusesAKeywordItDoesNotEvaluate(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"one.schema.json": {Data: []byte(`{"type": "string", "format": "uri", "x-owner": "a", "description": "d"}`)}}
	if _, err := Compile(fsys, "one.schema.json"); !errors.Is(err, errSchema) || !strings.Contains(err.Error(), `"format"`) {
		t.Errorf("Compile(a schema naming format) = %v, want errSchema naming the keyword", err)
	}
}

func TestCompileAtAPointerChecksOnlyThatSchema(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"one.schema.json": {Data: []byte(`{"oneOf": [{"$ref": "#/$defs/a"}, {"$ref": "#/$defs/b"}],
		"$defs": {"a": {"type": "string"}, "b": {"type": "integer"}}}`)}}
	s, err := Compile(fsys, "one.schema.json#/$defs/a")
	if err != nil {
		t.Fatalf("Compile(a pointer) = %v", err)
	}
	if found := spelled(s.CheckValue("x")); len(found) != 0 {
		t.Errorf("CheckValue(a string) = %v, want none", found)
	}
	if s.CheckValue(json.Number("1")).Len() == 0 {
		t.Error("CheckValue(an integer) found nothing, want the other definition's value refused")
	}
	if _, err := Compile(fsys, "one.schema.json#/$defs/c"); !errors.Is(err, errSchema) {
		t.Errorf("Compile(a pointer naming no value) = %v, want errSchema", err)
	}
}

func TestMinPropertiesRefusesAnObjectWithTooFewMembers(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{"one.schema.json": {Data: []byte(`{
		"type": "object",
		"properties": {
			"streamed": {"type": "object", "minProperties": 2},
			"decoded": {"type": "object", "minProperties": 2, "not": {"required": ["x"]}}
		}
	}`)}}
	s, err := Compile(fsys, "one.schema.json")
	if err != nil {
		t.Fatalf("Setup: Compile = %v", err)
	}
	for _, tc := range []struct {
		name     string
		document string
		want     []Error
	}{
		{name: "enough", document: `{"streamed": {"a": 1, "b": 2}, "decoded": {"a": 1, "b": 2}}`},
		{name: "streamed_short", document: `{"streamed": {"a": 1}}`, want: []Error{{Keyword: "minProperties", Pointer: "/streamed"}}},
		{name: "decoded_short", document: `{"decoded": {}}`, want: []Error{{Keyword: "minProperties", Pointer: "/decoded"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found, err := checkAll(s, []byte(tc.document))
			if err != nil {
				t.Fatalf("Check(%s) = %v", tc.document, err)
			}
			got := make([]Error, len(found))
			for i, v := range found {
				got[i] = Error{Keyword: v.Keyword, Pointer: v.Pointer}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Check(%s) = %v, want %v", tc.document, found, tc.want)
			}
		})
	}
}

// Decode refuses what a strict reader refuses: data after the value, and a
// member named twice.
func TestDecodeRefusesWhatJSONToleratesAndMore(t *testing.T) {
	t.Parallel()

	for _, data := range []string{`{} {}`, `{}}`, `{}]`, `{} nonsense`, `{"a": 1, "a": 2}`, `{"a": [{"b": 1, "b": 1}]}`, `{`} {
		if _, err := Decode([]byte(data)); !errors.Is(err, ErrMalformed) {
			t.Errorf("Decode(%s) = %v, want ErrMalformed", data, err)
		}
	}
}

// Member names compare as bytes, as the Contract compares keys: names that
// differ only in case are two members, and an escape spelling a name already
// written is that name written twice.
func TestDecodeComparesMemberNamesAsBytes(t *testing.T) {
	t.Parallel()

	value, err := Decode([]byte(`{"edges": {"Foo": 1, "foo": 2}, "ID": [{"id": 3, "Id": 4}]}`))
	if err != nil {
		t.Fatalf("Decode(members differing in case) = %v, want them decoded", err)
	}
	edges, _ := value.(map[string]any)["edges"].(map[string]any)
	if len(edges) != 2 {
		t.Errorf("Decode(edges Foo and foo) = %v, want two members", edges)
	}
	if _, err := Decode([]byte(`{"a": 1, "\u0061": 2}`)); !errors.Is(err, ErrMalformed) {
		t.Errorf(`Decode(a and \u0061) = %v, want ErrMalformed`, err)
	}
}

// A refusal of a member named twice names the object holding it and the
// member, at whatever depth the object sits.
func TestDecodeNamesTheMemberNamedTwice(t *testing.T) {
	t.Parallel()

	cases := []struct{ document, want string }{
		{`{"a": 1, "a": 2}`, `the document names the member "a" twice`},
		{`{"a": {"b": 1, "b": 2}}`, `the object at /a names the member "b" twice`},
		{`{"a": [0, {"b": 1, "b": 2}]}`, `the object at /a/1 names the member "b" twice`},
		{`{"a/b": {"c": 1, "c": 2}}`, `the object at /a~1b names the member "c" twice`},
	}
	for _, tc := range cases {
		if _, err := Decode([]byte(tc.document)); !errors.Is(err, ErrMalformed) || !strings.HasSuffix(err.Error(), tc.want) {
			t.Errorf("Decode(%s) = %v, want ErrMalformed ending %q", tc.document, err, tc.want)
		}
	}
}

// A schema is one strict JSON document too, so a closer or a value after it,
// or a member named twice, fails the compile, and properties whose names
// differ only in case are two properties.
func TestCompileBytesRefusesWhatJSONTolerates(t *testing.T) {
	t.Parallel()

	for _, data := range []string{
		`{"type": "string"}}`, `{"type": "string"} ]`, `{"type": "string"} {}`,
		`{"type": "string", "type": "number"}`, `{"properties": {"a": {"minLength": 1, "minLength": 2}}}`,
	} {
		if _, err := CompileBytes("value", []byte(data)); err == nil {
			t.Errorf("CompileBytes(%s) = nil, want a refusal", data)
		}
	}
	if _, err := CompileBytes("value", []byte("{\"type\": \"string\"}\n")); err != nil {
		t.Errorf("CompileBytes(a schema and a line feed) = %v, want it compiled", err)
	}
	cased, err := CompileBytes("value", []byte(`{"properties": {"ID": {"type": "string"}, "id": {"type": "number"}}}`))
	if err != nil {
		t.Fatalf("CompileBytes(properties ID and id) = %v, want it compiled", err)
	}
	if refused := spelled(cased.CheckValue(map[string]any{"ID": "x", "id": json.Number("1")})); len(refused) != 0 {
		t.Errorf("CheckValue(ID a string, id a number) = %v, want an instance", refused)
	}
	if refused := spelled(cased.CheckValue(map[string]any{"ID": json.Number("1")})); len(refused) != 1 {
		t.Errorf("CheckValue(ID a number) = %v, want one refusal", refused)
	}
}

// checkAll is what s refuses in one strict document.
func checkAll(s *Schema, data []byte) ([]Error, error) {
	value, err := Decode(data)
	if err != nil {
		return nil, err
	}
	return spelled(s.CheckValue(value)), nil
}

// spelled is each refusal with its Pointer spelled.
func spelled(found Refusals) []Error {
	all := make([]Error, found.Len())
	for i := range all {
		all[i] = *found.At(i)
	}
	return all
}

func TestARefusalIsAtThePointerSpellingItsPlace(t *testing.T) {
	t.Parallel()

	schema, err := CompileBytes("value", []byte(`{"properties": {"a/b~": {"type": "array", "items": {"type": "integer"}}}}`))
	if err != nil {
		t.Fatalf("Setup: CompileBytes = %v", err)
	}
	found := schema.CheckValue(map[string]any{"a/b~": []any{"x"}})
	if found.Len() != 1 || found.At(0).Pointer != "/a~1b~0/0" {
		t.Fatalf("Setup: CheckValue = %v, want one refusal at /a~1b~0/0", spelled(found))
	}
	for pointer, want := range map[string]bool{"/a~1b~0/0": true, "": false, "/a~1b~0": false, "/a~1b~0/1": false, "/a/b~0/0": false, "/a~1b~0/0/0": false} {
		if got := found.IsAt(0, pointer); got != want {
			t.Errorf("IsAt(%q) = %v, want %v", pointer, got, want)
		}
	}
}

func TestCompileBytesChecksAValueAndRefusesAnOutsideReference(t *testing.T) {
	schema, err := CompileBytes("value", []byte(`{"type": "string", "enum": ["a"]}`))
	if err != nil {
		t.Fatalf("CompileBytes(an enum) = %v, want it compiled", err)
	}
	if refused := spelled(schema.CheckValue("b")); len(refused) != 1 {
		t.Errorf("CheckValue(b) = %v, want one refusal", refused)
	}
	if _, err := CompileBytes("value", []byte(`{"$ref": "other.json"}`)); err == nil {
		t.Error("CompileBytes(a reference to another document) = nil, want a compile error")
	}
}

// Unmarshal fills the value from an instance and refuses, before filling
// anything, a document that is not strict JSON and one the schema refuses.
func TestUnmarshalReadsOnlyAStrictInstance(t *testing.T) {
	t.Parallel()

	scope := compiled(t, "contract/scope.schema.json")
	var read struct {
		Target struct {
			Path string `json:"path"`
		} `json:"target"`
	}
	if err := scope.Unmarshal([]byte(`{"target": {"path": "app"}}`), &read); err != nil || read.Target.Path != "app" {
		t.Errorf("Unmarshal(an instance) = %v with the path %q, want nil and app", err, read.Target.Path)
	}
	for _, c := range []struct {
		name, data string
		malformed  bool
	}{
		{name: "member-twice", data: `{"target": {"path": "a", "path": "b"}}`, malformed: true},
		{name: "member-undeclared", data: `{"target": {"path": "a"}, "network": true}`},
	} {
		var into map[string]any
		err := scope.Unmarshal([]byte(c.data), &into)
		_, refused := errors.AsType[*Error](err)
		if errors.Is(err, ErrMalformed) != c.malformed || refused == c.malformed || into != nil {
			t.Errorf("Unmarshal(%s) = %v, filled %v, want a refusal (malformed %t) and nothing filled", c.name, err, into, c.malformed)
		}
	}
}
