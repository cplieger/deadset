package contract_test

import "testing"

const (
	censusSchemaPath = "contract/census.schema.json"
	censusExamples   = "census"
)

// TestCensusExamplesAreInstancesOfTheCensusSchema holds every published census to
// the schema.
func TestCensusExamplesAreInstancesOfTheCensusSchema(t *testing.T) {
	for _, file := range exampleFiles(t, censusExamples) {
		t.Run(exampleName(file), func(t *testing.T) {
			validateAgainst(t, censusSchemaPath, readExample(t, censusExamples, file))
		})
	}
}

// TestCensusSchemaIsClosedAndDescribed holds the census schema to the dialect and
// the closed key sets every published schema carries.
func TestCensusSchemaIsClosedAndDescribed(t *testing.T) {
	schema := decodeContractSchema(t, censusSchemaPath)
	if schema["$schema"] != reportSchemaDialect {
		t.Errorf("%s $schema = %v, want %q", censusSchemaPath, schema["$schema"], reportSchemaDialect)
	}
	if got := openObjects(schema, ""); len(got) != 0 {
		t.Errorf("openObjects(%s) = %v, want every object schema to close its key set", censusSchemaPath, got)
	}
	if got := undescribedProperties(schema, ""); len(got) != 0 {
		t.Errorf("undescribedProperties(%s) = %v, want a description on every property", censusSchemaPath, got)
	}
}

// A provenance names the path the run was handed, which may hold a carriage
// return or a line feed, so the census admits both: JSON escapes them, and the
// document stays one line per member.
func TestCensusAdmitsALineBreakInAPathItNames(t *testing.T) {
	validateAgainst(t, censusSchemaPath, []byte(`{
  "languages": [{"language": "go", "provenance": "central: /w/a\nb\r.json"}]
}`))
}

// TestGraphSchemaIsClosedAndDescribed holds the graph record schema to the
// dialect and the closed key sets every published schema carries.
func TestGraphSchemaIsClosedAndDescribed(t *testing.T) {
	const graphSchemaPath = "contract/graph.schema.json"
	schema := decodeContractSchema(t, graphSchemaPath)
	if schema["$schema"] != reportSchemaDialect {
		t.Errorf("%s $schema = %v, want %q", graphSchemaPath, schema["$schema"], reportSchemaDialect)
	}
	if got := openObjects(schema, ""); len(got) != 0 {
		t.Errorf("openObjects(%s) = %v, want every object schema to close its key set", graphSchemaPath, got)
	}
	if got := undescribedProperties(schema, ""); len(got) != 0 {
		t.Errorf("undescribedProperties(%s) = %v, want a description on every property", graphSchemaPath, got)
	}
}
