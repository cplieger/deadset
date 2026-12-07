package contract_test

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
)

const (
	reportSchemaPath = "contract/report.schema.json"

	// reportFindingRef and reportMemberRef are the cross-file references this
	// contract allows: the finding object is declared once and referenced from the
	// two places a finding appears in a report, and the positioned symbol a
	// component's listing holds is the one the finding schema declares.
	reportFindingRef        = "finding.schema.json"
	reportMemberRef         = reportFindingRef + "#/$defs/positioned_symbol"
	reportMemberItemsPath   = "properties/components/items/properties/members/items"
	reportFindingRefPath    = "contract/" + reportFindingRef
	reportEdgeItemPath      = "properties/edge_evaluations/items"
	reportStaleItemPath     = "properties/stale_suppressions/items"
	reportConformancePath   = "properties/analyzer/properties/conformance"
	reportDigestPattern     = "^sha256:[0-9a-f]{64}$"
	reportStaleCode         = "DS9003"
	reportSchemaDialect     = "https://json-schema.org/draft/2020-12/schema"
	reportFindingRefKeyword = "$ref"

	// The two arrays a report names its configurations in, and the two shapes
	// an entry of either takes, in the order each oneOf states them.
	reportConfigurationItemsPath    = "properties/configurations/items"
	reportNotBuiltItemsPath         = "properties/configurations_not_built/items"
	reportConfigurationPlatformPath = reportConfigurationItemsPath + "/oneOf/0"
	reportConfigurationProjectPath  = reportConfigurationItemsPath + "/oneOf/1"
	reportNotBuiltPlatformPath      = reportNotBuiltItemsPath + "/oneOf/0"
	reportNotBuiltProjectPath       = reportNotBuiltItemsPath + "/oneOf/1"
)

// reportFindingRefPaths are the references a report makes into the finding
// schema, as paths into the schema tree: the members a component's listing holds,
// the edge an edge evaluation names, the symbol it evaluates and the pending
// finding it carries, the reported findings, and the reference a stale
// suppression's entry names and the one the record is about.
var reportFindingRefPaths = []string{
	"/" + reportMemberItemsPath + "/$ref",
	"/properties/edge_evaluations/items/properties/edge/$ref",
	"/properties/edge_evaluations/items/properties/finding/$ref",
	"/properties/edge_evaluations/items/properties/symbol/$ref",
	"/properties/findings/items/$ref",
	"/" + reportStaleItemPath + "/properties/entry/properties/symbol/$ref",
	"/" + reportStaleItemPath + "/properties/symbol/$ref",
}

func loadReportSchema(t *testing.T) map[string]any {
	t.Helper()
	return loadSchema(t, contract.FS, reportSchemaPath)
}

// reportConstAt returns the const of the object schema at a slash-separated
// path into schema, and the empty string when the path holds no string const.
func reportConstAt(schema map[string]any, p string) string {
	value, _ := objectAt(schema, p)["const"].(string)
	return value
}

// reportRequiredAt returns the required list at a slash-separated path into
// schema, the document root for an empty path.
func reportRequiredAt(schema map[string]any, p string) []string {
	if p == "" {
		return stringSlice(schema["required"])
	}
	return requiredAt(schema, p)
}

func TestReportSchemaIsClosedAndDescribed(t *testing.T) {
	schema := loadReportSchema(t)
	if schema["$schema"] != reportSchemaDialect {
		t.Errorf("%s $schema = %v, want %q", reportSchemaPath, schema["$schema"], reportSchemaDialect)
	}
	if got := openObjects(schema, ""); len(got) != 0 {
		t.Errorf("openObjects(%s) = %v, want every object schema to close its key set", reportSchemaPath, got)
	}
	if got := undescribedProperties(schema, ""); len(got) != 0 {
		t.Errorf("undescribedProperties(%s) = %v, want a description on every property", reportSchemaPath, got)
	}
	for at, pattern := range patterns(schema, "") {
		if _, err := regexp.Compile(pattern); err != nil {
			t.Errorf("regexp.Compile(%s %s = %q) = %v, want a pattern both dialects accept", reportSchemaPath, at, pattern, err)
		}
	}
}

// TestReportSchemaReferencesOnlyTheFindingSchema pins the references the envelope
// makes outside its own file, and that the file they name is in the tree: a report
// carries findings in two places and component members in one, and the finding
// object and the positioned symbol each have one owner, so no place restates them.
func TestReportSchemaReferencesOnlyTheFindingSchema(t *testing.T) {
	schema := loadReportSchema(t)
	var got []string
	for _, at := range references(schema, "") {
		if ref, _ := objectAt(schema, strings.TrimSuffix(strings.TrimPrefix(at, "/"), "/$ref"))[reportFindingRefKeyword].(string); !strings.HasPrefix(ref, "#") {
			got = append(got, at)
		}
	}
	if !slices.Equal(got, reportFindingRefPaths) {
		t.Errorf("references(%s) = %v, want %v", reportSchemaPath, got, reportFindingRefPaths)
	}
	for _, at := range []string{"properties/findings/items", reportEdgeItemPath + "/properties/finding"} {
		node := objectAt(schema, at)
		if got, _ := node[reportFindingRefKeyword].(string); got != reportFindingRef {
			t.Errorf("schema[%s].$ref = %q, want %q", at, got, reportFindingRef)
		}
		if desc, _ := node["description"].(string); desc == "" {
			t.Errorf("schema[%s].description = %v, want a description beside the reference", at, node["description"])
		}
	}
	if got, _ := objectAt(schema, reportMemberItemsPath)[reportFindingRefKeyword].(string); got != reportMemberRef {
		t.Errorf("schema[%s].$ref = %q, want %q", reportMemberItemsPath, got, reportMemberRef)
	}
	if _, err := fs.Stat(contract.FS, reportFindingRefPath); err != nil {
		t.Errorf("fs.Stat(Contract, %q) = %v, want the referenced schema present in the tree", reportFindingRefPath, err)
	}
}

func TestReportSchemaProperties(t *testing.T) {
	schema := loadReportSchema(t)
	cases := []struct {
		name string
		at   string
		want []string
	}{
		{
			name: "envelope",
			at:   "",
			want: []string{
				"analyzer", "components", "configurations", "configurations_not_built", "consumers",
				"contract_version", "conventions_applied", "declared_gaps", "edge_evaluations", "excluded_by_cgo",
				"findings", "merged_from", "notes", "schema_version", "stale_suppressions", "target",
				"test_file_rules", "totals", "type_error_skips", "unanswered_questions",
			},
		},
		{name: "analyzer", at: "properties/analyzer", want: []string{"conformance", "languages", "name", "schema_versions_accepted", "version"}},
		{name: "conformance", at: reportConformancePath, want: []string{"corpus_version", "digest", "result"}},
		{name: "merged_from_entry", at: "properties/merged_from/items", want: []string{"digest", "languages", "name", "totals", "version"}},
		{name: "target", at: "properties/target", want: []string{"identity", "kind", "language_kinds", "root"}},
		{name: "configuration_platform", at: reportConfigurationPlatformPath, want: []string{"arch", "id", "os", "tags"}},
		{name: "configuration_project", at: reportConfigurationProjectPath, want: []string{"id", "project"}},
		{name: "configuration_not_built_platform", at: reportNotBuiltPlatformPath, want: []string{"arch", "error", "id", "os", "tags"}},
		{name: "configuration_not_built_project", at: reportNotBuiltProjectPath, want: []string{"error", "id", "project"}},
		{name: "consumers", at: "properties/consumers", want: []string{"declared", "loaded", "unavailable"}},
		{name: "consumer_loaded", at: "properties/consumers/properties/loaded/items", want: []string{"id", "path", "role"}},
		{name: "consumer_unavailable", at: "properties/consumers/properties/unavailable/items", want: []string{"id", "reason", "role"}},
		{name: "edge_evaluation", at: reportEdgeItemPath, want: []string{"analyzer", "edge", "finding", "side", "state", "symbol"}},
		{name: "stale_suppression", at: reportStaleItemPath, want: []string{"analyzer", "code", "entry", "mechanism", "message", "position", "symbol"}},
		{name: "stale_suppression_entry", at: reportStaleItemPath + "/properties/entry", want: []string{"code", "path", "reason", "symbol"}},
		{name: "stale_suppression_position", at: reportStaleItemPath + "/properties/position", want: []string{"column", "line", "path"}},
		{name: "declared_gap", at: "properties/declared_gaps/items", want: []string{"analyzer", "capability", "fixture", "reason", "symbol"}},
		{name: "test_file_rule", at: "properties/test_file_rules/items", want: []string{"matched", "rule"}},
		{name: "type_error_skip", at: "properties/type_error_skips/items", want: []string{"line", "message", "path"}},
		{name: "component", at: "properties/components/items", want: []string{"id", "members"}},
		{name: "note", at: "properties/notes/items", want: []string{"key", "kind", "message", "path"}},
		{name: "unanswered_question", at: "properties/unanswered_questions/items", want: []string{"configuration", "declarations", "questions"}},
		{name: "convention_applied", at: "properties/conventions_applied/items", want: []string{"manifest", "name", "package", "version"}},
		{
			name: "totals",
			at:   "properties/totals",
			want: []string{
				"by_severity", "deletable_lines", "findings", "omitted", "pending",
				"reasons_recorded", "stale_suppressions", "suppressions_in_effect", "withheld",
			},
		},
		{name: "by_severity", at: "properties/totals/properties/by_severity", want: []string{"allow", "deny", "warn"}},
		{name: "withheld", at: "properties/totals/properties/withheld", want: []string{"certain", "possible", "probable"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := propertyNames(schema, tc.at); !slices.Equal(got, tc.want) {
				t.Errorf("propertyNames(%s, %q) = %v, want %v", reportSchemaPath, tc.at, got, tc.want)
			}
		})
	}
}

// TestReportSchemaRequiredMembers pins what a report must state rather than
// leave to a reader's default: a report is machine output, so every member of
// the envelope and of every record is present.
func TestReportSchemaRequiredMembers(t *testing.T) {
	schema := loadReportSchema(t)
	cases := []struct {
		name string
		at   string
		want []string
	}{
		{
			name: "envelope",
			at:   "",
			want: []string{
				"schema_version", "contract_version", "analyzer", "target", "configurations",
				"configurations_not_built", "consumers", "findings", "edge_evaluations",
				"stale_suppressions", "declared_gaps", "excluded_by_cgo", "test_file_rules",
				"type_error_skips", "notes", "unanswered_questions", "conventions_applied", "totals",
			},
		},
		{name: "analyzer", at: "properties/analyzer", want: []string{"name", "version", "languages", "schema_versions_accepted", "conformance"}},
		{name: "conformance", at: reportConformancePath, want: []string{"corpus_version", "result", "digest"}},
		{name: "target", at: "properties/target", want: []string{"root", "identity"}},
		{name: "configuration_platform", at: reportConfigurationPlatformPath, want: []string{"id", "os", "arch", "tags"}},
		{name: "configuration_project", at: reportConfigurationProjectPath, want: []string{"id", "project"}},
		{name: "configuration_not_built_platform", at: reportNotBuiltPlatformPath, want: []string{"id", "os", "arch", "tags", "error"}},
		{name: "configuration_not_built_project", at: reportNotBuiltProjectPath, want: []string{"id", "project", "error"}},
		{name: "consumers", at: "properties/consumers", want: []string{"declared", "loaded", "unavailable"}},
		{name: "edge_evaluation", at: reportEdgeItemPath, want: []string{"edge", "side", "symbol", "state"}},
		{name: "stale_suppression", at: reportStaleItemPath, want: []string{"code", "mechanism", "entry", "position", "symbol", "message"}},
		{name: "stale_suppression_entry", at: reportStaleItemPath + "/properties/entry", want: []string{"code", "path", "reason"}},
		{name: "stale_suppression_position", at: reportStaleItemPath + "/properties/position", want: []string{"path", "line", "column"}},
		{name: "declared_gap", at: "properties/declared_gaps/items", want: []string{"fixture", "capability", "reason"}},
		{name: "test_file_rule", at: "properties/test_file_rules/items", want: []string{"rule", "matched"}},
		{name: "type_error_skip", at: "properties/type_error_skips/items", want: []string{"path", "line", "message"}},
		{name: "component", at: "properties/components/items", want: []string{"id", "members"}},
		{name: "note", at: "properties/notes/items", want: []string{"kind", "path", "message"}},
		{name: "unanswered_question", at: "properties/unanswered_questions/items", want: []string{"configuration", "questions", "declarations"}},
		{name: "convention_applied", at: "properties/conventions_applied/items", want: []string{"name", "package", "version", "manifest"}},
		{
			name: "totals",
			at:   "properties/totals",
			want: []string{
				"findings", "by_severity", "deletable_lines", "suppressions_in_effect",
				"reasons_recorded", "stale_suppressions", "pending", "omitted", "withheld",
			},
		},
		{name: "by_severity", at: "properties/totals/properties/by_severity", want: []string{"allow", "warn", "deny"}},
		{name: "withheld", at: "properties/totals/properties/withheld", want: []string{"certain", "probable", "possible"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := reportRequiredAt(schema, tc.at); !slices.Equal(got, tc.want) {
				t.Errorf("reportRequiredAt(%s, %q) = %v, want %v", reportSchemaPath, tc.at, got, tc.want)
			}
		})
	}
}

// TestReportSchemaVocabulariesAreTheContractVocabularies pins that the
// envelope names no vocabulary of its own where a committed document already
// declares one.
func TestReportSchemaVocabulariesAreTheContractVocabularies(t *testing.T) {
	schema := loadReportSchema(t)
	kinds := loadKinds(t)
	results := loadSchema(t, contract.Corpus(), resultsSchemaPath)
	config := loadSchema(t, contract.FS, configSchemaPath)

	cases := []struct {
		name   string
		at     string
		want   []string
		source string
	}{
		{name: "languages", at: "properties/analyzer/properties/languages/items", want: contractLanguages(), source: languagesPath},
		{name: "conformance_result", at: reportConformancePath + "/properties/result", want: enumAt(results, "properties/result"), source: resultsSchemaPath},
		{name: "target_kind", at: "properties/target/properties/kind", want: append(enumAt(config, configTargetKindStringPath), "mixed"), source: configSchemaPath},
		{name: "target_language_kind_go", at: "properties/target/properties/language_kinds/properties/go", want: enumAt(config, configTargetKindStringPath), source: configSchemaPath},
		{name: "target_language_kind_ts", at: "properties/target/properties/language_kinds/properties/ts", want: enumAt(config, configTargetKindStringPath), source: configSchemaPath},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if len(tc.want) == 0 {
				t.Fatalf("Setup: %s declares no vocabulary for %s", tc.source, tc.name)
			}
			if got := enumAt(schema, tc.at); !slices.Equal(got, tc.want) {
				t.Errorf("enumAt(%s, %q) = %v, want %v from %s", reportSchemaPath, tc.at, got, tc.want, tc.source)
			}
		})
	}

	t.Run("target_language_kinds", func(t *testing.T) {
		if got := propertyNames(schema, "properties/target/properties/language_kinds"); !slices.Equal(got, slices.Sorted(slices.Values(targetKindLanguages()))) {
			t.Errorf("propertyNames(%s, language_kinds) = %v, want the languages %s declares taking a target kind, %v", reportSchemaPath, got, languagesPath, targetKindLanguages())
		}
	})

	t.Run("by_severity", func(t *testing.T) {
		if got := propertyNames(schema, "properties/totals/properties/by_severity"); !slices.Equal(got, slices.Sorted(slices.Values(kinds.Severities))) {
			t.Errorf("propertyNames(%s, by_severity) = %v, want the severities %s declares, %v", reportSchemaPath, got, kindsPath, kinds.Severities)
		}
	})

	own := []struct {
		name string
		at   string
		want []string
	}{
		{name: "edge_side", at: reportEdgeItemPath + "/properties/side", want: []string{"provides", "used_by"}},
		{name: "edge_state", at: reportEdgeItemPath + "/properties/state", want: []string{"live", "dead", "absent"}},
		{name: "suppression_mechanism", at: reportStaleItemPath + "/properties/mechanism", want: []string{"inline", "ignore", "baseline"}},
		{name: "consumer_role", at: "properties/consumers/properties/loaded/items/properties/role", want: []string{"consumer"}},
	}
	for _, tc := range own {
		t.Run(tc.name, func(t *testing.T) {
			if got := enumAt(schema, tc.at); !slices.Equal(got, tc.want) {
				t.Errorf("enumAt(%s, %q) = %v, want %v", reportSchemaPath, tc.at, got, tc.want)
			}
		})
	}
}

// configTargetKindStringPath is the branch of config.schema.json's target.kind that writes one
// kind for every language, whose vocabulary every other spelling of a kind repeats.
const configTargetKindStringPath = "properties/target/properties/kind/oneOf/0"

// TestReportSchemaTargetCarriesLanguageKindsExactlyWhenMixed pins the conditional that ties
// the per-language kinds to the one value that needs them: a mixed kind carries them, and
// a kind every covered language shares carries none.
func TestReportSchemaTargetCarriesLanguageKindsExactlyWhenMixed(t *testing.T) {
	schema := loadReportSchema(t)
	target := objectAt(schema, "properties/target")
	if got := reportConstAt(target, "if/properties/kind"); got != "mixed" {
		t.Errorf("schema[target].if.properties.kind.const = %q, want %q", got, "mixed")
	}
	if got := requiredAt(target, "if"); !slices.Equal(got, []string{"kind"}) {
		t.Errorf("schema[target].if.required = %v, want [kind], so a target with no kind takes the else branch", got)
	}
	if got := requiredAt(target, "then"); !slices.Equal(got, []string{"language_kinds"}) {
		t.Errorf("schema[target].then.required = %v, want [language_kinds]", got)
	}
	if got := requiredAt(target, "else/not"); !slices.Equal(got, []string{"language_kinds"}) {
		t.Errorf("schema[target].else.not.required = %v, want [language_kinds], so a kind every language shares carries none", got)
	}
	if slices.Contains(requiredAt(schema, "properties/target"), "language_kinds") {
		t.Errorf("schema[target].required = %v, want language_kinds required by the conditional alone", requiredAt(schema, "properties/target"))
	}
	if got, ok := objectAt(schema, "properties/target/properties/language_kinds")["minProperties"].(float64); !ok || got != 2 {
		t.Errorf("schema[target.language_kinds].minProperties = %v, want 2, because one language has one kind", got)
	}
}

// TestReportSchemaEdgeEvaluationCarriesAFindingExactlyWhenDead pins the
// conditional that makes a pending finding inseparable from the state that
// produces it: a dead side carries the finding, and every other state carries
// none.
func TestReportSchemaEdgeEvaluationCarriesAFindingExactlyWhenDead(t *testing.T) {
	schema := loadReportSchema(t)
	item := objectAt(schema, reportEdgeItemPath)

	if got := reportConstAt(item, "if/properties/state"); got != "dead" {
		t.Errorf("schema[%s].if.properties.state.const = %q, want %q", reportEdgeItemPath, got, "dead")
	}
	if got := requiredAt(item, "then"); !slices.Equal(got, []string{"finding"}) {
		t.Errorf("schema[%s].then.required = %v, want [finding]", reportEdgeItemPath, got)
	}
	if got := requiredAt(item, "else/not"); !slices.Equal(got, []string{"finding"}) {
		t.Errorf("schema[%s].else.not.required = %v, want [finding], so a state other than dead carries none", reportEdgeItemPath, got)
	}
	if slices.Contains(requiredAt(schema, reportEdgeItemPath), "finding") {
		t.Errorf("schema[%s].required = %v, want finding required by the conditional alone", reportEdgeItemPath, requiredAt(schema, reportEdgeItemPath))
	}
}

// TestReportSchemaStaleSuppressionCodeIsFixed pins that a stale-suppression
// record can carry no code but DS9003, the kind that is fixed on at deny, and
// that the conformance digest is the one form a reader can recompute.
func TestReportSchemaStaleSuppressionCodeIsFixed(t *testing.T) {
	schema := loadReportSchema(t)
	if got := reportConstAt(schema, reportStaleItemPath+"/properties/code"); got != reportStaleCode {
		t.Errorf("schema[%s].properties.code.const = %q, want %q", reportStaleItemPath, got, reportStaleCode)
	}
	fixed := false
	for _, row := range loadKinds(t).Kinds {
		if row.Code == reportStaleCode {
			fixed = row.Fixed != nil && *row.Fixed
		}
	}
	if !fixed {
		t.Errorf("%s row %s carries fixed = %t, want the record's constant code to name the kind that is fixed on", kindsPath, reportStaleCode, fixed)
	}
	if got, _ := objectAt(schema, reportConformancePath+"/properties/digest")["pattern"].(string); got != reportDigestPattern {
		t.Errorf("schema[%s].properties.digest.pattern = %q, want %q", reportConformancePath, got, reportDigestPattern)
	}
}
