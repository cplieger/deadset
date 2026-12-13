package deadset_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	schema "github.com/cplieger/deadset/v2/internal/frontends/proto"
	"github.com/cplieger/deadset/v2/internal/host/run"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/scope"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// harnessDir holds the harness archives and the criteria recorded over them.
const harnessDir = "testdata/harness"

// resultPath is the recorded criteria.
const resultPath = harnessDir + "/result.json"

// targetDir is the directory, inside a run's directory, an archive is
// extracted to.
const targetDir = "target"

// The variables naming the JavaScript worker the harness runs, a checkout's
// entry or an installed deadset-ts, and the build identity it states.
const (
	workerVariable      = "DEADSET_TS"
	workerBuildVariable = "DEADSET_TS_BUILD"
)

// harnessRecord is the recorded criteria, field for field.
type harnessRecord struct {
	Description string           `json:"description"`
	Variants    []harnessVariant `json:"variants"`
}

// harnessVariant is one target tree and what the report over it says.
type harnessVariant struct {
	Archive   string    `json:"archive"`
	Criterion criterion `json:"criterion"`
}

// criterion is what the report of one variant says about the edge's sides
// and their members.
type criterion struct {
	Reported        []string `json:"reported"`
	NotReported     []string `json:"not_reported"`
	SharedComponent bool     `json:"shared_component"`
}

// edgesDocument is the edges document an archive declares.
type edgesDocument struct {
	Description string `json:"description"`
	Edges       map[string]struct {
		Because  string `json:"because"`
		Provides string `json:"provides"`
		UsedBy   string `json:"used_by"`
	} `json:"edges"`
}

// TestHarness runs the host over every harness variant, the Go front end in
// process and the JavaScript worker DEADSET_TS names, and holds the report to
// the variant's criterion (see checkCriterion).
func TestHarness(t *testing.T) {
	command := os.Getenv(workerVariable)
	if command == "" {
		t.Skipf("the harness runs the JavaScript worker: set %s to its command and %s to its build identity", workerVariable, workerBuildVariable)
	}
	registry, err := frontend.NewRegistry(golang.New(), schema.New("0.0.0-test"),
		&frontend.Worker{Lang: vocab.TS, Command: command, Identity: os.Getenv(workerBuildVariable)})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	record := readRecord(t)
	for i := range record.Variants {
		variant := &record.Variants[i]
		t.Run(variantName(variant), func(t *testing.T) {
			declared := prepareRun(t, variant.Archive, t.TempDir())
			root := declared.Target.Path
			resolved, err := config.Resolve(&config.Inputs{Repository: repository(root)})
			if err != nil {
				t.Fatalf("Setup: resolve %s's configuration: %v", variant.Archive, err)
			}
			result, err := run.Analyze(t.Context(), &run.Request{
				Resolved: resolved, Scope: declared, FrontEnds: registry, Root: root, Version: "0.0.0-test",
			})
			if err != nil {
				t.Fatalf("run.Analyze(%s) = %v, want a report", variant.Archive, err)
			}
			violations := checkCriterion(variant, result.Report)
			failed := false
			for _, v := range violations {
				if slices.Contains(knownNoGo[variant.Archive], v) {
					t.Logf("the report over %s %s (a known no-go)", variant.Archive, v)
					continue
				}
				failed = true
				t.Errorf("the report over %s %s", variant.Archive, v)
			}
			if failed {
				for i := range result.Report.Findings {
					f := &result.Report.Findings[i]
					t.Logf("reported %s %s %s in %s", f.Code, f.Confidence, f.Symbol.Ref, f.Component.ID)
				}
			}
		})
	}
}

// knownNoGo are the criterion violations the host still shows, by archive:
// no use predicate holds of an edges-file side or its members, since the
// core cannot pair members across languages, so a pair's write-only or
// unread member is never reported. Any other violation fails.
var knownNoGo = map[string][]string{
	"write-only-field-client-unused.txtar": {
		"reports no finding for go://example.com/server/internal/wire#ServerEvent.Kind, want one",
		"reports no finding for ts://@example/web/src/wire/types.gen.ts#ServerEvent.kind, want one",
		`reports ["go://example.com/server/internal/wire#ServerEvent.Kind" "ts://@example/web/src/wire/types.gen.ts#ServerEvent.kind"] in 0 components, want one component`,
	},
	"json-relayed-client-used.txtar": {
		"reports no finding for ts://@example/web/src/wire/types.gen.ts#ServerEvent.kind, want one",
	},
}

// repository is the target's deadset.json, or no document where it holds
// none.
func repository(root string) config.Document {
	label := filepath.Join(root, "deadset.json")
	data, err := os.ReadFile(label)
	if err != nil {
		return config.Document{}
	}
	return config.Document{Path: label, Data: data}
}

// checkCriterion is every way the report falls short of the variant's
// criterion, each as a clause naming what was found: a reported symbol with
// no finding, a not-reported symbol with one, or reported symbols split
// across components where the criterion shares one.
func checkCriterion(variant *harnessVariant, r *report.Report) []string {
	var violations []string
	components := map[string][]string{}
	for i := range r.Findings {
		f := &r.Findings[i]
		components[f.Symbol.Ref] = append(components[f.Symbol.Ref], f.Component.ID)
	}
	for _, symbol := range variant.Criterion.NotReported {
		if found, ok := components[symbol]; ok {
			violations = append(violations, fmt.Sprintf("reports %s in %q, want no finding for it", symbol, found))
		}
	}
	shared := map[string]bool{}
	for _, symbol := range variant.Criterion.Reported {
		found, ok := components[symbol]
		if !ok {
			violations = append(violations, fmt.Sprintf("reports no finding for %s, want one", symbol))
		}
		for _, c := range found {
			shared[c] = true
		}
	}
	if variant.Criterion.SharedComponent && len(shared) != 1 {
		violations = append(violations, fmt.Sprintf("reports %q in %d components, want one component", variant.Criterion.Reported, len(shared)))
	}
	return violations
}

// TestHarnessArchives pins the archives to the record without running the
// host: result.json names every archive in the harness directory once, every
// archive declares one edge, and every symbol the record names is one of
// that edge's two sides or a member of one.
func TestHarnessArchives(t *testing.T) {
	record := readRecord(t)

	present, err := filepath.Glob(filepath.Join(harnessDir, "*.txtar"))
	if err != nil {
		t.Fatalf("Setup: list the archives in %s: %v", harnessDir, err)
	}
	for i, p := range present {
		present[i] = filepath.Base(p)
	}
	slices.Sort(present)
	named := make([]string, 0, len(record.Variants))
	for i := range record.Variants {
		named = append(named, record.Variants[i].Archive)
	}
	slices.Sort(named)
	if !slices.Equal(present, named) {
		t.Errorf("%s holds the archives %q, and %s names %q, want the same set", harnessDir, present, resultPath, named)
	}

	for i := range record.Variants {
		variant := &record.Variants[i]
		t.Run(variantName(variant), func(t *testing.T) {
			edge := readEdge(t, variant.Archive)
			sides := []string{edge.provides, edge.usedBy}
			for _, symbol := range slices.Concat(variant.Criterion.Reported, variant.Criterion.NotReported) {
				if !slices.ContainsFunc(sides, func(side string) bool { return symbol == side || strings.HasPrefix(symbol, side+".") }) {
					t.Errorf("%s's criterion names %s, which is neither side of edge %s %q nor a member of one", variant.Archive, symbol, edge.id, sides)
				}
			}
		})
	}
}

// variantName is the subtest name of a variant, its archive without the
// extension.
func variantName(variant *harnessVariant) string {
	return strings.TrimSuffix(variant.Archive, ".txtar")
}

// prepareRun extracts an archive into base's target directory and returns
// the scope document naming the target by its Go module path.
func prepareRun(t *testing.T, archive, base string) *scope.Document {
	t.Helper()

	files := readArchive(t, archive)
	root := filepath.Join(base, targetDir)
	extract(t, archive, files, root)
	module := ""
	for line := range strings.Lines(string(files["go.mod"])) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			module = strings.TrimSpace(name)
		}
	}
	if module == "" {
		t.Fatalf("Setup: %s's go.mod names no module", archive)
	}
	return &scope.Document{Target: scope.Module{ID: module, Path: root}}
}

// declaredEdge is the one edge an archive declares.
type declaredEdge struct {
	id, provides, usedBy string
}

// readEdge decodes an archive's edges document, which declares one edge.
func readEdge(t *testing.T, archive string) declaredEdge {
	t.Helper()

	files := readArchive(t, archive)
	var edges edgesDocument
	dec := json.NewDecoder(bytes.NewReader(files["deadset-edges.json"]))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&edges); err != nil {
		t.Fatalf("decode deadset-edges.json in %s: %v", archive, err)
	}
	if len(edges.Edges) != 1 {
		t.Fatalf("%s declares %d edges, want 1", archive, len(edges.Edges))
	}
	var declared declaredEdge
	for id, edge := range edges.Edges {
		declared = declaredEdge{id: id, provides: edge.Provides, usedBy: edge.UsedBy}
	}
	return declared
}

// readRecord decodes result.json, refusing a member the record does not declare.
func readRecord(t *testing.T) harnessRecord {
	t.Helper()

	body, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatalf("Setup: read %s: %v", resultPath, err)
	}
	var record harnessRecord
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&record); err != nil {
		t.Fatalf("Setup: decode %s: %v", resultPath, err)
	}
	return record
}

// extract writes the files of one archive under root.
func extract(t *testing.T, archive string, files map[string][]byte, root string) {
	t.Helper()

	for name, body := range files {
		local := filepath.FromSlash(name)
		if !filepath.IsLocal(local) {
			t.Fatalf("Setup: %s names the file %q outside the directory it is extracted to", archive, name)
		}
		p := filepath.Join(root, local)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatalf("Setup: create the directory of %s: %v", p, err)
		}
		if err := os.WriteFile(p, body, 0o600); err != nil {
			t.Fatalf("Setup: write %s: %v", p, err)
		}
	}
}

// readArchive reads one harness archive into its files, keyed by name.
func readArchive(t *testing.T, archive string) map[string][]byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(harnessDir, archive))
	if err != nil {
		t.Fatalf("Setup: read %s: %v", archive, err)
	}
	files, err := parseTxtar(data)
	if err != nil {
		t.Fatalf("Setup: parse %s: %v", archive, err)
	}
	return files
}

// parseTxtar reads a txtar archive into its files, keyed by name. A marker line,
// "-- NAME --" with the space around NAME trimmed, opens each file, whose
// content runs to the next marker; the text before the first marker is the
// archive's comment.
func parseTxtar(data []byte) (map[string][]byte, error) {
	files := map[string][]byte{}
	current := ""
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		if name, ok := txtarMarker(line); ok {
			if _, written := files[name]; written {
				return nil, fmt.Errorf("the file %q is written twice", name)
			}
			files[name] = []byte{}
			current = name
			continue
		}
		if current != "" {
			files[current] = append(files[current], line...)
		}
	}
	return files, nil
}

// txtarMarker returns the file name a marker line opens, and whether the line is
// one.
func txtarMarker(line []byte) (string, bool) {
	text := strings.TrimSuffix(string(line), "\n")
	inner, opened := strings.CutPrefix(text, "-- ")
	inner, closed := strings.CutSuffix(inner, " --")
	name := strings.TrimSpace(inner)
	return name, opened && closed && name != ""
}
