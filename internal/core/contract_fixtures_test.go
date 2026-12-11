package core_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io/fs"
	"path"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
)

// contractExpect is a corpus/graph fixture's expected report: the refs the
// core holds live, and every finding it publishes with its confidence.
type contractExpect struct {
	Description string            `json:"description"`
	Live        []string          `json:"live"`
	Findings    []contractFinding `json:"findings"`
}

type contractFinding struct {
	Code  string `json:"code"`
	Ref   string `json:"ref"`
	Class string `json:"class"`
}

// TestTheGraphContractFixturesGiveTheirReports feeds each corpus/graph
// fixture, fragments of a language no front end reads yet, to the core and
// requires its expected live refs and its published findings exactly.
func TestTheGraphContractFixturesGiveTheirReports(t *testing.T) {
	t.Parallel()
	tree := contract.Corpus()
	entries, err := fs.ReadDir(tree, "corpus/graph")
	if err != nil || len(entries) == 0 {
		t.Fatalf("Setup: corpus/graph: %v", err)
	}
	for _, entry := range entries {
		t.Run(entry.Name(), func(t *testing.T) {
			t.Parallel()
			dir := path.Join("corpus", "graph", entry.Name())
			data, err := fs.ReadFile(tree, path.Join(dir, "transfer.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			var payloads [][]byte
			lines := bufio.NewScanner(bytes.NewReader(data))
			lines.Buffer(nil, frontend.MaxFrame+1)
			for lines.Scan() {
				payloads = append(payloads, slices.Clone(lines.Bytes()))
			}
			if err := lines.Err(); err != nil {
				t.Fatal(err)
			}
			c := core.New()
			b := graph.NewBuilder(entry.Name(), c.Fold)
			if err := frontend.Feed(b, payloads); err != nil {
				t.Fatal(err)
			}
			covered, err := b.Covered()
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range covered {
				c.Expect(entry.Name(), e.Subject.Value, e.Configuration.Value, false)
			}
			c.Coverage(entry.Name(), covered)
			r, err := c.Solve()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := fs.ReadFile(tree, path.Join(dir, "expect.json"))
			if err != nil {
				t.Fatal(err)
			}
			var want contractExpect
			if err := json.Unmarshal(raw, &want); err != nil {
				t.Fatal(err)
			}
			var live []string
			for _, ref := range r.Refs() {
				if r.Live(ref) {
					live = append(live, ref.Value)
				}
			}
			slices.Sort(want.Live)
			if !slices.Equal(live, want.Live) {
				t.Errorf("%s: live = %v, want %v", want.Description, live, want.Live)
			}
			var got []contractFinding
			for _, f := range r.Findings() {
				if f.Published {
					got = append(got, contractFinding{Code: f.Code, Ref: f.Ref.Value, Class: string(f.Confidence)})
				}
			}
			if !slices.Equal(got, want.Findings) {
				t.Errorf("%s: findings = %v, want %v", want.Description, got, want.Findings)
			}
		})
	}
}
