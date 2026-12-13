// Command deadset-corpus runs and checks the corpus this repository holds.
//
//	deadset-corpus run --language=LANG [--worker=COMMAND] [--worker-build=ID] [--fixture=NAME ...] [--jobs=N] [--out=FILE]
//	deadset-corpus check
//	deadset-corpus cases --product=NAME -- PRODUCT [ARG ...]
//
// run answers every fixture rendered in the language through the host in
// this process, the JavaScript worker --worker names for TypeScript, and
// writes the results; it exits 1 when the corpus result is
// fail. check names every defect of the corpus and exits 1 on one. cases runs
// every command-line vector naming the product and exits 1 on a failed one.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang"
	schema "github.com/cplieger/deadset/v2/internal/frontends/proto"
	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

const usage = "usage: deadset-corpus run --language=LANG [--worker=COMMAND] [--worker-build=ID] [--fixture=NAME ...] [--jobs=N] [--out=FILE]\n" +
	"       deadset-corpus check\n" +
	"       deadset-corpus cases --product=NAME -- PRODUCT [ARG ...]"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "run":
		return runCorpus(ctx, args[1:], stdout, stderr)
	case "check":
		if len(args) != 1 {
			fmt.Fprintln(stderr, usage)
			return 2
		}
		errs := corpus.Check(contract.Corpus())
		for _, err := range errs {
			fmt.Fprintln(stderr, err)
		}
		if len(errs) > 0 {
			return 1
		}
		return 0
	case "cases":
		return cases(ctx, args[1:], stdout, stderr)
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
}

type names []string

func (n *names) String() string     { return strings.Join(*n, ",") }
func (n *names) Set(v string) error { *n = append(*n, v); return nil }

func runCorpus(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("deadset-corpus run", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() { fmt.Fprintln(stderr, usage) }
	language := set.String("language", "", "the language whose renderings the host answers")
	worker := set.String("worker", "", "the JavaScript worker the host runs for TypeScript")
	build := set.String("worker-build", "unbuilt", "the build identity the worker states")
	jobs := set.Int("jobs", runtime.NumCPU(), "how many fixtures run at once")
	out := set.String("out", "", "the file the results document is written to; standard output where absent")
	var fixtures names
	set.Var(&fixtures, "fixture", "one fixture to answer; every selected one where absent")
	if err := set.Parse(args); err != nil {
		return 2
	}
	if *language == "" || set.NArg() != 0 {
		set.Usage()
		return 2
	}
	fronts := []frontend.FrontEnd{golang.New(), schema.New(corpus.HostVersion)}
	if *worker != "" {
		fronts = append(fronts, &frontend.Worker{Lang: vocab.TS, Command: *worker, Identity: *build})
	}
	registry, err := frontend.NewRegistry(fronts...)
	if err != nil {
		fmt.Fprintln(stderr, "deadset-corpus:", err)
		return 3
	}
	for _, kv := range corpus.HostEnvironment {
		name, value, _ := strings.Cut(kv, "=")
		_ = os.Setenv(name, value)
	}
	options := corpus.Options{Fixtures: fixtures, Jobs: *jobs}
	results, err := corpus.Run(ctx, contract.Corpus(), &corpus.Analyzer{Host: corpus.InProcess(registry), Language: *language}, options)
	if err != nil {
		fmt.Fprintln(stderr, "deadset-corpus:", err)
		return 3
	}
	data, err := corpus.Encode(results)
	if err != nil {
		fmt.Fprintln(stderr, "deadset-corpus:", err)
		return 3
	}
	if err := writeResults(ctx, stdout, *out, data); err != nil {
		fmt.Fprintln(stderr, "deadset-corpus:", err)
		return 3
	}
	fmt.Fprintf(stderr, "%s %s: %d fixtures, %d pass, %d fail, %d pending\n", results.Language, results.Result,
		results.Totals.Fixtures, results.Totals.Pass, results.Totals.Fail, results.Totals.Pending)
	if results.Result != corpus.Pass {
		return 1
	}
	return 0
}

// writeResults writes the results document to the file out, or to stdout
// where out is empty.
func writeResults(ctx context.Context, stdout io.Writer, out string, data []byte) error {
	if out == "" {
		_, err := stdout.Write(data)
		return err
	}
	absolute, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	_, err = filesafe.WriteFile(ctx, absolute, data)
	return err
}

func cases(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	set := flag.NewFlagSet("deadset-corpus cases", flag.ContinueOnError)
	set.SetOutput(stderr)
	set.Usage = func() { fmt.Fprintln(stderr, usage) }
	product := set.String("product", "", "the product the cases name")
	if err := set.Parse(args); err != nil {
		return 2
	}
	if *product == "" || set.NArg() == 0 {
		set.Usage()
		return 2
	}
	results, err := corpus.RunCases(ctx, contract.Vectors(), *product, &corpus.Analyzer{Command: set.Args()})
	if err != nil {
		fmt.Fprintln(stderr, "deadset-corpus:", err)
		return 3
	}
	failed := false
	for _, result := range results {
		fmt.Fprintf(stdout, "%s\t%s\t%s\n", result.Result, result.Case, result.Message)
		failed = failed || result.Result == corpus.Fail
	}
	if failed {
		return 1
	}
	return 0
}
