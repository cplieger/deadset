package run_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/tools/txtar"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	"github.com/cplieger/deadset/v2/internal/host/run"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/scope"
)

// verdictWant is a case's want.json: what the ordinary run and the run that
// writes the baseline each publish (both read the baseline the case starts
// with), the rows the write leaves, and what a run reading them back publishes.
type verdictWant struct {
	Consumers []string  `json:"consumers"`
	Report    *verdicts `json:"report"`
	Rows      *[]string `json:"rows"`
	Readback  *verdicts `json:"readback"`
}

// verdicts is what one run publishes: each finding as code, reference,
// confidence and path:line; each stale record as its entry's code, symbol and
// path and its mechanism; the records in effect; the findings withheld at
// possible; and, where a case names them, the configurations the run built,
// the consumers it loaded, and what identifies a finding or a stale record
// beyond its list entry.
type verdicts struct {
	Findings         []string            `json:"findings"`
	Stale            []string            `json:"stale"`
	InEffect         *int                `json:"in_effect"`
	WithheldPossible *int                `json:"withheld_possible"`
	Configurations   []string            `json:"configurations"`
	LoadedConsumers  []string            `json:"loaded_consumers"`
	Identities       map[string]identity `json:"identities"`
}

// identity is what a case pins about one finding, keyed by its code, reference
// and full position, or one stale record, keyed by DS9003, its symbol and its
// full position. A member the case leaves out is not compared.
type identity struct {
	Name           *string         `json:"name"`
	Message        *string         `json:"message"`
	Configurations []string        `json:"configurations"`
	Details        json.RawMessage `json:"details"`
}

type publishedPosition struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

func (p publishedPosition) String() string {
	return p.Path + ":" + strconv.Itoa(p.Line) + ":" + strconv.Itoa(p.Column)
}

type publishedReport struct {
	Analyzer struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"analyzer"`
	Configurations []struct {
		ID string `json:"id"`
	} `json:"configurations"`
	Consumers *struct {
		Loaded []struct {
			ID string `json:"id"`
		} `json:"loaded"`
	} `json:"consumers"`
	Findings []struct {
		Code       string            `json:"code"`
		Confidence string            `json:"confidence"`
		Message    string            `json:"message"`
		Position   publishedPosition `json:"position"`
		Symbol     struct {
			Ref  string `json:"ref"`
			Name string `json:"name"`
		} `json:"symbol"`
		Configurations []string        `json:"configurations"`
		Details        json.RawMessage `json:"details"`
	} `json:"findings"`
	Stale []struct {
		Code      string `json:"code"`
		Mechanism string `json:"mechanism"`
		Entry     struct {
			Code   string `json:"code"`
			Symbol string `json:"symbol"`
			Path   string `json:"path"`
		} `json:"entry"`
		Position publishedPosition `json:"position"`
		Symbol   string            `json:"symbol"`
		Message  string            `json:"message"`
	} `json:"stale_suppressions"`
	Totals struct {
		InEffect int `json:"suppressions_in_effect"`
		Withheld struct {
			Possible int `json:"possible"`
		} `json:"withheld"`
	} `json:"totals"`
}

// TestEveryVerdictCaseReportsWritesAndReadsBackAsItsWantSays runs each case of
// testdata/verdicts three times over its tree: an ordinary run, a run that writes
// the baseline, whose report must be the ordinary run's, and a run that reads the
// written rows back.
func TestEveryVerdictCaseReportsWritesAndReadsBackAsItsWantSays(t *testing.T) {
	archives, err := filepath.Glob(filepath.Join("testdata", "verdicts", "*.txtar"))
	if err != nil || len(archives) == 0 {
		t.Fatalf("Setup: no cases under testdata/verdicts: %v", err)
	}
	for _, archive := range archives {
		t.Run(strings.TrimSuffix(filepath.Base(archive), ".txtar"), func(t *testing.T) {
			t.Parallel()
			root, want := unpackVerdictCase(t, archive)
			target := filepath.Join(root, "target")
			var consumers []scope.Module
			for _, dir := range want.Consumers {
				consumers = append(consumers, scope.Module{Path: filepath.Join(root, dir)})
			}
			checkVerdicts(t, "report", analyzeVerdictCase(t, target, consumers, false), want.Report)
			written := analyzeVerdictCase(t, target, consumers, true)
			checkVerdicts(t, "write", written, want.Report)
			if got := baselineRows(t, target, "recorded by "+written.Analyzer.Name+" "+written.Analyzer.Version); !slices.Equal(got, *want.Rows) {
				t.Errorf("baseline rows = %q, want %q", got, *want.Rows)
			}
			checkVerdicts(t, "readback", analyzeVerdictCase(t, target, consumers, false), want.Readback)
		})
	}
}

// unpackVerdictCase writes every file of archive but want.json under a fresh
// directory and decodes want.json, which the archive holds exactly once, with
// every section a run is compared on and no member the harness does not read.
func unpackVerdictCase(t *testing.T, archive string) (string, *verdictWant) {
	t.Helper()
	parsed, err := txtar.ParseFile(archive)
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	root := t.TempDir()
	var want *verdictWant
	for _, f := range parsed.Files {
		if f.Name == "want.json" {
			if want != nil {
				t.Fatalf("Setup: %s holds want.json twice", archive)
			}
			want = &verdictWant{}
			decoder := json.NewDecoder(bytes.NewReader(f.Data))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(want); err != nil {
				t.Fatalf("Setup: want.json: %v", err)
			}
			continue
		}
		path := filepath.Join(root, f.Name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		if err := os.WriteFile(path, f.Data, 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	switch {
	case want == nil:
		t.Fatalf("Setup: %s holds no want.json", archive)
	case want.Report == nil || want.Rows == nil || want.Readback == nil:
		t.Fatalf("Setup: %s: want.json needs report, rows and readback", archive)
	}
	for leg, v := range map[string]*verdicts{"report": want.Report, "readback": want.Readback} {
		if v.InEffect == nil || v.WithheldPossible == nil {
			t.Fatalf("Setup: %s: want.json %s needs in_effect and withheld_possible", archive, leg)
		}
	}
	return root, want
}

func analyzeVerdictCase(t *testing.T, target string, consumers []scope.Module, baselineWrite bool) *publishedReport {
	t.Helper()
	label := filepath.Join(target, "deadset.json")
	data, err := os.ReadFile(label)
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	resolved, err := config.Resolve(&config.Inputs{Repository: config.Document{Path: label, Data: data}})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	registry, err := frontend.NewRegistry(golang.New())
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	result, err := run.Analyze(t.Context(), &run.Request{
		Resolved: resolved, Scope: &scope.Document{Target: scope.Module{Path: target}, Consumers: consumers}, FrontEnds: registry,
		Root: target, Version: "0.0.0-test", BaselineWrite: baselineWrite,
	})
	if err != nil {
		t.Fatalf("Analyze (baseline write %v): %v", baselineWrite, err)
	}
	var encoded bytes.Buffer
	if err := report.Encode(&encoded, result.Report); err != nil {
		t.Fatalf("Encode refuses the report: %v", err)
	}
	got := &publishedReport{}
	if err := json.Unmarshal(encoded.Bytes(), got); err != nil {
		t.Fatalf("decode the report: %v", err)
	}
	return got
}

func checkVerdicts(t *testing.T, leg string, got *publishedReport, want *verdicts) {
	t.Helper()
	var findings, stale []string
	identities := map[string]identity{}
	identify := func(key string, id identity) {
		if _, held := identities[key]; held {
			t.Errorf("%s publishes two records at %s, which a case cannot tell apart", leg, key)
		}
		identities[key] = id
	}
	for _, f := range got.Findings {
		findings = append(findings, f.Code+" "+f.Symbol.Ref+" "+f.Confidence+" "+f.Position.Path+":"+strconv.Itoa(f.Position.Line))
		name, message := f.Symbol.Name, f.Message
		identify(f.Code+" "+f.Symbol.Ref+" "+f.Position.String(), identity{Name: &name, Message: &message, Configurations: f.Configurations, Details: f.Details})
	}
	for _, s := range got.Stale {
		stale = append(stale, s.Entry.Code+" "+s.Entry.Symbol+" "+s.Entry.Path+" "+s.Mechanism)
		message := s.Message
		identify(s.Code+" "+s.Symbol+" "+s.Position.String(), identity{Message: &message})
	}
	if !slices.Equal(sorted(findings), sorted(want.Findings)) {
		t.Errorf("%s findings = %q, want %q", leg, sorted(findings), sorted(want.Findings))
	}
	if !slices.Equal(sorted(stale), sorted(want.Stale)) {
		t.Errorf("%s stale records = %q, want %q", leg, sorted(stale), sorted(want.Stale))
	}
	if got.Totals.InEffect != *want.InEffect || got.Totals.Withheld.Possible != *want.WithheldPossible {
		t.Errorf("%s in effect %d, withheld at possible %d; want %d and %d", leg, got.Totals.InEffect, got.Totals.Withheld.Possible, *want.InEffect, *want.WithheldPossible)
	}
	if want.Configurations != nil {
		var ids []string
		for _, c := range got.Configurations {
			ids = append(ids, c.ID)
		}
		if !slices.Equal(ids, want.Configurations) {
			t.Errorf("%s configurations = %q, want %q", leg, ids, want.Configurations)
		}
	}
	if want.LoadedConsumers != nil {
		var ids []string
		if got.Consumers != nil {
			for _, c := range got.Consumers.Loaded {
				ids = append(ids, c.ID)
			}
		}
		if !slices.Equal(ids, want.LoadedConsumers) {
			t.Errorf("%s loaded consumers = %q, want %q", leg, ids, want.LoadedConsumers)
		}
	}
	for key, w := range want.Identities {
		g, held := identities[key]
		if !held {
			t.Errorf("%s publishes nothing at %s", leg, key)
			continue
		}
		if w.Name != nil && *g.Name != *w.Name {
			t.Errorf("%s name of %s = %q, want %q", leg, key, *g.Name, *w.Name)
		}
		if w.Message != nil && *g.Message != *w.Message {
			t.Errorf("%s message of %s = %q, want %q", leg, key, *g.Message, *w.Message)
		}
		if w.Configurations != nil && !slices.Equal(g.Configurations, w.Configurations) {
			t.Errorf("%s configurations of %s = %q, want %q", leg, key, g.Configurations, w.Configurations)
		}
		if w.Details != nil && !sameJSON(t, g.Details, w.Details) {
			t.Errorf("%s details of %s = %s, want %s", leg, key, g.Details, w.Details)
		}
	}
}

// sameJSON reports whether two JSON texts hold the same value, whatever their
// spacing and member order.
func sameJSON(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal(a, &x); err != nil {
		t.Fatalf("decode %s: %v", a, err)
	}
	if err := json.Unmarshal(b, &y); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return reflect.DeepEqual(x, y)
}

// baselineRows is the rows of the baseline a write left at the target root, in
// the document's order, each as code, symbol and path; a row whose reason is
// not reason, the write's own provenance, fails t.
func baselineRows(t *testing.T, target, reason string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(target, "deadset-baseline.json"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the baseline write left no deadset-baseline.json")
	}
	if err != nil {
		t.Fatalf("read the baseline: %v", err)
	}
	var doc struct {
		Baseline *[]struct {
			Code   string `json:"code"`
			Symbol string `json:"symbol"`
			Path   string `json:"path"`
			Reason string `json:"reason"`
		} `json:"baseline"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode the baseline: %v", err)
	}
	if doc.Baseline == nil {
		t.Fatalf("the baseline holds no baseline array:\n%s", data)
	}
	rows := []string{}
	for _, r := range *doc.Baseline {
		if r.Reason != reason {
			t.Errorf("baseline row %s %s gives the reason %q, want %q", r.Code, r.Symbol, r.Reason, reason)
		}
		rows = append(rows, r.Code+" "+r.Symbol+" "+r.Path)
	}
	return rows
}

func sorted(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}
