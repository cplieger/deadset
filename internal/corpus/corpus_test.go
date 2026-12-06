package corpus_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontends/proto/protocorpus"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// commands are the products this repository builds that answer the corpus as
// a process, by language: the run finds each on PATH.
var commands = map[string]string{
	string(vocab.Go): "deadset-go",
	string(vocab.TS): "deadset-ts",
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
		command, err := exec.LookPath(commands[language])
		if err != nil {
			t.Skipf("%s is not on PATH", commands[language])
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
