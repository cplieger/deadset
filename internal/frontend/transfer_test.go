package frontend_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io/fs"
	"path"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontend/frontendtest"
	"github.com/cplieger/deadset/v2/internal/graph"
)

type graphExpect struct {
	Description string   `json:"description"`
	Live        []string `json:"live"`
	Findings    []struct {
		Code  string `json:"code"`
		Ref   string `json:"ref"`
		Class string `json:"class"`
	} `json:"findings"`
}

// TestEveryGraphContractFixtureIsACompleteTransfer reads each fixture of
// corpus/graph, fragments written for a language no front end reads yet, and
// requires its records to be a transfer the builder accepts, and its
// expectation to name only refs its nodes carry.
func TestEveryGraphContractFixtureIsACompleteTransfer(t *testing.T) {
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
			var fragments []*graph.Built
			b := graph.NewBuilder(entry.Name(), func(f *graph.Built) error { fragments = append(fragments, f); return nil })
			if err := frontendtest.Feed(b, payloads); err != nil {
				t.Fatal(err)
			}
			if _, err := b.Covered(); err != nil {
				t.Fatal(err)
			}
			var refs []string
			for _, f := range fragments {
				for _, n := range f.Nodes {
					refs = append(refs, f.Names[n.Ref].Value)
				}
			}
			raw, err := fs.ReadFile(tree, path.Join(dir, "expect.json"))
			if err != nil {
				t.Fatal(err)
			}
			var want graphExpect
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&want); err != nil {
				t.Fatal(err)
			}
			named := slices.Clone(want.Live)
			for _, f := range want.Findings {
				named = append(named, f.Ref)
			}
			for _, ref := range named {
				if !slices.Contains(refs, ref) {
					t.Errorf("expect.json names %s, which no node carries", ref)
				}
			}
		})
	}
}
