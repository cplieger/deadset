package corpus_test

import (
	"cmp"
	"os"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	schema "github.com/cplieger/deadset/v2/internal/frontends/proto"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// tsVariable names the deadset-ts executable built from this tree; the TS
// cases skip where it is unset, since go test cannot build the npm package.
const tsVariable = "DEADSET_TS"

// tsBuildVariable names the build identity of the worker tsVariable names,
// which its hello must equal; a checkout's worker, never packed, is unbuilt.
const tsBuildVariable = "DEADSET_TS_BUILD"

// commands are the executables that answer the corpus as a process, by
// language: the JavaScript worker tsVariable names.
var commands = map[string]string{}

// TestMain sets the platform every fixture names as the host's, which the
// Go front end reads in this process, and reads the worker tsVariable names.
func TestMain(m *testing.M) {
	for _, kv := range corpus.HostEnvironment {
		name, value, _ := strings.Cut(kv, "=")
		_ = os.Setenv(name, value)
	}
	if ts := os.Getenv(tsVariable); ts != "" {
		commands[string(vocab.TS)] = ts
	}
	os.Exit(m.Run())
}

// hostRegistry is the front end of every language the host runs: Go and
// proto in this process, and the worker tsVariable names, without which a
// TypeScript fixture is skipped.
func hostRegistry(t *testing.T) *frontend.Registry {
	t.Helper()
	fronts := []frontend.FrontEnd{golang.New(), schema.New(corpus.HostVersion)}
	if ts, ok := commands[string(vocab.TS)]; ok {
		fronts = append(fronts, &frontend.Worker{Lang: vocab.TS, Command: ts, Identity: cmp.Or(os.Getenv(tsBuildVariable), "unbuilt")})
	}
	registry, err := frontend.NewRegistry(fronts...)
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return registry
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
	if _, ok := commands[language]; !ok && language == string(vocab.TS) {
		t.Skipf("%s is not set", tsVariable)
	}
	analyzer := corpus.Analyzer{Language: language, Host: corpus.InProcess(hostRegistry(t))}
	options := corpus.Options{Fixtures: []string{fixture}, Scratch: t.TempDir()}
	results, err := corpus.Run(t.Context(), contract.Corpus(), &analyzer, options)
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
		if held.Result == corpus.Fail {
			t.Errorf("%s %s: %s", held.Symbol, held.Result, held.Message)
		}
	}
	for _, one := range row.Unexpected {
		t.Errorf("%s at %s:%d, which no expectation names", one.Report, one.File, one.Line)
	}
}
