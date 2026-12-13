package golang

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
)

// product is the command's name, which the command-line vectors name.
const product = "deadset-go"

// binary is the command, built once by TestMain with no version control state
// stamped, so the version it states is the development version at every commit.
var binary string

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

// run is TestMain's body, written so that the removal of the binary runs before
// the exit.
func run(m *testing.M) int {
	dir, err := sandbox.MkdirTemp("", "deadset-go-conformance")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create the binary directory: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binary = filepath.Join(dir, product)
	build := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", binary, "../../../cmd/deadset-go")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build the command: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// TestCommandLineVectors runs every command-line vector naming this analyzer
// through the built command; a pending case reports what it awaits.
func TestCommandLineVectors(t *testing.T) {
	t.Parallel()
	results, err := corpus.RunCases(t.Context(), contract.Vectors(), product, &corpus.Analyzer{Command: []string{binary}})
	if err != nil {
		t.Fatalf("corpus.RunCases = %v", err)
	}
	if len(results) == 0 {
		t.Fatal("no command-line vector names this analyzer")
	}
	for _, result := range results {
		if result.Result == corpus.Fail {
			t.Errorf("%s: %s", result.Case, result.Message)
		}
	}
}
