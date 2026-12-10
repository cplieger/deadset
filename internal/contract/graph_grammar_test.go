package contract_test

import (
	"slices"
	"strings"
	"testing"
)

const (
	graphPagePath    = "contract/grammar/graph.md"
	boundaryPagePath = "contract/grammar/boundary.md"
	graphSchemaPath  = "contract/graph.schema.json"
)

// tableRows reads the rows of every markdown table in a section as their cells,
// the header and separator rows left out.
func tableRows(section string) [][]string {
	var rows [][]string
	header := true
	for line := range strings.SplitSeq(section, "\n") {
		if !strings.HasPrefix(line, "|") {
			header = true
			continue
		}
		if header || strings.Trim(line, "|-: ") == "" {
			header = false
			continue
		}
		var cells []string
		for cell := range strings.SplitSeq(strings.Trim(line, "|"), "|") {
			cells = append(cells, strings.TrimSpace(cell))
		}
		rows = append(rows, cells)
	}
	return rows
}

// ticked is the backticked words of a cell, in order.
func ticked(cell string) []string {
	parts := strings.Split(cell, "`")
	var out []string
	for i := 1; i < len(parts); i += 2 {
		out = append(out, parts[i])
	}
	return out
}

func enumOf(t *testing.T, schema map[string]any, path ...string) []string {
	t.Helper()
	var node any = schema
	for _, p := range path {
		switch n := node.(type) {
		case map[string]any:
			node = n[p]
		case []any:
			i := int(p[0] - '0')
			node = n[i]
		}
	}
	values, ok := node.(map[string]any)["enum"].([]any)
	if !ok {
		t.Fatalf("Setup: %s has no enum at %v", graphSchemaPath, path)
	}
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = v.(string)
	}
	return out
}

// TestGraphPageGivesEveryKindItsCondition ties graph.md "Conditions" to
// kinds.json and graph.schema.json: one row per live code, the host deciding
// exactly the codes whose subject is a record, and every other row a
// conjunction of predicates the schema declares and the page defines.
func TestGraphPageGivesEveryKindItsCondition(t *testing.T) {
	page := grammarPage(t, graphPagePath)
	rows := tableRows(pageSection(t, page, "## Conditions"))
	schema := decodeContractSchema(t, graphSchemaPath)
	ops := enumOf(t, schema, "$defs", "record-candidate", "properties", "condition", "items", "properties", "op")

	var defined []string
	conditions := map[string][]string{}
	var order []string
	for _, row := range rows {
		if len(row) != 2 {
			t.Fatalf("%s Conditions row %v has %d cells, want 2", graphPagePath, row, len(row))
		}
		if strings.HasPrefix(row[0], "DS") {
			if _, dup := conditions[row[0]]; dup {
				t.Errorf("%s gives %s two rows", graphPagePath, row[0])
			}
			order = append(order, row[0])
			conditions[row[0]] = ticked(row[1])
			if row[1] == "host" {
				conditions[row[0]] = nil
			}
			continue
		}
		defined = append(defined, ticked(row[0])...)
	}
	if !slices.Equal(defined, ops) {
		t.Errorf("%s defines the predicates %v, %s declares %v", graphPagePath, defined, graphSchemaPath, ops)
	}

	var codes []string
	for _, kind := range loadKinds(t).Kinds {
		codes = append(codes, kind.Code)
		conj, ok := conditions[kind.Code]
		switch {
		case !ok:
			t.Errorf("%s has no condition for %s", graphPagePath, kind.Code)
		case kind.Subject == "record" && conj != nil:
			t.Errorf("%s gives %s the conjunction %v; a record code is decided by the host", graphPagePath, kind.Code, conj)
		case kind.Subject != "record" && len(conj) == 0:
			t.Errorf("%s leaves %s to the host; only a record code is", graphPagePath, kind.Code)
		}
		for _, op := range conj {
			if !slices.Contains(ops, op) {
				t.Errorf("%s gives %s the predicate %q, which %s does not declare", graphPagePath, kind.Code, op, graphSchemaPath)
			}
		}
	}
	if !slices.Equal(order, codes) {
		t.Errorf("%s lists the codes %v, want kinds.json's %v in its order", graphPagePath, order, codes)
	}
}

// TestGraphPagesNameTheSchemaVocabularies ties the facts of graph.md and the
// roles of boundary.md to the enums of graph.schema.json.
func TestGraphPagesNameTheSchemaVocabularies(t *testing.T) {
	schema := decodeContractSchema(t, graphSchemaPath)
	first := func(page, heading string) []string {
		var out []string
		for _, row := range tableRows(pageSection(t, grammarPage(t, page), heading)) {
			out = append(out, ticked(row[0])...)
		}
		return out
	}
	if got, want := first(graphPagePath, "## Facts"), enumOf(t, schema, "$defs", "fact"); !slices.Equal(got, want) {
		t.Errorf("%s Facts lists %v, %s declares %v", graphPagePath, got, graphSchemaPath, want)
	}
	roles := enumOf(t, schema, "$defs", "endpoint", "oneOf", "2", "properties", "boundary", "properties", "role")
	if got := first(boundaryPagePath, "## Roles"); !slices.Equal(got, roles) {
		t.Errorf("%s Roles lists %v, %s declares %v", boundaryPagePath, got, graphSchemaPath, roles)
	}
}
