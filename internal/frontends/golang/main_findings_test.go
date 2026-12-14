package golang_test

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	core "github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// findingsArchive is the module the findings pass is driven against: an application
// whose entry point reaches one declaration and whose three others are dead in three
// different ways, every one of them unexported so that no visibility kind has a
// subject and the six unused-declaration kinds are what the pass answers.
//
// The declaration order is the order the canonical key puts the findings in, which
// is what lets the expectations below be written as a list.
func findingsArchive(document string) map[string]string {
	return map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() { used() }\n\n" +
			"// used is what the entry point calls.\nfunc used() {}\n\n" +
			"// forgotten is what nothing names.\nfunc forgotten() {}\n\n" +
			"// probed is what one test names and no production declaration names.\nfunc probed() {}\n\n" +
			"// retired is what nothing names, and it says so.\n//\n" +
			"// Deprecated: nothing calls it.\nfunc retired() {}\n",
		"app_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func TestProbed(t *testing.T) { probed() }\n",
		repositoryDocument: document,
	}
}

// findingsFixture writes that archive in a directory of the calling test's own,
// which is what a test that invokes a verb over the target or writes a document
// into it takes. A test that only reads one analysis of the archive calls
// cachedEnvelope instead and shares the analysis.
func findingsFixture(t *testing.T, document string) string {
	t.Helper()

	return writeModule(t, findingsArchive(document))
}

// atEveryConfidence is the flag that publishes a finding at every confidence, which
// is what the tests below read: what the analysis answers, not what a dial
// shows.
const atEveryConfidence = "--min-confidence=possible"

func TestFindingsOfReportsEveryDeadDeclarationOfAModuleOnceAndInTheCanonicalOrder(t *testing.T) {
	t.Parallel()

	set := cachedEnvelope(t.Context(), t, findingsArchive(`{"target": {"kind": "application"}}`), atEveryConfidence)

	// app.go before app_test.go, and within a file by line: the unreferenced
	// declaration, the one only a test names, the deprecated one, then the test
	// whose every production reference is dead.
	want := []string{
		"app.go\t9\tDS1002\tgo://example.com/app#forgotten",
		"app.go\t12\tDS1102\tgo://example.com/app#probed",
		"app.go\t17\tDS1104\tgo://example.com/app#retired",
		"app_test.go\t5\tDS1103\tgo://example.com/app#TestProbed",
	}
	if got := reported(set.Findings); !slices.Equal(got, want) {
		t.Errorf("the report holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// One symbol is reported once, which is what the framework refuses to break
	// and what the whole table over one real module is the measurement of.
	seen := make(map[string]vocab.Code, len(set.Findings))
	for _, found := range set.Findings {
		if first, twice := seen[found.Symbol.Ref]; twice {
			t.Errorf("the report holds %s under %s and under %s", found.Symbol.Ref, first, found.Code)
		}
		seen[found.Symbol.Ref] = found.Code
	}
}

func TestFindingsOfCompletesAFindingWithEveryFieldTheContractRequires(t *testing.T) {
	t.Parallel()

	set := cachedEnvelope(t.Context(), t, findingsArchive(`{"target": {"kind": "application"}}`), atEveryConfidence)
	found := findingUnder(t, set.Findings, "DS1002")

	if got, want := found.Kind, "unused-unexported"; got != want {
		t.Errorf("the finding's issue kind is %q, want %q as the vocabulary names the code", got, want)
	}
	if got, want := found.Language, vocab.Go; got != want {
		t.Errorf("the finding's language is %q, want %q", got, want)
	}
	if got, want := found.Position, (report.Position{Path: "app.go", Line: 9, Column: 6, EndLine: 9}); got != want {
		t.Errorf("the finding's position is %+v, want %+v", got, want)
	}
	if got, want := found.Symbol, (report.Symbol{
		Ref:       "go://example.com/app#forgotten",
		Kind:      "function",
		Name:      "forgotten",
		SizeLines: 1,
	}); !reflect.DeepEqual(got, want) {
		t.Errorf("the finding's symbol is %+v, want %+v", got, want)
	}
	if got, want := found.ReachabilityClass, vocab.Certain; got != want {
		t.Errorf("the finding's reachability class is %q, want %q: an unexported declaration of any target is certain", got, want)
	}
	if got, want := found.Confidence, vocab.Certain; got != want {
		t.Errorf("the finding's confidence is %q, want %q: the kind's ceiling is certain", got, want)
	}
	if got, want := found.LivenessRelation, report.RelationReferenceCounting; got != want {
		t.Errorf("the finding's liveness relation is %q, want %q: nothing references the declaration at all", got, want)
	}
	if found.TestOnly {
		t.Error("the finding is test-only, want production: no test references the declaration either")
	}
	if found.Generated {
		t.Error("the finding is about generated source, want hand-written: the fixture holds no generation marker")
	}
	if len(found.RetainedBy) != 0 {
		t.Errorf("the finding names %v as retaining it, want nothing: no finding carries a retention", found.RetainedBy)
	}
	if got, want := found.Configurations, []string{load.HostConfiguration().ID}; !slices.Equal(got, want) {
		t.Errorf("the finding holds under configurations %v, want %v: the matrix the tree implies is the host's", got, want)
	}
	if len(found.ConsumersLoaded) != 0 {
		t.Errorf("the finding names %v as loaded consumers, want none: the scope declares no consumer", found.ConsumersLoaded)
	}
	if got, want := found.Message, "unexported function forgotten has no reference in the target"; got != want {
		t.Errorf("the finding says %q, want %q", got, want)
	}
	if got := found.Details; !reflect.DeepEqual(got, report.Details{}) {
		t.Errorf("the finding carries details %+v, want none: an unreferenced declaration has no per-kind member", got)
	}

	// The vocabulary owns the severity and the fixability of every kind, so the
	// two are read from it rather than restated here.
	row, live := vocab.KindOf("DS1002")
	if !live {
		t.Fatal("Setup: the vocabulary does not hold DS1002")
	}
	if got, want := found.Severity, row.DefaultSeverity; got != want {
		t.Errorf("the finding's severity is %q, want %q as the vocabulary sets it", got, want)
	}
	if got, want := found.Fixability, row.Fixability; got != want {
		t.Errorf("the finding's fixability is %q, want %q as the vocabulary sets it", got, want)
	}

	// The component is minted by the run, so its number is the run's; what the
	// finding says about it is that the declaration is a root of a component of
	// one symbol and one deletable line.
	if found.Component.ID == "" {
		t.Error("the finding names no component, want the one the run minted")
	}
	if got, want := found.Component.Root, true; got != want {
		t.Errorf("the finding's component root is %t, want %t", got, want)
	}
	if got, want := found.Component.SymbolCount, 1; got != want {
		t.Errorf("the finding's component holds %d symbols, want %d", got, want)
	}
	if got, want := found.Component.DeletableLines, 1; got != want {
		t.Errorf("the finding's component holds %d deletable lines, want %d", got, want)
	}
}

func TestFindingsOfReportsNothingAboutAModuleWhereEveryDeclarationIsLive(t *testing.T) {
	t.Parallel()

	dir := writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() { used() }\n\n" +
			"// used is what the entry point calls.\nfunc used() {}\n",
		repositoryDocument: `{"target": {"kind": "application"}}`,
	})

	set := reportOfDir(t, dir, atEveryConfidence)
	if len(set.Findings) != 0 {
		t.Errorf("the report holds\n%s\nwant nothing: the entry point reaches every declaration",
			strings.Join(reported(set.Findings), "\n"))
	}
}

func TestFindingsOfDropsTheKindTheConfigurationAllows(t *testing.T) {
	t.Parallel()

	set := cachedEnvelope(t.Context(), t,
		findingsArchive(`{"target": {"kind": "application"}, "severity": {"DS1002": "allow"}}`), atEveryConfidence)

	// The kind the configuration allows reports nothing and no other kind claims
	// its subject, because a severity decides what is reported and never which
	// kind a declaration belongs to.
	for _, found := range set.Findings {
		if found.Code == "DS1002" {
			t.Errorf("the report holds %s under DS1002, which the configuration allows", found.Symbol.Ref)
		}
		if found.Symbol.Ref == "go://example.com/app#forgotten" {
			t.Errorf("the report holds the allowed kind's subject under %s", found.Code)
		}
	}
	if got, want := len(set.Findings), 3; got != want {
		t.Errorf("the report holds %d findings, want %d:\n%s", got, want, strings.Join(reported(set.Findings), "\n"))
	}
}

func TestFindingsOfFailures(t *testing.T) {
	t.Parallel()

	codes := contractExitCodes(t)
	tests := []struct {
		name  string
		files map[string]string
		want  int
	}{
		{
			name: "a_target_that_does_not_parse_is_a_failure",
			files: map[string]string{
				"go.mod":           "module example.com/app\n\ngo 1.27.1\n",
				"app.go":           "package main\n\nfunc main() { missing( }\n",
				repositoryDocument: `{"target": {"kind": "application"}}`,
			},
			want: codes["failure"],
		},
		{
			name: "a_configured_template_directory_the_target_does_not_hold_is_a_usage_error",
			files: map[string]string{
				"go.mod":           "module example.com/app\n\ngo 1.27.1\n",
				"app.go":           "package main\n\nfunc main() {}\n",
				repositoryDocument: `{"target": {"kind": "application"}, "analysis": {"template_dirs": ["absent"]}}`,
			},
			want: codes["usage"],
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := runAnalyze(t, writeModule(t, tc.files))
			if got.code != tc.want {
				t.Errorf("analyze = %d, want %d\nstderr: %s", got.code, tc.want, got.stderr)
			}
		})
	}
}

func TestFindingsOfClassifiesAGeneratedFileWhosePackageClauseIsRenderedOutsideTheTarget(t *testing.T) {
	t.Parallel()

	// A line directive renders the package clause outside the target, which no
	// report can name, so the clause is placed where wire.go writes it.
	dir := writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() {}\n",
		"wire.go": "// Code generated by a generator. DO NOT EDIT.\n\n//line ../elsewhere/wire.go:1:1\npackage main\n\n" +
			"//line wire.go:6:1\nfunc forgotten() {}\n",
		repositoryDocument: `{"target": {"kind": "application"}, "analysis": {"generated_files": "include"}}`,
	})

	set := reportOfDir(t, dir, atEveryConfidence)
	var got []string
	for _, found := range set.Findings {
		got = append(got, found.Symbol.Ref+" "+positionKey(&found.Position)+" "+strconv.FormatBool(found.Generated))
	}
	if want := []string{"go://example.com/app#forgotten wire.go:6:6 true"}; !slices.Equal(got, want) {
		t.Errorf("findings = %q, want %q: wire.go is generated", got, want)
	}
}

func TestFindingsOfSaysAFindingAboutGeneratedSourceIsGenerated(t *testing.T) {
	t.Parallel()

	// The configuration includes generated source, so the class that would
	// otherwise hold a generated declaration back retains nothing and the
	// declaration is reported, carrying the fact that a generator wrote it.
	dir := writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() { used() }\n\n" +
			"// used is what the entry point calls.\nfunc used() {}\n",
		"wire.go": "// Code generated by a generator. DO NOT EDIT.\n\npackage main\n\n" +
			"// forgotten is what nothing names.\nfunc forgotten() {}\n",
		repositoryDocument: `{"target": {"kind": "application"}, "analysis": {"generated_files": "include"}}`,
	})

	set := reportOfDir(t, dir, atEveryConfidence)
	found := findingUnder(t, set.Findings, "DS1002")
	if got, want := found.Symbol.Ref, "go://example.com/app#forgotten"; got != want {
		t.Fatalf("the report holds %s under DS1002, want %s", got, want)
	}
	if !found.Generated {
		t.Errorf("the finding about %s is not marked generated, want generated: %s carries the generation marker",
			found.Symbol.Ref, found.Position.Path)
	}
	if got, want := found.Fixability, vocab.None; got != want {
		t.Errorf("the finding's fixability is %q, want %q: a generated file is fixed by its generator", got, want)
	}
}

// reported is one line per finding, in the order the report holds them: the
// file and line, the code and the symbol.
func reported(set []report.Finding) []string {
	lines := make([]string, len(set))
	for i, found := range set {
		lines[i] = fmt.Sprintf("%s\t%d\t%s\t%s", found.Position.Path, found.Position.Line, found.Code, found.Symbol.Ref)
	}
	return lines
}

// findingUnder is the one finding a code reports, and a failure where the
// report holds none or more than one.
func findingUnder(t *testing.T, set []report.Finding, code vocab.Code) report.Finding {
	t.Helper()

	var held []report.Finding
	for _, found := range set {
		if found.Code == code {
			held = append(held, found)
		}
	}
	if len(held) != 1 {
		t.Fatalf("the report holds %d findings under %s, want 1:\n%s", len(held), code, strings.Join(reported(set), "\n"))
	}
	return held[0]
}

// testEvidenceModule is the fixture the exemption mode is measured over: a field
// production writes and never reads, whose only marshalling is in a test file. The
// encoding class holds it under a plain sweep and holds nothing under a production
// one, so the two modes answer differently about one declaration.
func testEvidenceModule(t *testing.T) string {
	t.Helper()

	return writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() { println(record().Name) }\n\n" +
			"// Record is what the program fills.\ntype Record struct {\n" +
			"\t// Name is what the entry point reads.\n\tName string `json:\"name\"`\n\n" +
			"\t// Tally is written here and read by nothing this module compiles into its\n" +
			"\t// program, so only the test that marshals a Record uses it.\n" +
			"\tTally int `json:\"tally\"`\n}\n\n" +
			"// record is the value the entry point prints.\nfunc record() Record {\n" +
			"\tr := Record{Name: \"n\"}\n\tr.Tally = 1\n\treturn r\n}\n",
		"app_test.go": "package main\n\nimport (\n\t\"encoding/json\"\n\t\"testing\"\n)\n\n" +
			"func TestRecordMarshals(t *testing.T) {\n" +
			"\tif _, err := json.Marshal(record()); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n",
		repositoryDocument: `{"target": {"kind": "application"}}`,
	})
}

func TestAnalysisOfComputesItsExemptionsUnderTheModeItSweepsIn(t *testing.T) {
	t.Parallel()
	dir := testEvidenceModule(t)
	const subject = "go://example.com/app#Record.Tally"

	// The plain mode counts the test's marshalling as the use it is evidence of, so
	// the class holds the field; the production mode holds nothing by it.
	loaded := loadedOf(t, dir)
	for _, test := range []struct {
		production bool
		want       string
	}{
		{production: false, want: string(vocab.EncodingReflection)},
		{production: true, want: ""},
	} {
		prepared, err := loaded.Prepare(t.Context(), test.production)
		if err != nil {
			t.Fatalf("Prepare(production %t) = %v, want the exemptions of the run", test.production, err)
		}
		var got string
		for i := range prepared.Exemptions {
			if loaded.Refs[prepared.Exemptions[i].ID] == subject {
				got = prepared.Exemptions[i].Class
				break
			}
		}
		if got != test.want {
			t.Errorf("Prepare(production %t) retains %s by %q, want %q: the only marshalling of the value is written in a test file",
				test.production, subject, got, test.want)
		}
	}

	// The host runs the production mode, so the field is reported, retained by
	// nothing.
	set := reportOfDir(t, dir, atEveryConfidence)
	var found *report.Finding
	for i := range set.Findings {
		if set.Findings[i].Symbol.Ref == subject {
			found = &set.Findings[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("the report holds nothing about %s, want a finding\nreported: %v", subject, reportedCodes(set.Findings))
	}
	if len(found.RetainedBy) != 0 {
		t.Errorf("the finding about %s names %v as what retained it, want nothing", subject, found.RetainedBy)
	}
}

func TestTheSuppressionRecordsAreReadInTheOrderTheGrammarResolvesThem(t *testing.T) {
	t.Parallel()

	// The records the run reads decide which of several adjudications of one
	// finding is in effect, so the order they are read in is the grammar's:
	// every inline directive by position, then the ignore file in document
	// order, then the baseline. The fixture suppresses each finding by a
	// directive first, so every entry of the ignore document and the baseline
	// row come second and are stale, in that order.
	dir := writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() { used() }\n\n" +
			"// used is what the entry point calls.\nfunc used() {}\n\n" +
			"//deadset:ignore DS1002 -- the first directive by position\nfunc first() {}\n",
		"zz.go": "package main\n\n//deadset:ignore DS1002 -- the last directive by position\nfunc last() {}\n",
		core.IgnoreFileName: `{
  "description": "Two entries in document order.",
  "ignore": [
    { "code": "DS1002", "symbol": "go://example.com/app#first", "path": "app.go", "reason": "the first entry" },
    { "code": "DS1002", "symbol": "go://example.com/app#last", "path": "zz.go", "reason": "the second entry" }
  ]
}
`,
		core.BaselineFileName: `{
  "description": "One recorded row.",
  "baseline": [
    { "code": "DS1002", "symbol": "go://example.com/app#first", "path": "app.go", "reason": "recorded by deadset-go 1.15.0" }
  ]
}
`,
		repositoryDocument: `{"target": {"kind": "application"}}`,
	})

	set := reportOfDir(t, dir, atEveryConfidence)
	if len(set.Findings) != 0 {
		t.Errorf("the report holds %v, want nothing: a directive suppresses each finding", reportedCodes(set.Findings))
	}
	read := make([]string, 0, len(set.StaleSuppressions))
	for i := range set.StaleSuppressions {
		stale := &set.StaleSuppressions[i]
		read = append(read, fmt.Sprintf("%s %s:%d", stale.Mechanism, stale.Position.Path, stale.Position.Line))
	}
	// The report lists stale records by position, so the set is compared.
	want := []string{
		"baseline " + core.BaselineFileName + ":4",
		"ignore " + core.IgnoreFileName + ":4",
		"ignore " + core.IgnoreFileName + ":5",
	}
	if slices.Sort(read); !slices.Equal(read, want) {
		t.Errorf("the report names the stale records %v, want %v", read, want)
	}
}

// handOffModule is a module whose store reaches a narrower interface only through a
// call of a value of a defined function type, and whose test hands a fake of the
// store along the same path. Every method a call selects through the narrower
// interface is live, in production and in the test's fake alike. A third interface
// no call selects through is the uncalled one, and the fake's method it reaches is a
// test file's declaration a test reaches.
func handOffModule(t *testing.T) string {
	t.Helper()
	return writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\n" +
			"type Store interface {\n\tGet() string\n\tPut()\n}\n\n" +
			"type Narrow interface{ Get() string }\n\n" +
			"type Wire func(n Narrow) string\n\n" +
			"type db struct{}\n\nfunc (db) Get() string { return \"x\" }\n\nfunc (db) Put() {}\n\n" +
			"func read(n Narrow) string { return n.Get() }\n\n" +
			"func use(w Wire, s Store) string { return w(s) }\n\n" +
			"type Getter interface{ Get() string }\n\n" +
			"func hold(g Getter) bool { return g != nil }\n\n" +
			"func main() {\n\tvar s Store = db{}\n\ts.Put()\n\tprintln(use(read, s), hold(db{}))\n}\n",
		"app_test.go": "package main\n\nimport \"testing\"\n\n" +
			"type fake struct{}\n\nfunc (fake) Get() string { return \"f\" }\n\nfunc (fake) Put() {}\n\n" +
			"func TestUse(t *testing.T) {\n\tif use(read, fake{}) != \"f\" {\n\t\tt.Fail()\n\t}\n}\n",
		repositoryDocument: `{"target": {"kind": "application"}}`,
	})
}

func TestFindingsOfKeepsAMethodReachedThroughAnInterfaceHandedOnByAFunctionValue(t *testing.T) {
	t.Parallel()
	envelope := reportOfDir(t, handOffModule(t), atEveryConfidence)
	uncalled := false
	for i := range envelope.Findings {
		found := &envelope.Findings[i]
		switch found.Symbol.Ref {
		case "go://example.com/app#Getter.Get":
			uncalled = found.Code == "DS1202"
		case "go://example.com/app#Store.Get", "go://example.com/app#db.Get", "go://example.com/app#fake.Get":
			t.Errorf("findingsOf(the hand-off module) reports %s %s at %s:%d, want %s live: read selects it through Narrow",
				found.Code, found.Symbol.Ref, found.Position.Path, found.Position.Line, found.Symbol.Ref)
		}
	}
	if !uncalled {
		t.Errorf("findingsOf(the hand-off module) = %v, want DS1202 about Getter.Get, which no call selects", reportedCodes(envelope.Findings))
	}
}

// causeModule is a module whose test cancels a context with a cause of a test file's
// type, which reaches error as the argument of the cancel function, so the Error
// method the cause's log line calls is live.
func causeModule(t *testing.T) string {
	t.Helper()
	return writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nimport (\n\t\"context\"\n\t\"fmt\"\n)\n\n" +
			"func report(ctx context.Context) { fmt.Println(context.Cause(ctx)) }\n\n" +
			"func main() { report(context.Background()) }\n",
		"app_test.go": "package main\n\nimport (\n\t\"context\"\n\t\"testing\"\n)\n\n" +
			"type shutdown struct{}\n\nfunc (shutdown) Error() string { return \"shutdown\" }\n\n" +
			"func TestReport(t *testing.T) {\n\tctx, cancel := context.WithCancelCause(t.Context())\n\tcancel(shutdown{})\n\treport(ctx)\n}\n",
		repositoryDocument: `{"target": {"kind": "application"}}`,
	})
}

func TestFindingsOfKeepsTheErrorMethodOfATestFilesCancelCause(t *testing.T) {
	t.Parallel()
	envelope := reportOfDir(t, causeModule(t), atEveryConfidence)
	for i := range envelope.Findings {
		found := &envelope.Findings[i]
		switch found.Symbol.Ref {
		case "go://example.com/app#shutdown.Error", "go://example.com/app#shutdown":
			t.Errorf("findingsOf(the cancel-cause module) reports %s %s at %s:%d, want it live: the value reaches error",
				found.Code, found.Symbol.Ref, found.Position.Path, found.Position.Line)
		}
	}
}
