package findings

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// A message names its subject only where the name stands as a whole token after
// no article: a short name found inside another word, a member's own name found
// after its owner's dot, a name the sentence spells as one of its own nouns, or the
// article opening the sentence names nothing.
func TestCheckMessageFindsTheSubjectAsAWholeToken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, message string
		names         bool
	}{
		{"e", "parameter e of method Doc.Get is never read in the body", true},
		{"e", "parameter of method Doc.Get is never read in the body", false},
		{"Get", "parameter e of method Doc.Get is never read in the body", false},
		{"target", "exported field has no reference in the target and none from any loaded consumer", false},
		{"target", "exported field target has no reference in the target", true},
		{"payload.Hidden", "exported field payload.Hidden has no reference in the target", true},
		{"kindEnd", "remove the inline directive for DS1102 on go://example.com/app#kindEnd, which matches no current finding", true},
		{"x", "store to x in function f is never read", true},
		{"x_test.go", "no configuration of the build matrix compiles file x_test.go", true},
		{"a", "a parameter of method Doc.Get is never read in the body", false},
		{"an", "an exported field has no reference in the target", false},
		{"a", "parameter a of method Doc.Get is never read in the body", true},
		{"the", "exported field the has no reference in the target", true},
		// A subject named like an article is told from the article only where the
		// message opens: mid-sentence, "the target" and a store to a variable named
		// the read alike, so checkMessage accepts both.
		{"the", "exported field has no reference in the target", true},
		{"the", "store to the in function f is never read", true},
	} {
		found := &Finding{Code: vocab.UnusedExported, Symbol: Subject{Name: tc.name}, Message: tc.message}
		if err := checkMessage(found); (err == nil) != tc.names {
			t.Errorf("checkMessage(%q naming %q) = %v, want it to name the subject: %t", tc.message, tc.name, err, tc.names)
		}
	}
}

func TestEveryKindOfDeclarationMapsOntoTheContractsSubjectVocabulary(t *testing.T) {
	t.Parallel()
	const schemaPath = "contract/finding.schema.json"

	body, err := contract.FS.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("Setup: read %s from the contract: %v", schemaPath, err)
	}
	var schema struct {
		Properties struct {
			Symbol struct {
				Properties struct {
					Kind struct {
						Enum []string `json:"enum"`
					} `json:"kind"`
				} `json:"properties"`
			} `json:"symbol"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(body, &schema); err != nil {
		t.Fatalf("Setup: decode %s: %v", schemaPath, err)
	}
	vocabulary := schema.Properties.Symbol.Properties.Kind.Enum
	if len(vocabulary) == 0 {
		t.Fatalf("Setup: %s declares no subject vocabulary, so this test pins nothing", schemaPath)
	}

	for kind, word := range symbolKinds {
		if !slices.Contains(vocabulary, word) {
			t.Errorf("a %s declaration is reported as subject kind %q, which %s does not declare",
				kind, word, schemaPath)
		}
	}
	for kind := inventory.KindFunc; kind <= inventory.KindFile; kind++ {
		if kind == inventory.KindPackage {
			continue
		}
		if _, held := symbolKinds[kind]; !held {
			t.Errorf("a %s declaration maps onto no subject kind of %s, so a finding about one carries none",
				kind, schemaPath)
		}
	}
}

// emitters holds every live Go part and artifact code, the codes the graph
// sends per part or as dead nodes, and no other: the core decides every other
// code from the facts.
func TestEmittersHoldEveryGoPartAndArtifactCodeAndNoOther(t *testing.T) {
	t.Parallel()

	for _, row := range vocab.Kinds() {
		if !row.AppliesTo(vocab.Go) {
			continue
		}
		_, wired := emitters[row.Code]
		if want := partCode(row.Code) || artifactCode(row.Code); wired != want {
			t.Errorf("Emitters holds %s = %t, want %t: the front end emits exactly the part and artifact codes", row.Code, wired, want)
		}
	}
	for code := range emitters {
		if _, live := vocab.KindOf(code); !live {
			t.Errorf("the table registers an emitter under %s, which names no live kind", code)
		}
	}
}
