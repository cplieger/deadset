package suppress_test

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/host/publish"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// baselineRun is one run over the ledger-over-the-core transfer: the core
// with its ignore records, the dials, and what a run with the given baseline
// rows publishes.
type baselineRun struct {
	t      *testing.T
	ignore []suppress.Record
}

func (b *baselineRun) withhold(_ *core.Result, found []core.Finding) []suppress.Withholding {
	fs := make([]publish.Finding, len(found))
	for i := range found {
		severity := vocab.Deny
		if found[i].Code == "DS1002" {
			severity = vocab.Allow
		}
		fs[i] = publish.Finding{
			Code: vocab.Code(found[i].Code), Language: vocab.Go, Severity: severity,
			Confidence: found[i].Confidence, Shared: found[i].Shared, Component: found[i].Component, Root: found[i].Root,
		}
	}
	return publish.Withhold(fs, &publish.Dials{Minimum: vocab.Certain})
}

func allows(code vocab.Code) bool { return code == "DS1002" }

func (b *baselineRun) rounds() *suppress.Rounds {
	return &suppress.Rounds{Core: folded(b.t, "ledger-over-the-core"), Withhold: b.withhold, Allows: allows, Ignore: b.ignore}
}

// published is the refs a run reading the document reports, capped at most,
// and its stale rows.
func (b *baselineRun) published(doc []byte, most int) (reported []string, stale int) {
	b.t.Helper()
	var external []suppress.Record
	external = append(external, b.ignore...)
	if doc != nil {
		entries, err := suppress.ReadBaseline(doc)
		if err != nil {
			b.t.Fatal(err)
		}
		rows, _, err := suppress.External(entries, suppress.Baseline, goOnly)
		if err != nil {
			b.t.Fatal(err)
		}
		external = append(external, rows...)
	}
	c := folded(b.t, "ledger-over-the-core")
	suppress.Seed(c, external)
	res, err := c.Solve()
	if err != nil {
		b.t.Fatal(err)
	}
	found := res.Findings()
	withheld := b.withhold(res, found)
	for i := range found {
		if found[i].Marked && withheld[i] == "" {
			reported = append(reported, strings.TrimPrefix(found[i].Ref.Value, pkgA))
		}
	}
	records, would := suppress.FromCore(res, found, withheld, external)
	ledger := suppress.Decide(records, would, &suppress.Dials{Allows: allows, Held: res.Held})
	for _, r := range suppress.StaleRecords(records, ledger) {
		if r.Mechanism == suppress.Baseline {
			stale++
		}
	}
	if most > 0 && len(reported) > most {
		reported = reported[:most]
	}
	return reported, stale
}

func goOnly(symbol, _ string) bool { return strings.HasPrefix(symbol, "go://") }

// write runs the rounds and writes the document over what was read,
// keeping the rows out of scope.
func (b *baselineRun) write(read []byte) []byte {
	b.t.Helper()
	rows, err := b.rounds().Rows()
	if err != nil {
		b.t.Fatal(err)
	}
	var others []suppress.Entry
	if read != nil {
		entries, err := suppress.ReadBaseline(read)
		if err != nil {
			b.t.Fatal(err)
		}
		others = suppress.OutOfScope(entries, goOnly)
	}
	var out bytes.Buffer
	if err := suppress.WriteBaseline(&out, rows, suppress.Provenance{Analyzer: "deadset", Version: "v0.0.0-test"}, others); err != nil {
		b.t.Fatal(err)
	}
	return out.Bytes()
}

const otherScheme = `{"description": "d", "baseline": [{"code": "DS1001", "symbol": "py://pkg.cli#main", "path": "pkg/cli.py", "reason": "kept by hand"}]}`

// Baseline case 1: the public report is computed against the input baseline:
// a write leaves the report it publishes as a run without the write.
func TestBaselineWrite_reportAgainstTheInput(t *testing.T) {
	t.Parallel()
	b := &baselineRun{t: t}
	before, _ := b.published(nil, 0)
	b.write(nil)
	if after, _ := b.published(nil, 0); !slices.Equal(before, after) || len(before) == 0 {
		t.Errorf("report with no input baseline = %q after a write, want %q (not empty)", after, before)
	}
}

// Baseline case 2: the rows come from the uncapped private fixpoint,
// whatever reporters.max_findings caps the public report at.
func TestBaselineWrite_uncappedFixpoint(t *testing.T) {
	t.Parallel()
	b := &baselineRun{t: t}
	all, _ := b.published(nil, 0)
	capped, _ := b.published(nil, 1)
	entries, err := suppress.ReadBaseline(b.write(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(capped) != 1 || len(entries) != len(all) {
		t.Errorf("rows = %d with a report capped at %d, want one per reported finding, %d", len(entries), len(capped), len(all))
	}
}

// Baseline case 3: rows of a scheme or path the run does not read are kept
// member for member.
func TestBaselineWrite_outOfScopeRowsKept(t *testing.T) {
	t.Parallel()
	b := &baselineRun{t: t}
	written := b.write([]byte(otherScheme))
	if !bytes.Contains(written, []byte(`"symbol": "py://pkg.cli#main",`)) || !bytes.Contains(written, []byte(`"reason": "kept by hand"`)) {
		t.Errorf("written = %s, want the py row kept as read", written)
	}
}

// Baseline case 4: a written baseline read back gives a run that reports
// nothing and holds no stale row.
func TestBaselineWrite_readbackIsEmpty(t *testing.T) {
	t.Parallel()
	b := &baselineRun{t: t}
	if reported, stale := b.published(b.write(nil), 0); len(reported) != 0 || stale != 0 {
		t.Errorf("readback reports %q with %d stale rows, want none", reported, stale)
	}
}

// Baseline case 5: a second write over the first is byte-identical.
func TestBaselineWrite_idempotent(t *testing.T) {
	t.Parallel()
	b := &baselineRun{t: t}
	first := b.write([]byte(otherScheme))
	if second := b.write(first); !bytes.Equal(first, second) {
		t.Errorf("second write =\n%s\nwant the first\n%s", second, first)
	}
}

// Baseline case 6: a concurrent edit between read and replace recomputes
// once against the edit; a second edit fails with ErrConflict and leaves the
// document as the edit wrote it.
func TestBaselineWrite_concurrentEdit(t *testing.T) {
	t.Parallel()
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	name := suppress.BaselineFileName
	if err := dir.WriteFile(name, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	read, err := suppress.ReadDocument(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	var saw []string
	edits := 1
	compute := func(r suppress.Read) ([]byte, error) {
		saw = append(saw, string(r.Data))
		if edits > 0 {
			edits--
			if err := dir.WriteFile(name, []byte("v2"), 0o644); err != nil {
				return nil, err
			}
		}
		return []byte("from " + string(r.Data)), nil
	}
	if err := suppress.Replace(dir, name, read, compute); err != nil {
		t.Fatalf("Replace with one edit = %v, want a recompute", err)
	}
	if got, _ := dir.ReadFile(name); string(got) != "from v2" || !slices.Equal(saw, []string{"v1", "v2"}) {
		t.Errorf("Replace with one edit wrote %q after computing over %q, want \"from v2\" over v1 then v2", got, saw)
	}

	edits = 2
	read, _ = suppress.ReadDocument(dir, name)
	compute2 := func(r suppress.Read) ([]byte, error) {
		edits--
		if err := dir.WriteFile(name, []byte("edit "+string(rune('a'+edits))), 0o644); err != nil {
			return nil, err
		}
		return []byte("mine"), nil
	}
	err = suppress.Replace(dir, name, read, compute2)
	if !errors.Is(err, suppress.ErrConflict) {
		t.Fatalf("Replace with two edits = %v, want ErrConflict", err)
	}
	if got, _ := dir.ReadFile(name); string(got) != "edit a" {
		t.Errorf("Replace with two edits left %q, want the second edit", got)
	}
	entries, _ := os.ReadDir(dir.Name())
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want the baseline alone (no temporary left)", len(entries))
	}
}
