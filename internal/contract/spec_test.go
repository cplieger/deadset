package contract_test

import (
	"encoding/json"
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
)

// jsonFiles lists every *.json path under root in fsys, in walk order.
func jsonFiles(fsys fs.FS, root string) ([]string, error) {
	var paths []string
	err := fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && path.Ext(p) == ".json" {
			paths = append(paths, p)
		}
		return nil
	})
	return paths, err
}

// subtestName maps an embedded path to a name -run can select: the runner
// treats "/" as the subtest separator.
func subtestName(p string) string {
	return strings.ReplaceAll(p, "/", "_")
}

func TestEmbeddedJSONDecodes(t *testing.T) {
	trees := []struct {
		fsys fs.FS
		name string
		root string
	}{
		{name: "contract", fsys: contract.FS, root: "contract"},
		{name: "corpus", fsys: contract.Corpus(), root: "corpus"},
		{name: "vectors", fsys: contract.Vectors(), root: "vectors"},
	}
	for _, tree := range trees {
		paths, err := jsonFiles(tree.fsys, tree.root)
		if err != nil {
			t.Fatalf("Setup: walking %s: %v", tree.name, err)
		}
		for _, p := range paths {
			t.Run(subtestName(p), func(t *testing.T) {
				data, err := fs.ReadFile(tree.fsys, p)
				if err != nil {
					t.Fatalf("Setup: fs.ReadFile(%q): %v", p, err)
				}
				var doc any
				if err = json.Unmarshal(data, &doc); err != nil {
					t.Errorf("json.Unmarshal(%q) = %v, want a valid JSON document", p, err)
				}
			})
		}
	}
}

func TestContractDocumentsAreObjects(t *testing.T) {
	paths := []string{
		"contract/contract.json",
		"contract/exit-codes.json",
	}
	for _, p := range paths {
		t.Run(subtestName(p), func(t *testing.T) {
			data, err := fs.ReadFile(contract.FS, p)
			if err != nil {
				t.Fatalf("fs.ReadFile(Contract, %q) = %v, want the document present", p, err)
			}
			var doc map[string]any
			if err = json.Unmarshal(data, &doc); err != nil {
				t.Fatalf("json.Unmarshal(%q) = %v, want a JSON object", p, err)
			}
			if len(doc) == 0 {
				t.Errorf("json.Unmarshal(%q) = %v, want a non-empty JSON object", p, doc)
			}
		})
	}
}
