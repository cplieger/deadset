package contract_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
)

const (
	languagesPath  = "contract/languages.json"
	cliPath        = "contract/cli.json"
	confidencePath = "contract/confidence.json"
	analysisDir    = "contract/grammar/analysis"
)

// strictDecode decodes an embedded Contract document, refusing a member the
// target type does not declare, so a key a document gains fails until a test
// reads it.
func strictDecode(t *testing.T, path string, into any) {
	t.Helper()
	data, err := fs.ReadFile(contract.FS, path)
	if err != nil {
		t.Fatalf("Setup: fs.ReadFile(Contract, %q): %v", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		t.Fatalf("Setup: decoding %s: %v", path, err)
	}
}

type languagesDocument struct {
	Description string        `json:"description"`
	Languages   []languageRow `json:"languages"`
}

type languageRow struct {
	IdentitySource     map[string]string `json:"identity_source"`
	Language           string            `json:"language"`
	Name               string            `json:"name"`
	Scheme             string            `json:"scheme"`
	Analyzer           string            `json:"analyzer"`
	Markers            []string          `json:"markers"`
	Extensions         []string          `json:"extensions"`
	SkippedFiles       []string          `json:"skipped_files"`
	SkippedDirectories []string          `json:"skipped_directories"`
	WorkspaceFiles     []string          `json:"workspace_files"`
}

// TestEveryLanguageRowHoldsItsClosedValues pins each languages.json row to its
// own closed values: every pattern is one path.Match parses.
func TestEveryLanguageRowHoldsItsClosedValues(t *testing.T) {
	var doc languagesDocument
	strictDecode(t, languagesPath, &doc)
	for _, row := range doc.Languages {
		t.Run(row.Language, func(t *testing.T) {
			if row.Analyzer == "" {
				t.Errorf("%s names no analyzer", row.Language)
			}
			if len(row.Markers) == 0 && len(row.Extensions) == 0 {
				t.Errorf("%s has no marker and no extension, so nothing puts it in scope", row.Language)
			}
			for _, extension := range row.Extensions {
				if path.Ext(extension) != extension {
					t.Errorf("%s extension %q is not the extension path.Ext reads of a file name", row.Language, extension)
				}
			}
			if len(row.Extensions) == 0 && len(row.SkippedFiles) > 0 {
				t.Errorf("%s skips files %q and has no extension they could match", row.Language, row.SkippedFiles)
			}
			for _, pattern := range slices.Concat(row.Markers, row.SkippedFiles, row.SkippedDirectories) {
				if _, err := path.Match(pattern, ""); err != nil {
					t.Errorf("%s pattern %q: %v", row.Language, pattern, err)
				}
			}
			if row.Name == "" {
				t.Errorf("%s name is empty, want how a sentence names the language", row.Language)
			}
			switch {
			case row.IdentitySource["file"] == "" || row.IdentitySource["field"] == "":
				t.Errorf("%s identity_source = %v, want a file and a field on an analyzed row", row.Language, row.IdentitySource)
			}
		})
	}
}

type cliDocument struct {
	Description   string      `json:"description"`
	Options       []cliOption `json:"options"`
	AnalyzerVerbs []cliVerb   `json:"analyzer_verbs"`
	Products      []struct {
		Product   string          `json:"product"`
		Role      string          `json:"role"`
		Languages []string        `json:"languages"`
		Verbs     json.RawMessage `json:"verbs"`
	} `json:"products"`
}

type cliOption struct {
	Option     string `json:"option"`
	Value      string `json:"value"`
	Setting    string `json:"setting"`
	Summary    string `json:"summary"`
	Repeatable bool   `json:"repeatable"`
}

type cliVerb struct {
	Options   json.RawMessage `json:"options"`
	Verb      string          `json:"verb"`
	Summary   string          `json:"summary"`
	Stdout    string          `json:"stdout"`
	Arguments []string        `json:"arguments"`
	ExitCodes []int           `json:"exit_codes"`
}

// TestCLIOptionsNameDeclaredSettingsAndExitCodes holds cli.json to the other
// documents: a setting option supplies a key the configuration schema declares,
// every verb's option is one the table declares, and every exit code a verb
// lists is one exit-codes.json declares.
func TestCLIOptionsNameDeclaredSettingsAndExitCodes(t *testing.T) {
	var doc cliDocument
	strictDecode(t, cliPath, &doc)
	declared := map[string]bool{}
	config := loadConfigSchema(t)
	for _, o := range doc.Options {
		if declared[o.Option] {
			t.Errorf("option %q is declared twice", o.Option)
		}
		declared[o.Option] = true
		if o.Setting != "" && objectAt(config, "properties/"+strings.ReplaceAll(o.Setting, ".", "/properties/")) == nil {
			t.Errorf("option %q supplies %q, a key %s does not declare", o.Option, o.Setting, configSchemaPath)
		}
	}
	codes := map[int]bool{}
	for _, row := range mustLoadExitCodes(t).ExitCodes {
		codes[row.Code] = true
	}
	verbs := slices.Clone(doc.AnalyzerVerbs)
	for _, p := range doc.Products {
		var own []cliVerb
		if json.Unmarshal(p.Verbs, &own) == nil {
			verbs = append(verbs, own...)
		}
	}
	for _, v := range verbs {
		var byLanguage map[string][]string
		var flat []string
		if json.Unmarshal(v.Options, &byLanguage) != nil {
			if err := json.Unmarshal(v.Options, &flat); err != nil {
				t.Errorf("verb %q options = %s, want a list or a list per language", v.Verb, v.Options)
			}
		}
		for _, list := range byLanguage {
			flat = append(flat, list...)
		}
		for _, name := range flat {
			if !declared[name] {
				t.Errorf("verb %q takes %q, an option the table does not declare", v.Verb, name)
			}
		}
		for _, code := range v.ExitCodes {
			if !codes[code] {
				t.Errorf("verb %q ends with %d, a code %s does not declare", v.Verb, code, exitCodesPath)
			}
		}
	}
}

type confidenceDocument struct {
	Description string `json:"description"`
	Evidence    []struct {
		Evidence    string   `json:"evidence"`
		Rule        string   `json:"rule"`
		Class       string   `json:"class"`
		Description string   `json:"description"`
		Languages   []string `json:"languages"`
		Codes       []string `json:"codes"`
	} `json:"evidence"`
}

// TestConfidenceEvidenceNamesLiveCodesAndStatedRules holds each evidence row to
// a live code, a class below certain and a rule id one analysis page states.
func TestConfidenceEvidenceNamesLiveCodesAndStatedRules(t *testing.T) {
	var doc confidenceDocument
	strictDecode(t, confidencePath, &doc)
	kinds := loadKinds(t)
	rules := analysisRuleIDs(t)
	for _, e := range doc.Evidence {
		t.Run(e.Evidence+"_"+strings.Join(e.Languages, "_"), func(t *testing.T) {
			if e.Class == "certain" || !slices.Contains(kinds.ReachabilityClasses, e.Class) {
				t.Errorf("class = %q, want a class below certain", e.Class)
			}
			if !slices.Contains(rules, e.Rule) {
				t.Errorf("rule = %q, want a rule id an analysis page states", e.Rule)
			}
			for _, code := range e.Codes {
				if !slices.ContainsFunc(kinds.Kinds, func(k kindRow) bool { return k.Code == code }) {
					t.Errorf("codes name %q, want a live code", code)
				}
			}
		})
	}
}

var ruleID = regexp.MustCompile(`\*\*([a-z]+(?:-[a-z]+)*)\.([0-9]+)\*\*`)

// analysisRuleIDs lists every rule id the analysis pages state.
func analysisRuleIDs(t *testing.T) []string {
	t.Helper()
	pages, err := fs.Glob(contract.FS, analysisDir+"/*.md")
	if err != nil || len(pages) == 0 {
		t.Fatalf("Setup: fs.Glob(%s) = %v, %v, want the rule pages", analysisDir, pages, err)
	}
	var ids []string
	for _, page := range pages {
		data, err := fs.ReadFile(contract.FS, page)
		if err != nil {
			t.Fatalf("Setup: fs.ReadFile(%s): %v", page, err)
		}
		for _, m := range ruleID.FindAllStringSubmatch(string(data), -1) {
			ids = append(ids, m[1]+"."+m[2])
		}
	}
	return ids
}

// retiredRules is the ids of the page called name that its opening line lists
// as retired, each named alone or as the ends of a range.
func retiredRules(t *testing.T, name, opening string) map[int]bool {
	t.Helper()
	out := map[int]bool{}
	_, list, ok := strings.Cut(opening, "[the analysis](../analysis.md). `")
	if !ok {
		return out
	}
	list, _, ok = strings.Cut("`"+list, " retired.")
	if !ok {
		t.Fatalf("Setup: %q names ids and does not say they are retired", opening)
	}
	number := regexp.MustCompile("`" + name + `\.([0-9]+)` + "`(?: to `" + name + `\.([0-9]+)` + "`)?")
	for _, m := range number.FindAllStringSubmatch(list, -1) {
		first, _ := strconv.Atoi(m[1])
		end := first
		if m[2] != "" {
			end, _ = strconv.Atoi(m[2])
		}
		for i := first; i <= end; i++ {
			out[i] = true
		}
	}
	return out
}

// TestAnalysisRulesAreNumberedInOrder pins the rule ids of every page: each is
// the page's own name and a number, the numbers run from 1 without a gap, and
// the page's opening line states the range, so a rule cited by id names one
// paragraph of one page.
func TestAnalysisRulesAreNumberedInOrder(t *testing.T) {
	pages, err := fs.Glob(contract.FS, analysisDir+"/*.md")
	if err != nil {
		t.Fatalf("Setup: fs.Glob(%s): %v", analysisDir, err)
	}
	for _, page := range pages {
		name := strings.TrimSuffix(page[len(analysisDir)+1:], ".md")
		t.Run(name, func(t *testing.T) {
			data, err := fs.ReadFile(contract.FS, page)
			if err != nil {
				t.Fatalf("Setup: fs.ReadFile(%s): %v", page, err)
			}
			opening := ""
			for line := range strings.Lines(string(data)) {
				if strings.HasPrefix(line, "Rules `") {
					opening = line
					break
				}
			}
			retired := retiredRules(t, name, opening)
			last := 0
			next := func() int {
				last++
				for retired[last] {
					delete(retired, last)
					last++
				}
				return last
			}
			live := 0
			for _, m := range ruleID.FindAllStringSubmatch(string(data), -1) {
				live = next()
				if m[1] != name || m[2] != strconv.Itoa(live) {
					t.Fatalf("%s holds the rule %s.%s, want %s.%d", page, m[1], m[2], name, live)
				}
			}
			next()
			if len(retired) > 0 {
				t.Errorf("%s retires %v, want ids between its rules or right after them", page, slices.Sorted(maps.Keys(retired)))
			}
			if want := "Rules `" + name + ".1` to `" + name + "." + strconv.Itoa(live) + "`"; !strings.HasPrefix(opening, want) {
				t.Errorf("%s does not open with %q", page, want)
			}
		})
	}
}
