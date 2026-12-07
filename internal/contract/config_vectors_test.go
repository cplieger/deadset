package contract_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/document"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

const (
	configVectorsDir     = "vectors/config"
	vectorCaseFile       = "case.json"
	vectorRepositoryFile = "repository.json"
	vectorCentralFile    = "central.json"
	vectorFlagsFile      = "flags.json"
	vectorExpectedFile   = "expected.json"
	vectorErrorFile      = "expected-error.json"
)

// configVectorAspects is the closed set of aspects the published case set covers. Every case
// names at least one of them and every one of them is named by at least one case.
var configVectorAspects = []string{
	"array-spanning-lines",
	"component-extension-of-json-files",
	"component-extension-without-a-full-stop",
	"component-extensions-configured",
	"declaration-reference-outside-the-shape",
	"duplicated-key",
	"integer-written-with-a-fraction",
	"member-written-as-null",
	"missing-target-kind",
	"provenance-on-input",
	"provider-claims-schema-language-refused",
	"provider-name-duplicated",
	"provider-named-like-in-process-reader-refused",
	"quoted-key-with-a-dot",
	"resolved-configuration-round-trip",
	"severity-key-names-no-kind",
	"target-kind-empty-object",
	"target-kind-language-missing",
	"target-kind-language-undeclared",
	"target-kind-language-value-refused",
	"target-kind-member-null",
	"target-kind-missing-before-a-refused-value",
	"target-kind-object-over-a-string",
	"target-kind-of-another-type",
	"target-kind-per-language",
	"target-kind-replaced-whole",
	"target-kind-undeclared-before-missing",
	"template-delimiters-configured",
	"template-delimiters-half",
	"typescript-matrix-declared",
	"unimplemented-key",
}

// vectorConfigFiles are the case files that hold a configuration document: the inputs and the
// resolved configuration, all instances of the closed key list.
var vectorConfigFiles = []string{vectorRepositoryFile, vectorCentralFile, vectorExpectedFile}

// vectorCaseFiles is every file name a case directory may hold.
var vectorCaseFiles = []string{
	vectorCaseFile,
	vectorRepositoryFile,
	vectorCentralFile,
	vectorFlagsFile,
	vectorExpectedFile,
	vectorErrorFile,
}

// configVectorCase mirrors a case.json closely enough that an unknown key fails the decode.
type configVectorCase struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Pending     *string  `json:"pending"`
	Covers      []string `json:"covers"`
	Products    []string `json:"products"`
}

// configVectorError mirrors an expected-error.json.
type configVectorError struct {
	Names    string `json:"names"`
	ExitCode int    `json:"exit_code"`
}

// vectorSchemaIndex is every subschema of config.schema.json by the path walkSchema gives it.
type vectorSchemaIndex map[string]declaredKey

func newVectorSchemaIndex(t *testing.T) vectorSchemaIndex {
	t.Helper()
	index := vectorSchemaIndex{}
	for _, key := range walkSchema(loadConfigSchema(t)) {
		index[key.path] = key
	}
	return index
}

// readVectorFile reads one file of a case and reports whether the case holds it. Any error
// other than absence fails the test.
func readVectorFile(t *testing.T, dir, name string) ([]byte, bool) {
	t.Helper()
	p := configVectorsDir + "/" + dir + "/" + name
	data, err := fs.ReadFile(contract.Vectors(), p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false
	case err != nil:
		t.Fatalf("Setup: fs.ReadFile(Vectors, %q): %v", p, err)
	}
	return data, true
}

// loadVectorCase decodes a case's case.json, failing the test on a missing or malformed one.
func loadVectorCase(t *testing.T, dir string) configVectorCase {
	t.Helper()
	data, ok := readVectorFile(t, dir, vectorCaseFile)
	if !ok {
		t.Fatalf("Setup: %s/%s/%s is absent, want every case to declare itself", configVectorsDir, dir, vectorCaseFile)
	}
	var c configVectorCase
	if err := corpus.DecodeStrict(data, &c); err != nil {
		t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, vectorCaseFile, err)
	}
	return c
}

// vectorDecodeConfig decodes one configuration document and refuses anything that follows it,
// so a file holding two concatenated documents fails here rather than resolving to the first.
func vectorDecodeConfig(data []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, errors.New("want a JSON object, got null")
	}
	var rest json.RawMessage
	switch err := dec.Decode(&rest); {
	case errors.Is(err, io.EOF):
		return doc, nil
	case err != nil:
		return nil, fmt.Errorf("reading past the document: %w", err)
	default:
		return nil, fmt.Errorf("want one document, a second one follows it: %s", rest)
	}
}

// vectorTopLevelKeys lists the keys of a document's top-level object in the order the document
// writes them, a key written twice appearing twice.
func vectorTopLevelKeys(data []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("want a JSON object, got %v", tok)
	}
	var keys []string
	for dec.More() {
		tok, err = dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("want an object key, got %v", tok)
		}
		keys = append(keys, key)
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// vectorCanonicalJSON re-encodes a document so two documents are compared by the values they
// carry rather than by their indentation.
func vectorCanonicalJSON(t *testing.T, where string, data []byte) []byte {
	t.Helper()
	doc, err := vectorDecodeConfig(data)
	if err != nil {
		t.Fatalf("Setup: decoding %s: %v", where, err)
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Setup: json.Marshal(%s): %v", where, err)
	}
	return out
}

func vectorCompilePattern(t *testing.T, schemaPath, pattern string) *regexp.Regexp {
	t.Helper()
	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("Setup: regexp.Compile(schema[%s].pattern = %q): %v", schemaPath, pattern, err)
	}
	return re
}

// vectorPatternDeclares reports whether one of an object's patternProperties keys accepts name.
func vectorPatternDeclares(t *testing.T, schemaPath string, patternProps map[string]any, name string) bool {
	t.Helper()
	for _, pattern := range slices.Sorted(maps.Keys(patternProps)) {
		if vectorCompilePattern(t, schemaPath, pattern).MatchString(name) {
			return true
		}
	}
	return false
}

// vectorCheckAgainstSchema reports every problem vectorSchemaProblems finds in one document.
func vectorCheckAgainstSchema(t *testing.T, index vectorSchemaIndex, where, at, schemaPath string, value any) {
	t.Helper()
	for _, problem := range vectorSchemaProblems(t, index, where, at, schemaPath, value) {
		t.Error(problem)
	}
}

// vectorSchemaProblems walks one document value against the subschema walkSchema indexed at
// schemaPath, listing every key config.schema.json does not declare, every required key the
// document omits and every string a declared pattern or enumeration refuses. A subschema that
// states its shapes under oneOf admits the value when exactly one of its branches does. at is the
// path of value inside the document and where names the document. It returns the problems rather
// than reporting them, so a planted document drives the same walk the published vectors are
// checked with; a schema whose pattern does not compile is a setup failure of this suite instead.
func vectorSchemaProblems(t *testing.T, index vectorSchemaIndex, where, at, schemaPath string, value any) []string {
	t.Helper()
	entry, declared := index[schemaPath]
	if !declared || entry.node == nil {
		return []string{fmt.Sprintf("%s: %s reaches %s, which %s does not declare", where, at, schemaPath, configSchemaPath)}
	}
	if branches := len(branchesOf(entry.node)); branches > 0 {
		return vectorBranchProblems(t, index, where, at, schemaPath, branches, value)
	}
	if want, _ := entry.node["type"].(string); want != "" && vectorJSONType(value) != want && (want != "number" || vectorJSONType(value) != "integer") {
		return []string{fmt.Sprintf("%s: %s is a JSON %s, want the %s schema[%s].type names", where, at, vectorJSONType(value), want, schemaPath)}
	}
	var out []string
	if text, isText := value.(string); isText {
		if pattern, _ := entry.node["pattern"].(string); pattern != "" {
			if !vectorCompilePattern(t, schemaPath, pattern).MatchString(text) {
				out = append(out, fmt.Sprintf("%s: %s = %q, want a value matching schema[%s].pattern = %q", where, at, text, schemaPath, pattern))
			}
		}
		if enum := stringSlice(entry.node["enum"]); len(enum) > 0 && !slices.Contains(enum, text) {
			out = append(out, fmt.Sprintf("%s: %s = %q, want one of schema[%s].enum = %q", where, at, text, schemaPath, enum))
		}
	}
	switch v := value.(type) {
	case map[string]any:
		for _, name := range stringSlice(entry.node["required"]) {
			if _, present := v[name]; !present {
				out = append(out, fmt.Sprintf("%s: %s omits %q, want every key schema[%s].required names", where, at, name, schemaPath))
			}
		}
		props, _ := entry.node["properties"].(map[string]any)
		patternProps, _ := entry.node["patternProperties"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(v)) {
			if _, isProperty := props[name]; isProperty {
				out = append(out, vectorSchemaProblems(t, index, where, joinPath(at, name), joinPath(schemaPath, name), v[name])...)
				continue
			}
			if !vectorPatternDeclares(t, schemaPath, patternProps, name) {
				out = append(out, fmt.Sprintf("%s: %s names %q, which %s does not declare under %s", where, at, name, configSchemaPath, schemaPath))
				continue
			}
			out = append(out, vectorSchemaProblems(t, index, where, joinPath(at, name), joinPath(schemaPath, "<pattern>"), v[name])...)
		}
	case []any:
		for i, item := range v {
			out = append(out, vectorSchemaProblems(t, index, where, fmt.Sprintf("%s[%d]", at, i), joinPath(schemaPath, "<items>"), item)...)
		}
	}
	return out
}

// vectorJSONType names the JSON Schema type of one decoded value. A number decodes as
// float64 or as json.Number, and one with no fraction is an integer.
func vectorJSONType(value any) string {
	switch v := value.(type) {
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	case nil:
		return "null"
	case json.Number:
		if _, err := v.Int64(); err == nil {
			return "integer"
		}
		return "number"
	case float64:
		if v == float64(int64(v)) {
			return "integer"
		}
		return "number"
	}
	return fmt.Sprintf("%T", value)
}

// vectorBranchProblems walks one value against each branch of the oneOf at schemaPath and
// reports one problem unless exactly one branch admits it, which is what oneOf means: a value no
// branch admits carries no declared shape, and a value two branches admit carries no single one.
// The problem names what each refusing branch refused, so a planted value that misses its shape
// by one member says which member.
func vectorBranchProblems(t *testing.T, index vectorSchemaIndex, where, at, schemaPath string, branches int, value any) []string {
	t.Helper()
	admitted := 0
	var refusals []string
	for i := range branches {
		problems := vectorSchemaProblems(t, index, where, at, branchPath(schemaPath, i), value)
		if len(problems) == 0 {
			admitted++
			continue
		}
		for j, problem := range problems {
			problems[j] = strings.TrimPrefix(problem, where+": ")
		}
		refusals = append(refusals, fmt.Sprintf("schema[%s] refuses it: %s", branchPath(schemaPath, i), strings.Join(problems, "; ")))
	}
	if admitted == 1 {
		return nil
	}
	problem := fmt.Sprintf("%s: %s is admitted by %d of the %d shapes schema[%s].oneOf states, want exactly one", where, at, admitted, branches, schemaPath)
	if len(refusals) > 0 {
		problem += " (" + strings.Join(refusals, " | ") + ")"
	}
	return []string{problem}
}

// caseCovering returns the one case that names an aspect, failing the test when no case or more
// than one case names it.
func caseCovering(t *testing.T, aspect string) string {
	t.Helper()
	var dirs []string
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		if slices.Contains(loadVectorCase(t, dir).Covers, aspect) {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) != 1 {
		t.Fatalf("Setup: cases covering %q = %q, want exactly one", aspect, dirs)
	}
	return dirs[0]
}

func TestConfigVectorsCoverEveryAspectOnce(t *testing.T) {
	covered := map[string][]string{}
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		c := loadVectorCase(t, dir)
		t.Run(dir, func(t *testing.T) {
			if strings.TrimSpace(c.Name) == "" {
				t.Errorf("%s/%s/%s: name = %q, want a non-empty name", configVectorsDir, dir, vectorCaseFile, c.Name)
			}
			if strings.TrimSpace(c.Description) == "" {
				t.Errorf("%s/%s/%s: description = %q, want a sentence stating what the case establishes", configVectorsDir, dir, vectorCaseFile, c.Description)
			}
			if c.Pending != nil && strings.TrimSpace(*c.Pending) == "" {
				t.Errorf("%s/%s/%s: pending = %q, want absent or the reason no product implements the case yet", configVectorsDir, dir, vectorCaseFile, *c.Pending)
			}
			if len(c.Covers) == 0 {
				t.Errorf("%s/%s/%s: covers = %q, want at least one aspect", configVectorsDir, dir, vectorCaseFile, c.Covers)
			}
			if c.Products != nil && (len(c.Products) == 0 || len(slices.Compact(slices.Sorted(slices.Values(c.Products)))) != len(c.Products)) {
				t.Errorf("%s/%s/%s: products = %q, want absent or distinct products", configVectorsDir, dir, vectorCaseFile, c.Products)
			}
			for _, product := range c.Products {
				if !slices.Contains(vectorProducts(), product) {
					t.Errorf("%s/%s/%s: products names %q, want one of %q", configVectorsDir, dir, vectorCaseFile, product, vectorProducts())
				}
			}
			for _, aspect := range c.Covers {
				if !slices.Contains(configVectorAspects, aspect) {
					t.Errorf("%s/%s/%s: covers names %q, want one of %q", configVectorsDir, dir, vectorCaseFile, aspect, configVectorAspects)
				}
			}
		})
		for _, aspect := range c.Covers {
			covered[aspect] = append(covered[aspect], dir)
		}
	}
	for _, aspect := range configVectorAspects {
		if len(covered[aspect]) == 0 {
			t.Errorf("cases covering %q = none, want at least one under %s", aspect, configVectorsDir)
		}
	}
}

func TestConfigVectorCasesCarryOneOutcome(t *testing.T) {
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		t.Run(dir, func(t *testing.T) {
			entries, err := fs.ReadDir(contract.Vectors(), configVectorsDir+"/"+dir)
			if err != nil {
				t.Fatalf("Setup: fs.ReadDir(Vectors, %q): %v", configVectorsDir+"/"+dir, err)
			}
			for _, entry := range entries {
				if !slices.Contains(vectorCaseFiles, entry.Name()) {
					t.Errorf("%s/%s holds %q, want only %q", configVectorsDir, dir, entry.Name(), vectorCaseFiles)
				}
			}
			_, resolved := readVectorFile(t, dir, vectorExpectedFile)
			_, refused := readVectorFile(t, dir, vectorErrorFile)
			if resolved == refused {
				t.Errorf("%s/%s holds %s = %t and %s = %t, want exactly one of them", configVectorsDir, dir, vectorExpectedFile, resolved, vectorErrorFile, refused)
			}
			if _, ok := readVectorFile(t, dir, vectorRepositoryFile); !ok {
				if _, central := readVectorFile(t, dir, vectorCentralFile); !central {
					t.Errorf("%s/%s holds neither %s nor %s, want at least one input document", configVectorsDir, dir, vectorRepositoryFile, vectorCentralFile)
				}
			}
		})
	}
}

func TestConfigVectorDocumentsDecodeAsOneObject(t *testing.T) {
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		t.Run(dir, func(t *testing.T) {
			for _, name := range append(slices.Clone(vectorConfigFiles), vectorFlagsFile) {
				data, ok := readVectorFile(t, dir, name)
				if !ok {
					continue
				}
				if _, err := vectorDecodeConfig(data); err != nil {
					t.Errorf("decoding %s/%s/%s: %v, want one JSON object", configVectorsDir, dir, name, err)
				}
			}
		})
	}
}

func TestConfigVectorExpectationsNameOnlyDeclaredKeys(t *testing.T) {
	index := newVectorSchemaIndex(t)
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		data, ok := readVectorFile(t, dir, vectorExpectedFile)
		if !ok {
			continue
		}
		t.Run(dir, func(t *testing.T) {
			where := fmt.Sprintf("%s/%s/%s", configVectorsDir, dir, vectorExpectedFile)
			doc, err := vectorDecodeConfig(data)
			if err != nil {
				t.Fatalf("Setup: decoding %s: %v", where, err)
			}
			vectorCheckAgainstSchema(t, index, where, "root", "root", doc)
		})
	}
}

// vectorMissingKeys names every key config.schema.json declares that a resolved configuration
// omits: each key of the root and of every section of declared keys, a setting's value and the
// provenance object read as values.
func vectorMissingKeys(schema schemaNode, doc map[string]any, at string) []string {
	props, _ := schema["properties"].(map[string]any)
	var out []string
	for _, name := range slices.Sorted(maps.Keys(props)) {
		child, _ := props[name].(schemaNode)
		path := joinPath(at, name)
		value, present := doc[name]
		if !present {
			out = append(out, path)
			continue
		}
		section, isObject := value.(map[string]any)
		setting, _ := child["x-setting"].(bool)
		ignored, _ := child["x-ignored-by-resolution"].(bool)
		if isObject && !setting && !ignored {
			out = append(out, vectorMissingKeys(child, section, path)...)
		}
	}
	return out
}

// TestConfigVectorExpectationsNameEveryDeclaredKey pins the README's rule that a resolved
// configuration names every key the closed key list declares, so a key added to the schema
// without its resolved value in the published cases fails here.
func TestConfigVectorExpectationsNameEveryDeclaredKey(t *testing.T) {
	schema := loadConfigSchema(t)
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		data, ok := readVectorFile(t, dir, vectorExpectedFile)
		if !ok {
			continue
		}
		t.Run(dir, func(t *testing.T) {
			doc, err := vectorDecodeConfig(data)
			if err != nil {
				t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, vectorExpectedFile, err)
			}
			for _, missing := range vectorMissingKeys(schema, doc, "root") {
				t.Errorf("%s/%s/%s names no %s, want every key %s declares", configVectorsDir, dir, vectorExpectedFile, missing, configSchemaPath)
			}
		})
	}
}

func TestConfigVectorRefusalsNameATableCode(t *testing.T) {
	table := mustLoadExitCodes(t)
	codes := make([]int, 0, len(table.ExitCodes))
	for _, row := range table.ExitCodes {
		codes = append(codes, row.Code)
	}
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		data, ok := readVectorFile(t, dir, vectorErrorFile)
		if !ok {
			continue
		}
		t.Run(dir, func(t *testing.T) {
			where := fmt.Sprintf("%s/%s/%s", configVectorsDir, dir, vectorErrorFile)
			var refusal configVectorError
			if err := corpus.DecodeStrict(data, &refusal); err != nil {
				t.Fatalf("Setup: decoding %s: %v", where, err)
			}
			if !slices.Contains(codes, refusal.ExitCode) {
				t.Errorf("%s: exit_code = %d, want one of %v, the codes %s names", where, refusal.ExitCode, codes, exitCodesPath)
			}
			if strings.TrimSpace(refusal.Names) == "" {
				t.Errorf("%s: names = %q, want the key or field the message names", where, refusal.Names)
			}
		})
	}
}

// TestConfigVectorDuplicatedKeyCaseHoldsADuplicatedKey pins the input the case exists for: a
// document that names one key twice, which is the key the refusal names.
func TestConfigVectorDuplicatedKeyCaseHoldsADuplicatedKey(t *testing.T) {
	dir := caseCovering(t, "duplicated-key")
	where := fmt.Sprintf("%s/%s/%s", configVectorsDir, dir, vectorRepositoryFile)
	data, ok := readVectorFile(t, dir, vectorRepositoryFile)
	if !ok {
		t.Fatalf("Setup: %s is absent, want the duplicated key in the repository configuration", where)
	}
	keys, err := vectorTopLevelKeys(data)
	if err != nil {
		t.Fatalf("Setup: vectorTopLevelKeys(%s): %v", where, err)
	}
	counts := map[string]int{}
	for _, key := range keys {
		counts[key]++
	}
	var repeated []string
	for _, key := range slices.Sorted(maps.Keys(counts)) {
		if counts[key] > 1 {
			repeated = append(repeated, key)
		}
	}
	if len(repeated) != 1 {
		t.Fatalf("%s top-level keys = %q, want exactly one of them written twice", where, keys)
	}
	names := refusalNames(t, dir)
	if repeated[0] != names {
		t.Errorf("%s writes %q twice while the refusal names %q, want the refusal to name the duplicated key", where, repeated[0], names)
	}
}

// TestConfigVectorQuotedKeyCaseHoldsADottedKey pins the input the case exists for: a document
// whose top-level key is a dotted setting path, which is the key the refusal names.
func TestConfigVectorQuotedKeyCaseHoldsADottedKey(t *testing.T) {
	dir := caseCovering(t, "quoted-key-with-a-dot")
	where := fmt.Sprintf("%s/%s/%s", configVectorsDir, dir, vectorRepositoryFile)
	data, ok := readVectorFile(t, dir, vectorRepositoryFile)
	if !ok {
		t.Fatalf("Setup: %s is absent, want the dotted key in the repository configuration", where)
	}
	keys, err := vectorTopLevelKeys(data)
	if err != nil {
		t.Fatalf("Setup: vectorTopLevelKeys(%s): %v", where, err)
	}
	var dotted []string
	for _, key := range keys {
		if strings.Contains(key, ".") {
			dotted = append(dotted, key)
		}
	}
	if len(dotted) != 1 {
		t.Fatalf("%s top-level keys = %q, want exactly one of them spelled with a dot", where, keys)
	}
	if names := refusalNames(t, dir); dotted[0] != names {
		t.Errorf("%s spells %q at the top level while the refusal names %q, want the refusal to name that key", where, dotted[0], names)
	}
}

// TestConfigVectorIntegerCaseHoldsANonIntegerSpelling pins the input the case exists for: the
// key its refusal names is an integer key of the schema, and the case writes it as a number with a
// fraction or an exponent.
func TestConfigVectorIntegerCaseHoldsANonIntegerSpelling(t *testing.T) {
	dir := caseCovering(t, "integer-written-with-a-fraction")
	names := refusalNames(t, dir)
	section, key, ok := strings.Cut(names, ".")
	if !ok {
		t.Fatalf("Setup: the refusal names %q, want a dotted path to one key", names)
	}
	if typ := lookupKey(t, walkSchema(loadConfigSchema(t)), names).node["type"]; typ != "integer" {
		t.Fatalf("schema[%s].type = %v, want an integer key", names, typ)
	}
	data, ok := readVectorFile(t, dir, vectorRepositoryFile)
	if !ok {
		t.Fatalf("Setup: %s/%s/%s is absent, want the spelling the refusal is about", configVectorsDir, dir, vectorRepositoryFile)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc map[string]map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, vectorRepositoryFile, err)
	}
	spelled, _ := doc[section][key].(json.Number)
	if !strings.ContainsAny(spelled.String(), ".eE") {
		t.Errorf("%s/%s/%s writes %s as %q, want a number with a fraction or an exponent", configVectorsDir, dir, vectorRepositoryFile, names, spelled)
	}
}

// TestConfigVectorNullCaseHoldsANullAtAKeyWithADefault pins the input the case exists for: the
// key its refusal names declares a default, so a decoder that reads null as an absent key resolves
// the default instead of refusing, and the case writes that key as null.
func TestConfigVectorNullCaseHoldsANullAtAKeyWithADefault(t *testing.T) {
	dir := caseCovering(t, "member-written-as-null")
	names := refusalNames(t, dir)
	section, key, ok := strings.Cut(names, ".")
	if !ok {
		t.Fatalf("Setup: the refusal names %q, want a dotted path to one key", names)
	}
	node := lookupKey(t, walkSchema(loadConfigSchema(t)), names).node
	if _, ok := node["default"]; !ok {
		t.Errorf("schema[%s] declares no default, want a key whose absence resolves to one", names)
	}
	data, ok := readVectorFile(t, dir, vectorRepositoryFile)
	if !ok {
		t.Fatalf("Setup: %s/%s/%s is absent, want the null the refusal is about", configVectorsDir, dir, vectorRepositoryFile)
	}
	var doc map[string]map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, vectorRepositoryFile, err)
	}
	if got, present := doc[section][key]; !present || string(got) != "null" {
		t.Errorf("%s/%s/%s writes %s as %q (present %t), want null", configVectorsDir, dir, vectorRepositoryFile, names, got, present)
	}
}

// TestConfigVectorComponentExtensionCaseHoldsAnExtensionThePatternRefuses pins the input the
// case exists for: the refusal names one entry of an array whose items carry a pattern, and the
// case writes that key with exactly one element the pattern refuses, the entry named, so only
// the pattern refuses the document.
func TestConfigVectorComponentExtensionCaseHoldsAnExtensionThePatternRefuses(t *testing.T) {
	dir := caseCovering(t, "component-extension-without-a-full-stop")
	entry := regexp.MustCompile(`^([a-z_]+\.[a-z_]+)\[([0-9]+)\]$`).FindStringSubmatch(refusalNames(t, dir))
	if entry == nil {
		t.Fatalf("Setup: the refusal names %q, want one entry of a key, as key[index]", refusalNames(t, dir))
	}
	names, index := entry[1], entry[2]
	section, key, _ := strings.Cut(names, ".")
	items, _ := lookupKey(t, walkSchema(loadConfigSchema(t)), names).node["items"].(map[string]any)
	pattern, _ := items["pattern"].(string)
	if pattern == "" {
		t.Fatalf("schema[%s].items.pattern is absent, want a key whose elements a pattern constrains", names)
	}
	shape := regexp.MustCompile(pattern)
	data, ok := readVectorFile(t, dir, vectorRepositoryFile)
	if !ok {
		t.Fatalf("Setup: %s/%s/%s is absent, want the value the refusal is about", configVectorsDir, dir, vectorRepositoryFile)
	}
	var doc map[string]map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, vectorRepositoryFile, err)
	}
	var written []string
	if err := json.Unmarshal(doc[section][key], &written); err != nil {
		t.Fatalf("Setup: decoding %s in %s/%s/%s: %v", names, configVectorsDir, dir, vectorRepositoryFile, err)
	}
	var refused []string
	for i, element := range written {
		if !shape.MatchString(element) {
			refused = append(refused, strconv.Itoa(i))
		}
	}
	if len(refused) != 1 || refused[0] != index {
		t.Errorf("%s/%s/%s writes %s as %q, of which the entries %q the pattern %q refuses, want exactly one refused entry, the entry %s the refusal names", configVectorsDir, dir, vectorRepositoryFile, names, written, refused, pattern, index)
	}
}

// TestConfigVectorProviderSchemaRowCasesAreRefusedByTheSchema pins the input each case exists
// for: a provider entry whose first refusal by the published configuration schema is at the value
// the refusal names.
func TestConfigVectorProviderSchemaRowCasesAreRefusedByTheSchema(t *testing.T) {
	for aspect, pointer := range map[string]string{
		"provider-claims-schema-language-refused":       "/providers/analyzers/0/languages/0",
		"provider-named-like-in-process-reader-refused": "/providers/analyzers/0/name",
	} {
		t.Run(aspect, func(t *testing.T) {
			dir := caseCovering(t, aspect)
			data, ok := readVectorFile(t, dir, vectorRepositoryFile)
			if !ok {
				t.Fatalf("Setup: %s/%s/%s is absent", configVectorsDir, dir, vectorRepositoryFile)
			}
			schema, err := document.Compile(contract.FS, "contract/config.schema.json")
			if err != nil {
				t.Fatalf("Setup: compile the configuration schema: %v", err)
			}
			value, err := document.Decode(data)
			if err != nil {
				t.Fatalf("Setup: decode %s: %v", dir, err)
			}
			if got := schema.FirstRefusal(value); got == nil || got.Pointer != pointer {
				t.Errorf("FirstRefusal(%s) = %v, want a refusal at %q", dir, got, pointer)
			}
		})
	}
}

// TestConfigVectorProviderNameCaseHoldsOneNameTwice pins the input the case exists for: a
// provider list the schema admits whose entries repeat one name, so only the unique-name rule
// refuses it, and a refusal naming the entry that repeats the name.
func TestConfigVectorProviderNameCaseHoldsOneNameTwice(t *testing.T) {
	dir := caseCovering(t, "provider-name-duplicated")
	where := fmt.Sprintf("%s/%s/%s", configVectorsDir, dir, vectorRepositoryFile)
	data, ok := readVectorFile(t, dir, vectorRepositoryFile)
	if !ok {
		t.Fatalf("Setup: %s is absent, want the provider list in the repository configuration", where)
	}
	doc, err := vectorDecodeConfig(data)
	if err != nil {
		t.Fatalf("Setup: decoding %s: %v", where, err)
	}
	if problems := vectorSchemaProblems(t, newVectorSchemaIndex(t), where, "root", "root", doc); len(problems) != 0 {
		t.Errorf("vectorSchemaProblems(%s) = %q, want a document the schema admits", where, problems)
	}
	providers, _ := doc["providers"].(map[string]any)
	entries, _ := providers["analyzers"].([]any)
	var listed []string
	for _, entry := range entries {
		fields, _ := entry.(map[string]any)
		name, _ := fields["name"].(string)
		listed = append(listed, name)
	}
	var repeats []int
	for i, name := range listed {
		if slices.Contains(listed[:i], name) {
			repeats = append(repeats, i)
		}
	}
	if len(repeats) != 1 {
		t.Fatalf("%s lists the provider names %q, want exactly one entry repeating an earlier name", where, listed)
	}
	if got, want := refusalNames(t, dir), fmt.Sprintf("providers.analyzers[%d].name", repeats[0]); got != want {
		t.Errorf("the refusal names %q, want %q, the entry that repeats a name", got, want)
	}
}

// refusalNames reads the key a case's refusal names.
func refusalNames(t *testing.T, dir string) string {
	t.Helper()
	where := fmt.Sprintf("%s/%s/%s", configVectorsDir, dir, vectorErrorFile)
	data, ok := readVectorFile(t, dir, vectorErrorFile)
	if !ok {
		t.Fatalf("Setup: %s is absent, want a refused case to name its exit code", where)
	}
	var refusal configVectorError
	if err := corpus.DecodeStrict(data, &refusal); err != nil {
		t.Fatalf("Setup: decoding %s: %v", where, err)
	}
	return refusal.Names
}

// TestConfigVectorRoundTripResolvesToItself pins the round trip: the case reads the resolved
// configuration of the provenance case back as a repository configuration and resolves to that
// same document, so a resolved configuration is valid input under the closed key list.
func TestConfigVectorRoundTripResolvesToItself(t *testing.T) {
	source := caseCovering(t, "provenance-on-input")
	roundTrip := caseCovering(t, "resolved-configuration-round-trip")
	resolved, ok := readVectorFile(t, source, vectorExpectedFile)
	if !ok {
		t.Fatalf("Setup: %s/%s/%s is absent, want the resolved configuration the round trip reads", configVectorsDir, source, vectorExpectedFile)
	}
	want := vectorCanonicalJSON(t, source+"/"+vectorExpectedFile, resolved)
	for _, name := range []string{vectorRepositoryFile, vectorExpectedFile} {
		where := fmt.Sprintf("%s/%s/%s", configVectorsDir, roundTrip, name)
		data, present := readVectorFile(t, roundTrip, name)
		if !present {
			t.Fatalf("Setup: %s is absent, want the round trip to hold it", where)
		}
		got := vectorCanonicalJSON(t, roundTrip+"/"+name, data)
		if bytes.Equal(got, want) {
			continue
		}
		for _, key := range vectorDifferingKeys(t, "root", got, want) {
			t.Errorf("%s: %s = %s, want %s, the value %s/%s/%s carries", where, key.path, key.got, key.want, configVectorsDir, source, vectorExpectedFile)
		}
	}
}

// vectorKeyDifference is one key on which two documents disagree.
type vectorKeyDifference struct {
	path string
	got  string
	want string
}

// vectorDifferingKeys lists the keys on which two canonical documents disagree, descending into
// an object both sides carry, so a failure names the keys rather than printing both documents.
func vectorDifferingKeys(t *testing.T, at string, got, want []byte) []vectorKeyDifference {
	t.Helper()
	gotDoc, wantDoc := map[string]json.RawMessage{}, map[string]json.RawMessage{}
	for _, side := range []struct {
		data []byte
		into *map[string]json.RawMessage
	}{{got, &gotDoc}, {want, &wantDoc}} {
		if err := json.Unmarshal(side.data, side.into); err != nil {
			t.Fatalf("Setup: json.Unmarshal(%s): %v", side.data, err)
		}
	}
	names := slices.Sorted(maps.Keys(gotDoc))
	for _, name := range slices.Sorted(maps.Keys(wantDoc)) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	var out []vectorKeyDifference
	for _, name := range names {
		gotValue, wantValue := gotDoc[name], wantDoc[name]
		if string(gotValue) == string(wantValue) {
			continue
		}
		path := joinPath(at, name)
		if vectorIsObject(gotValue) && vectorIsObject(wantValue) {
			out = append(out, vectorDifferingKeys(t, path, gotValue, wantValue)...)
			continue
		}
		out = append(out, vectorKeyDifference{
			path: path,
			got:  vectorValueOrAbsent(gotDoc, name),
			want: vectorValueOrAbsent(wantDoc, name),
		})
	}
	return out
}

// vectorIsObject reports whether a raw value is a JSON object.
func vectorIsObject(value json.RawMessage) bool {
	trimmed := bytes.TrimSpace(value)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func vectorValueOrAbsent(doc map[string]json.RawMessage, name string) string {
	value, present := doc[name]
	if !present {
		return "absent"
	}
	return string(value)
}

// plantedVectorConfiguration is a resolved configuration in memory, valid under the closed key
// list, so the walk over an expected resolved configuration is exercised in the accepting
// direction on a document this file owns and in the refusing direction on a planted copy of it.
// Its matrix holds one entry of each shape a configuration takes.
const plantedVectorConfiguration = `{"contract_version": "1.0.0", "target": {"kind": "library"}, ` +
	`"analysis": {"languages": ["go", "ts"], "min_confidence": "probable", "generated_files": "exclude", ` +
	`"configurations": [{"id": "linux-amd64", "os": "linux", "arch": "amd64", "tags": []}, ` +
	`{"id": "tsconfig.json", "project": "tsconfig.json"}]}, ` +
	`"severity": {"DS1501": "warn", "DS14": "allow"}, ` +
	`"reporters": {"formats": ["text"], "sort": "size", "fail_on": "deny"}}`

func TestVectorSchemaProblemsAcceptsAResolvedConfiguration(t *testing.T) {
	index := newVectorSchemaIndex(t)
	doc, err := vectorDecodeConfig([]byte(plantedVectorConfiguration))
	if err != nil {
		t.Fatalf("Setup: decoding the planted configuration: %v", err)
	}
	for _, problem := range vectorSchemaProblems(t, index, "planted", "root", "root", doc) {
		t.Errorf("vectorSchemaProblems(a valid resolved configuration) reports %q, want no problem", problem)
	}
}

// TestVectorSchemaProblemsRefuses plants one violation per arm of the walk, so each arm is known to
// fire rather than only known to stay silent on documents that are already correct.
func TestVectorSchemaProblemsRefuses(t *testing.T) {
	cases := []struct {
		name    string
		old     string
		planted string
		wantMsg string
	}{
		{
			name:    "a_key_the_schema_does_not_declare",
			old:     `"target": {"kind": "library"}`,
			planted: `"target": {"kind": "library"}, "analyzers": ["deadset-go"]`,
			wantMsg: `root names "analyzers", which contract/config.schema.json does not declare under root`,
		},
		{
			name:    "a_nested_key_the_schema_does_not_declare",
			old:     `"min_confidence": "probable"`,
			planted: `"min_confidence": "probable", "sort": "size"`,
			wantMsg: `analysis names "sort", which contract/config.schema.json does not declare under analysis`,
		},
		{
			name:    "a_required_key_the_document_omits",
			old:     `"target": {"kind": "library"}`,
			planted: `"target": {}`,
			wantMsg: `target omits "kind", want every key schema[target].required names`,
		},
		{
			name:    "a_value_outside_the_enumeration",
			old:     `"min_confidence": "probable"`,
			planted: `"min_confidence": "likely"`,
			wantMsg: `analysis.min_confidence = "likely", want one of schema[analysis.min_confidence].enum`,
		},
		{
			name:    "a_target_kind_outside_both_shapes",
			old:     `"target": {"kind": "library"}`,
			planted: `"target": {"kind": "framework"}`,
			wantMsg: `schema[target.kind.<oneOf.0>] refuses it: target.kind = "framework", want one of schema[target.kind.<oneOf.0>].enum`,
		},
		{
			name:    "a_target_kind_naming_one_language",
			old:     `"target": {"kind": "library"}`,
			planted: `"target": {"kind": {"go": "library"}}`,
			wantMsg: `schema[target.kind.<oneOf.1>] refuses it: target.kind omits "ts"`,
		},
		{
			name:    "a_value_of_another_type",
			old:     `"target": {"kind": "library"}`,
			planted: `"target": {"kind": "library"}, "consumers": {"complete": "yes"}`,
			wantMsg: `consumers.complete is a JSON string, want the boolean schema[consumers.complete].type names`,
		},
		{
			name:    "a_severity_key_the_code_pattern_refuses",
			old:     `"DS1501": "warn"`,
			planted: `"ds1101": "warn"`,
			wantMsg: `severity names "ds1101", which contract/config.schema.json does not declare under severity`,
		},
		{
			name:    "an_array_entry_the_enumeration_refuses",
			old:     `"languages": ["go", "ts"]`,
			planted: `"languages": ["go", "gopher"]`,
			wantMsg: `analysis.languages[1] = "gopher", want one of schema[analysis.languages.<items>].enum`,
		},
		{
			name:    "a_configuration_carrying_both_shapes",
			old:     `{"id": "tsconfig.json", "project": "tsconfig.json"}`,
			planted: `{"id": "tsconfig.json", "project": "tsconfig.json", "os": "linux", "arch": "amd64"}`,
			wantMsg: `analysis.configurations[1] is admitted by 0 of the 2 shapes schema[analysis.configurations.<items>].oneOf states, want exactly one`,
		},
		{
			name:    "a_configuration_misspelling_its_project",
			old:     `{"id": "tsconfig.json", "project": "tsconfig.json"}`,
			planted: `{"id": "tsconfig.json", "projet": "tsconfig.json"}`,
			wantMsg: `schema[analysis.configurations.<items>.<oneOf.1>] refuses it: analysis.configurations[1] omits "project"`,
		},
		{
			name:    "a_project_leading_out_of_the_target_root",
			old:     `"project": "tsconfig.json"`,
			planted: `"project": "../tsconfig.json"`,
			wantMsg: `analysis.configurations[1].project = "../tsconfig.json", want a value matching schema[analysis.configurations.<items>.<oneOf.1>.project].pattern`,
		},
	}
	index := newVectorSchemaIndex(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(plantedVectorConfiguration, tc.old) {
				t.Fatalf("Setup: the planted configuration does not hold %q", tc.old)
			}
			doc, err := vectorDecodeConfig([]byte(strings.Replace(plantedVectorConfiguration, tc.old, tc.planted, 1)))
			if err != nil {
				t.Fatalf("Setup: decoding the planted configuration: %v", err)
			}
			problems := vectorSchemaProblems(t, index, "planted", "root", "root", doc)
			if !slices.ContainsFunc(problems, func(problem string) bool { return strings.Contains(problem, tc.wantMsg) }) {
				t.Errorf("vectorSchemaProblems(planted with %s) = %q, want a problem containing %q", tc.name, problems, tc.wantMsg)
			}
		})
	}
}

// TestConfigVectorDefaultsAreTheSchemaDefaults holds every setting a resolved configuration
// attributes to the default to the default config.schema.json declares for it, so a default the
// schema moves cannot leave a case resolving to the old one.
func TestConfigVectorDefaultsAreTheSchemaDefaults(t *testing.T) {
	index := newVectorSchemaIndex(t)
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		data, ok := readVectorFile(t, dir, vectorExpectedFile)
		if !ok {
			continue
		}
		t.Run(dir, func(t *testing.T) {
			doc, err := vectorDecodeConfig(data)
			if err != nil {
				t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, vectorExpectedFile, err)
			}
			provenance, _ := doc["provenance"].(map[string]any)
			for _, setting := range slices.Sorted(maps.Keys(provenance)) {
				key, declared := index[setting]
				want, hasDefault := key.node["default"]
				if provenance[setting] != "default" || !declared || !hasDefault {
					continue
				}
				got := vectorValueAt(doc, setting)
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s/%s/%s %s = %v, provenance default, want the schema's default %v", configVectorsDir, dir, vectorExpectedFile, setting, got, want)
				}
			}
		})
	}
}

// vectorValueAt reads the value a dotted setting path names in a resolved configuration.
func vectorValueAt(doc map[string]any, setting string) any {
	var at any = doc
	for name := range strings.SplitSeq(setting, ".") {
		object, ok := at.(map[string]any)
		if !ok {
			return nil
		}
		at = object[name]
	}
	return at
}

// targetKindRefusal is the path a refusal of one written target.kind names, as the key's
// description in config.schema.json orders the faults, or "" where the value is admitted.
func targetKindRefusal(raw json.RawMessage, languages, kinds []string) (string, error) {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		if slices.Contains(kinds, one) {
			return "", nil
		}
		return "target.kind", nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if open, err := decoder.Token(); err != nil || open != json.Delim('{') {
		return "target.kind", err
	}
	var written []string
	values := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return "", err
		}
		name, _ := token.(string)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return "", err
		}
		written, values[name] = append(written, name), value
	}
	for _, name := range written {
		if !slices.Contains(languages, name) {
			return "target.kind." + name, nil
		}
	}
	for _, language := range languages {
		if _, ok := values[language]; !ok {
			return "target.kind." + language, nil
		}
	}
	for _, language := range languages {
		var kind *string
		if json.Unmarshal(values[language], &kind) != nil || kind == nil || !slices.Contains(kinds, *kind) {
			return "target.kind." + language, nil
		}
	}
	return "", nil
}

// TestConfigVectorTargetKindCasesNameTheFaultTheKeyOrders holds every case writing a target
// kind to the order the key states: a case resolving it writes only admitted values, and a
// case refusing it on that key names the first fault of its highest-ranked source.
func TestConfigVectorTargetKindCasesNameTheFaultTheKeyOrders(t *testing.T) {
	kinds := []string{"application", "library"}
	languages := targetKindLanguages()
	checked := 0
	for _, dir := range vectorCaseDirs(t, contract.Vectors(), "config") {
		var refusal configVectorError
		if data, refused := readVectorFile(t, dir, vectorErrorFile); refused {
			if err := corpus.DecodeStrict(data, &refusal); err != nil {
				t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, vectorErrorFile, err)
			}
			if !strings.HasPrefix(refusal.Names, "target.kind") {
				continue
			}
		}
		for _, source := range []string{vectorRepositoryFile, vectorCentralFile} {
			data, ok := readVectorFile(t, dir, source)
			if !ok {
				continue
			}
			var doc struct {
				Target struct {
					Kind json.RawMessage `json:"kind"`
				} `json:"target"`
			}
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatalf("Setup: decoding %s/%s/%s: %v", configVectorsDir, dir, source, err)
			}
			if doc.Target.Kind == nil {
				continue
			}
			got, err := targetKindRefusal(doc.Target.Kind, languages, kinds)
			if err != nil {
				t.Fatalf("Setup: reading %s/%s/%s target.kind: %v", configVectorsDir, dir, source, err)
			}
			if got != refusal.Names {
				t.Errorf("%s/%s/%s target.kind %s is refused naming %q, want %q as the case states", configVectorsDir, dir, source, doc.Target.Kind, got, refusal.Names)
			}
			checked++
			break
		}
	}
	if checked == 0 {
		t.Error("cases writing a target kind = 0, want every case that writes one checked")
	}
}

// targetKindLanguages are the languages whose contract/languages.json row takes a
// target kind, in the registry's order.
func targetKindLanguages() []string {
	var languages []string
	for _, row := range vocab.LanguageRows() {
		if row.TakesTargetKind {
			languages = append(languages, string(row.Language))
		}
	}
	return languages
}

// vectorProducts are the products a case may name: the orchestrator and the
// analyzer of every language contract/languages.json runs as a process.
func vectorProducts() []string {
	products := []string{"deadset"}
	for _, row := range vocab.LanguageRows() {
		if row.Runner == "process" {
			products = append(products, row.Analyzer)
		}
	}
	return products
}
