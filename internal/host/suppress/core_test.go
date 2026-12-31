package suppress_test

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/frontend/frontendtest"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

const pkgA = "go://example.com/m/a#"

// folded is a core holding the hand-written transfer of testdata/<name>.
func folded(t *testing.T, name string) *core.Core {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name, "transfer.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var payloads [][]byte
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		payloads = append(payloads, slices.Clone(lines.Bytes()))
	}
	c := core.New()
	b := graph.NewBuilder("go", c.Fold)
	if err := frontendtest.Feed(b, payloads); err != nil {
		t.Fatal(err)
	}
	covered, err := b.Covered()
	if err != nil {
		t.Fatal(err)
	}
	c.Coverage("go", covered)
	return c
}

func entry(code vocab.Code, ref, reason string) suppress.Entry {
	path := "a.go"
	return suppress.Entry{Code: code, Symbol: ref, Path: &path, Reason: &reason, Site: suppress.Site{Path: suppress.IgnoreFileName, Line: 1, Column: 1}}
}

// The ledger reads the core's two views: a directive or entry whose finding
// the unmarked view publishes is in effect, one bound to a live declaration
// or to nothing is stale, one on a held declaration or on a finding the
// severity dial withholds is dormant.
func TestTheLedgerReadsTheCoresViews(t *testing.T) {
	t.Parallel()
	c := folded(t, "ledger-over-the-core")
	entries := []suppress.Entry{
		entry("DS1001", pkgA+"Dead", "kept"),
		entry("DS1001", pkgA+"Live", "kept"),
		entry("DS1001", pkgA+"Held", "kept"),
		entry("DS1002", pkgA+"Allowed", "kept"),
		entry("DS1001", pkgA+"Missing", "kept"),
	}
	for i := range entries {
		entries[i].Site.Line = i + 2
	}
	external, refusals, err := suppress.External(entries, suppress.Ignore, func(string, string) bool { return true })
	if err != nil || len(refusals) != 0 {
		t.Fatalf("External = %v, %v", refusals, err)
	}
	suppress.Seed(c, external)
	res, err := c.Solve()
	if err != nil {
		t.Fatal(err)
	}
	found := res.Findings()
	withheld := make([]suppress.Withholding, len(found))
	for i := range found {
		if found[i].Code == "DS1002" {
			withheld[i] = suppress.WithheldBySeverity
		}
	}
	records, would := suppress.FromCore(res, found, withheld, external)
	ledger := suppress.Decide(records, would, &suppress.Dials{
		Allows: func(code vocab.Code) bool { return code == "DS1002" },
		Held:   res.Held,
	})
	got := make([]string, len(records))
	for i := range records {
		got[i] = string(records[i].Mechanism) + " " + strings.TrimPrefix(records[i].Symbol, pkgA) + " " + string(ledger.Verdicts[i])
	}
	want := []string{
		"inline Inline in-effect",
		"inline Unbound stale",
		"ignore Dead in-effect",
		"ignore Live stale",
		"ignore Held dormant",
		"ignore Allowed dormant",
		"ignore Missing stale",
	}
	if !slices.Equal(got, want) {
		t.Errorf("verdicts =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	stale := suppress.StaleSuppressions(records, ledger, would, func(string) string { return "" })
	if len(stale) != 3 || stale[1].Message != "remove the ignore entry for DS1001 on "+pkgA+"Live, which matches no current finding" {
		t.Errorf("StaleSuppressions = %+v, want three, the second on Live", stale)
	}
	if inEffect, reasons := suppress.Counts(records, ledger); inEffect != 2 || reasons != 7 {
		t.Errorf("Counts = %d, %d, want 2 in effect and 7 reasons", inEffect, reasons)
	}
	for i := range found {
		if found[i].Code == "DS1001" && found[i].Ref.Value == pkgA+"Dead" && found[i].Marked {
			t.Error("the ignore entry on Dead does not withhold its finding in the marked view")
		}
	}
}
