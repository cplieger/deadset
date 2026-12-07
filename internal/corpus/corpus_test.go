package corpus_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontends/proto/protocorpus"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// tsVariable names the deadset-ts executable built from this tree; the TS
// cases skip where it is unset, since go test cannot build the npm package.
const tsVariable = "DEADSET_TS"

// commands are the executables that answer the corpus as a process, by
// language: TestMain builds deadset-go from this tree.
var commands = map[string]string{}

// TestMain runs none of this package's tests on Windows, where the host is not
// supported: the runner's tests start shell-script analyzers.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		fmt.Println("skip: this package's tests run on Linux and macOS")
		os.Exit(0)
	}
	os.Exit(run(m))
}

// run is TestMain's body, written so that the removal of the binary runs
// before the exit.
func run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "deadset-corpus")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create the binary directory: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binary := filepath.Join(dir, "deadset-go")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", binary, "../../cmd/deadset-go")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build deadset-go: %v\n%s", err, out)
		return 1
	}
	commands[string(vocab.Go)] = binary
	if ts := os.Getenv(tsVariable); ts != "" {
		commands[string(vocab.TS)] = ts
	}
	return m.Run()
}

// gapsFiles are the gaps documents the products declare, by language.
var gapsFiles = map[string]string{
	string(vocab.Go): filepath.Join("..", "frontends", "golang", "conformance.json"),
	string(vocab.TS): filepath.Join("..", "frontends", "js", "npm", "conformance.json"),
}

// TestCorpus answers every fixture in every language its expectation file
// lists, one subtest each, named <fixture>/<language>.
func TestCorpus(t *testing.T) {
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		t.Fatalf("Setup: corpus.Load: %v", err)
	}
	for _, fixture := range fixtures {
		t.Run(fixture.Name, func(t *testing.T) {
			t.Parallel()
			for _, language := range fixture.Expect.Languages {
				t.Run(language, func(t *testing.T) {
					t.Parallel()
					answerFixture(t, fixture.Name, language)
				})
			}
		})
	}
}

func answerFixture(t *testing.T, fixture, language string) {
	t.Helper()
	analyzer := corpus.Analyzer{Language: language}
	if language == string(vocab.Proto) {
		analyzer.InProcess = protocorpus.Answer
	} else {
		command, ok := commands[language]
		if !ok {
			t.Skipf("%s is not set", tsVariable)
		}
		analyzer.Command = []string{command}
	}
	options := corpus.Options{Fixtures: []string{fixture}, Scratch: t.TempDir()}
	if path, declared := gapsFiles[language]; declared {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		var gaps corpus.Gaps
		if err := corpus.DecodeStrict(data, &gaps); err != nil {
			t.Fatalf("Setup: decode %s: %v", path, err)
		}
		options.Gaps = gaps.Gaps
	}
	results, err := corpus.Run(t.Context(), contract.Corpus(), analyzer, options)
	if err != nil {
		t.Fatalf("corpus.Run = %v", err)
	}
	if len(results.Fixtures) != 1 {
		t.Fatalf("corpus.Run answered %d fixtures, want %s alone", len(results.Fixtures), fixture)
	}
	row := results.Fixtures[0]
	switch row.Result {
	case corpus.Pending:
		t.Skipf("pending: %s", row.Message)
	case corpus.Fail:
		if row.Message != "" {
			t.Error(row.Message)
		}
	}
	for _, held := range row.Expectations {
		if held.Result == corpus.Fail || held.Message == corpus.StaleGap {
			t.Errorf("%s %s: %s", held.Symbol, held.Result, held.Message)
		}
	}
	for _, one := range row.Unexpected {
		t.Errorf("%s at %s:%d, which no expectation names", one.Report, one.File, one.Line)
	}
}
