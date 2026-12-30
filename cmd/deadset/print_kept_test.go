package main

import (
	"bytes"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Every configuration, every root, what only an exemption or a record keeps and every
// finding the report leaves out has a line with its reason.
func TestPrintKeptListsEachThingARunKeepsWithItsReason(t *testing.T) {
	t.Parallel()
	dir := programAt(t, map[string]string{
		"deadset.json": `{"target": {"kind": "application"}, "severity": {"DS1002": "allow"}}`,
		"row.go": `package main

import (
	"encoding/json"
	"os"
)

type row struct {
	ID int
}

func init() { _ = json.NewEncoder(os.Stdout).Encode(row{ID: 1}) }
`,
	})
	var stdout, stderr bytes.Buffer
	code := (&command{frontEnds: goOnly}).dispatch([]string{"print-kept", "--target=" + dir}, &stdout, &stderr)
	if code != vocab.ExitClean {
		t.Fatalf("exit %d; stderr %s", code, stderr.String())
	}
	for _, want := range []string{
		"configuration ",
		"root main.go:3:6 function go://example.com/app#main: main\n",
		"kept row.go:9:2 field go://example.com/app#row.ID: encoding-reflection\n",
		"withheld go://example.com/app#spare: DS1002, certain, by severity allow\n",
	} {
		if !bytes.Contains(stdout.Bytes(), []byte(want)) {
			t.Errorf("stdout = %q, want the line %q", stdout.String(), want)
		}
	}
}
