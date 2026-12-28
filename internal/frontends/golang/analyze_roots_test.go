package golang_test

import (
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// otherLanguageRoots configures one root of each other language beside a Go root
// that names nothing, which only the Go one is about.
const otherLanguageRoots = `{"target": {"kind": "application"}, "roots": {"patterns": [` +
	`"ts://@example/app/src/a.ts#main", "js://@example/app/b.js#x", "py://app#run", "go://example.com/app#Absent"]}}`

func TestAnalyzeReadsOnlyTheConfiguredRootsOfItsOwnLanguage(t *testing.T) {
	t.Parallel()
	dir := applicationModule(t, otherLanguageRoots)

	got := runAnalyze(t, dir)
	if got.code != vocab.ExitFindings {
		t.Fatalf("analyze with other languages' roots = %d, want %d\nstderr:\n%s", got.code, vocab.ExitFindings, got.stderr)
	}
	var unmatched []string
	for _, f := range envelopeAt(t, got.reportPath).Findings {
		if f.Code == vocab.UnmatchedRoot {
			unmatched = append(unmatched, f.Symbol.Ref)
		}
	}
	if want := []string{"go://example.com/app#Absent"}; !slices.Equal(unmatched, want) {
		t.Errorf("analyze with other languages' roots reported the unmatched roots %v, want %v", unmatched, want)
	}
}

// applicationModule writes a main package declaring an entry point, an
// initializer, an exported function and a test function, with document as its
// repository configuration.
func applicationModule(t *testing.T, document string) string {
	t.Helper()

	return writeModule(t, map[string]string{
		"go.mod": "module example.com/app\n\ngo 1.27.1\n",
		"app.go": "package main\n\nfunc main() {}\n\nfunc init() {}\n\n" +
			"// Helper is exported, and an application publishes nothing.\nfunc Helper() string { return \"\" }\n",
		"app_test.go":      "package main\n\nimport \"testing\"\n\nfunc TestHelper(t *testing.T) { _ = Helper() }\n",
		repositoryDocument: document,
	})
}
