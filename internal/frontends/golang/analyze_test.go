package golang_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// consumedTree is a target library, one module that consumes it, and a scope
// document naming both. The consumer references one of the target's two exported
// declarations, so what the report says about the target is not what it says with
// the document unread.
func consumedTree(t *testing.T) string {
	t.Helper()

	return writeModule(t, map[string]string{
		"target/go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"target/lib.go": "// Package app exports one declaration a consumer references and one\n" +
			"// nothing references.\npackage app\n\n" +
			"// Used is what the consumer calls.\nfunc Used() string { return \"used\" }\n\n" +
			"// Forgotten is what nothing calls.\nfunc Forgotten() string { return \"forgotten\" }\n",
		"target/" + repositoryDocument: `{"target": {"kind": "library"}, "consumers": {"complete": true}}`,
		"consumer/go.mod": "module example.com/consumer\n\ngo 1.27.1\n\n" +
			"require example.com/app v0.0.0\n\nreplace example.com/app => ../target\n",
		"consumer/main.go": "// Command consumer references one exported declaration of the target.\npackage main\n\n" +
			"import \"example.com/app\"\n\nfunc main() {\n\tif app.Used() == \"\" {\n\t\tpanic(\"the target returned an empty string\")\n\t}\n}\n",
		"scope.json": `{
  "target": {"id": "example.com/app", "role": "target", "path": "target"},
  "consumers": [{"id": "example.com/consumer", "role": "consumer", "path": "consumer"}]
}
`,
	})
}

func TestAnalyzeReadsTheScopeDocumentTheInvocationNames(t *testing.T) {
	t.Parallel()
	dir := consumedTree(t)
	got := invokedIn(t, dir, "analyze", "--target=target", "--scope=scope.json", "--languages=go", "--formats=json")
	if want := contractExitCodes(t)["findings"]; got.code != want {
		t.Fatalf("analyze --scope=scope.json = %d, want %d\nstderr: %s", got.code, want, got.stderr)
	}

	envelope := mustDecode(t, "the report", []byte(got.stdout))
	if got := envelope.Consumers.Declared; got != 1 {
		t.Errorf("the report declares %d consumers, want 1 as the scope document names", got)
	}
	if got := len(envelope.Consumers.Loaded); got != 1 || envelope.Consumers.Loaded[0].ID != "example.com/consumer" {
		t.Errorf("the report lists %+v as loaded, want the one consumer the document names", envelope.Consumers.Loaded)
	}

	// The declaration the consumer references is live because the consumer was
	// loaded, so the one exported declaration reported is the other.
	var exported []string
	for i := range envelope.Findings {
		if envelope.Findings[i].Code == "DS1001" {
			exported = append(exported, envelope.Findings[i].Symbol.Ref)
		}
	}
	if want := []string{"go://example.com/app#Forgotten"}; !slices.Equal(exported, want) {
		t.Errorf("the report reports %v under DS1001, want %v: the consumer's reference holds the other live", exported, want)
	}
}

// testSupportAssertionModule is a module whose test-support package, a package only
// tests import, asserts an interface nothing else names as a type, so the assertion
// is a candidate of the production sweep and the run reports it under DS1203.
func testSupportAssertionModule(t *testing.T) string {
	t.Helper()
	return writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() {}\n",
		"app_test.go": "package main\n\nimport (\n\t\"testing\"\n\n\t\"example.com/app/internal/testsupport\"\n)\n\n" +
			"func TestFake(t *testing.T) {\n\tif testsupport.New(t).Get() != \"f\" {\n\t\tt.Fail()\n\t}\n}\n",
		"internal/testsupport/support.go": "package testsupport\n\nimport \"testing\"\n\ntype Store interface{ Get() string }\n\n" +
			"type Fake struct{}\n\nfunc (Fake) Get() string { return \"f\" }\n\nvar _ Store = Fake{}\n\n" +
			"func New(t testing.TB) Fake { t.Helper(); return Fake{} }\n",
		repositoryDocument: `{"target": {"kind": "application"}}`,
	})
}

func TestAnalyzeWritesASchemaValidDS1203InTestSupportCode(t *testing.T) {
	t.Parallel()
	ran := runAnalyze(t, testSupportAssertionModule(t))
	if ran.code != vocab.ExitFindings {
		t.Fatalf("analyze(a test-support assertion) = %d, want %d; stderr:\n%s", ran.code, vocab.ExitFindings, ran.stderr)
	}

	body, err := os.ReadFile(ran.reportPath)
	if err != nil {
		t.Fatalf("read the report: %v", err)
	}
	if _, err := report.Decode(body); err != nil {
		t.Errorf("Decode(the report analyze wrote) = %v, want the report schema to admit it", err)
	}
	var document struct {
		Findings []map[string]json.RawMessage `json:"findings"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("decode the report: %v", err)
	}
	reported := 0
	for _, found := range document.Findings {
		if string(found["code"]) != `"DS1203"` {
			continue
		}
		reported++
		if relation, held := found["liveness_relation"]; held {
			t.Errorf("the DS1203 finding carries liveness_relation %s, want none", relation)
		}
	}
	if reported != 1 {
		t.Errorf("the report holds %d DS1203 findings, want the test-support assertion's one", reported)
	}
}

// A package at the target root of an application that nothing imports is named by
// its note as the root itself, a single dot, and the report carrying that note
// passes the run's own schema check.
func TestAnalyzeNamesAPublishablePackageAtTheRootAsADot(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, map[string]string{
		"go.mod":           "module example.com/lib\n\ngo 1.27.1\n",
		"lib.go":           "// Package lib is imported by nothing in its module.\npackage lib\n\n// Answer is what an outside program calls.\nfunc Answer() int { return 42 }\n",
		"cmd/tool/main.go": "package main\n\nfunc main() {}\n",
		repositoryDocument: `{"target": {"kind": "application"}}`,
	})
	// A published package's file and exports are possible findings.
	got := runAnalyze(t, dir, atEveryConfidence)
	if want := contractExitCodes(t)["findings"]; got.code != want {
		t.Fatalf("analyze over a root package nothing imports = %d, want %d for its unreferenced function\nstderr: %s",
			got.code, want, got.stderr)
	}
	envelope := envelopeAt(t, got.reportPath)
	var paths []string
	for _, note := range envelope.Notes {
		paths = append(paths, string(note.Kind)+" "+note.Path)
	}
	if want := []string{string(report.NoteKindPublishedPackage) + " ."}; !slices.Equal(paths, want) {
		t.Errorf("analyze over a root package nothing imports wrote the notes %q, want %q", paths, want)
	}
}

// An edges document the Contract refuses ends the run with the usage code,
// naming the document, and writes no report: an identifier written twice, and
// the edges written as a list.
func TestAnalyzeRefusesAnEdgesDocumentTheContractRefuses(t *testing.T) {
	t.Parallel()
	const edge = `{"provides": "go://example.com/app#forgotten", "used_by": "ts://@example/app/src/wire.ts#forgotten"}`
	for name, document := range map[string]string{
		"an identifier written twice": `{"edges": {"wire/forgotten": ` + edge + `, "wire/forgotten": ` + edge + `}}`,
		"the edges written as a list": `{"edges": [{"id": "wire/forgotten", "provides": "go://example.com/app#forgotten", "used_by": "ts://@example/app/src/wire.ts#forgotten"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := findingsFixture(t, `{"target": {"kind": "application"}}`)
			writeDocument(t, dir, vocab.EdgesFileName, document)
			got := runAnalyze(t, dir)
			if got.code != vocab.ExitUsage || !strings.Contains(got.stderr, vocab.EdgesFileName) {
				t.Errorf("analyze over %s = %d, stderr %q, want %d naming %s", name, got.code, got.stderr, vocab.ExitUsage, vocab.EdgesFileName)
			}
			if _, err := os.Stat(got.reportPath); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("analyze over %s wrote a report (%v), want none", name, err)
			}
		})
	}
}
