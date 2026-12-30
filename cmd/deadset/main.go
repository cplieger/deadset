// Command deadset is the deadset dead-code analyzer. It detects the
// languages in a repository, runs each language's front end, decides every
// finding over the one graph they send, writes the report and returns one
// exit code. It never edits a source file.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/cplieger/deadset/v2/internal/config"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/host/run"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// runner runs one parsed command line. A non-nil error is printed and gives
// the exit code; otherwise the code is the one returned.
type runner func(ctx context.Context, stdout, stderr io.Writer) (int, error)

// binders defines, per verb, the verb's own options on a flag set and returns
// what runs the command line it parsed. Its setting options are config's.
var binders = map[string]func(c *command, set *flag.FlagSet) runner{
	"analyze":         (*command).bindAnalyze,
	"explain":         (*command).bindExplain,
	"print-config":    (*command).bindPrintConfig,
	"print-kept":      (*command).bindPrintKept,
	"print-languages": (*command).bindPrintLanguages,
	"version":         (*command).bindVersion,
}

// verbs is every verb of the orchestrator's row of cli.json, in its order.
var verbs = vocab.OrchestratorVerbs()

// command is this program's command line and the front ends its analyze
// runs.
type command struct {
	// frontEnds is the registry analyze runs, given where a worker's output
	// goes; nil runs [defaultFrontEnds].
	frontEnds func(stderr io.Writer) (*frontend.Registry, error)
	// grace is [stopGrace] where it is zero.
	grace time.Duration
}

func main() {
	os.Exit((&command{}).dispatch(os.Args[1:], os.Stdout, os.Stderr))
}

// dispatch runs the command line in args until an interrupt or a
// termination signal and returns the process exit code. It writes the verb's
// output to stdout and diagnostics to stderr, and never exits the process
// itself, so a test drives it directly.
func (c *command) dispatch(args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // a second signal ends the process at once, whatever it waits for
	return c.dispatchContext(ctx, args, stdout, stderr)
}

// dispatchContext is dispatch under ctx.
func (c *command) dispatchContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	top := flag.NewFlagSet(run.Product, flag.ContinueOnError)
	top.SetOutput(stderr)
	top.Usage = func() { fmt.Fprint(stderr, usage()) }
	if err := top.Parse(args); err != nil {
		return vocab.ExitUsage
	}
	name := top.Arg(0)
	at := slices.IndexFunc(verbs, func(v vocab.Verb) bool { return v.Name == name })
	switch {
	case name == "":
		top.Usage()
		return vocab.ExitUsage
	case at < 0:
		fmt.Fprintf(stderr, "%s: unknown command %q\n", run.Product, name)
		top.Usage()
		return vocab.ExitUsage
	}
	verb := &verbs[at]
	set, runVerb := c.flags(verb)
	set.SetOutput(stderr)
	set.Usage = func() { fmt.Fprint(stderr, verbUsage(verb)) }
	if err := set.Parse(top.Args()[1:]); err != nil {
		return vocab.ExitUsage
	}
	switch want := len(verb.Arguments); {
	case set.NArg() == want:
	case want == 0:
		fmt.Fprintf(stderr, "%s: %s takes no argument, got %q\n", run.Product, verb.Name, set.Arg(0))
		set.Usage()
		return vocab.ExitUsage
	default:
		fmt.Fprintf(stderr, "%s: %s takes %s, got %d arguments\n", run.Product, verb.Name, spelledArguments(verb.Arguments), set.NArg())
		set.Usage()
		return vocab.ExitUsage
	}

	code, err := c.untilStopped(ctx, func() (int, error) { return runVerb(ctx, stdout, stderr) })
	if err != nil {
		return failed(ctx, stderr, err, set.Usage)
	}
	return code
}

// stopGrace is how long a run may take to end by itself once it is told to stop, which
// lets it end its workers and remove what it wrote. A part of the analysis that never
// asks whether to go on is left behind then: the process ends with it.
const stopGrace = 2 * time.Second

// untilStopped is what verb answers, or the cause of ctx's end where verb goes on for
// longer than the grace after it.
func (c *command) untilStopped(ctx context.Context, verb func() (int, error)) (int, error) {
	type answer struct {
		err  error
		code int
	}
	answered := make(chan answer, 1)
	go func() {
		code, err := verb()
		answered <- answer{code: code, err: err}
	}()
	select {
	case a := <-answered:
		return a.code, a.err
	case <-ctx.Done():
	}
	select {
	case a := <-answered:
		return a.code, a.err
	case <-time.After(cmp.Or(c.grace, stopGrace)):
		return 0, context.Cause(ctx)
	}
}

// flags is the flag set of one verb, which defines exactly the options its
// row of cli.json lists. A binder that defines another set is a mistake in
// this command's own source, so it panics, failing every test that runs the
// verb.
func (c *command) flags(verb *vocab.Verb) (*flag.FlagSet, runner) {
	set := flag.NewFlagSet(run.Product+" "+verb.Name, flag.ContinueOnError)
	runVerb := binders[verb.Name](c, set)
	config.RegisterFlags(set, verb.Options)
	var defined []string
	set.VisitAll(func(f *flag.Flag) { defined = append(defined, f.Name) })
	if want := slices.Sorted(slices.Values(verb.Options)); !slices.Equal(defined, want) {
		panic(fmt.Sprintf("deadset %s: the verb defines the options %q, and cli.json lists %q", verb.Name, defined, want))
	}
	return set, runVerb
}

// usage is the usage text: every verb with its summary, the summaries
// aligned two spaces after the longest verb.
func usage() string {
	var text strings.Builder
	fmt.Fprintf(&text, "usage: %s <command> [options]\n\ncommands:\n", run.Product)
	width := 0
	for _, v := range verbs {
		width = max(width, len(v.Name))
	}
	for _, v := range verbs {
		fmt.Fprintf(&text, "  %-*s  %s\n", width, v.Name, v.Summary)
	}
	return text.String()
}

// verbUsage is one verb's usage text: its command line, its summary and each
// option with what it does.
func verbUsage(verb *vocab.Verb) string {
	var text, line strings.Builder
	fmt.Fprintf(&line, "usage: %s %s", run.Product, verb.Name)
	width := 0
	spelled := make([]string, len(verb.Options))
	for i, name := range verb.Options {
		o := vocab.OptionOf(name)
		spelled[i] = "--" + o.Name + "=" + strings.ToUpper(string(o.Value))
		fmt.Fprintf(&line, " [%s]", spelled[i])
		width = max(width, len(spelled[i]))
	}
	if len(verb.Arguments) > 0 {
		fmt.Fprintf(&line, " %s", spelledArguments(verb.Arguments))
	}
	fmt.Fprintf(&text, "%s\n\n%s\n", line.String(), verb.Summary)
	if len(verb.Options) > 0 {
		text.WriteString("\noptions:\n")
	}
	for i, name := range verb.Options {
		o := vocab.OptionOf(name)
		fmt.Fprintf(&text, "  %-*s  %s\n", width, spelled[i], o.Summary)
	}
	return text.String()
}

// spelledArguments names the arguments a verb takes, as its usage line
// spells them.
func spelledArguments(arguments []string) string {
	spelled := make([]string, len(arguments))
	for i, argument := range arguments {
		spelled[i] = strings.ToUpper(argument)
	}
	return strings.Join(spelled, " ")
}

func init() {
	for name := range binders {
		if !slices.ContainsFunc(verbs, func(v vocab.Verb) bool { return v.Name == name }) {
			panic(fmt.Sprintf("deadset: the verb %s has a binder, and cli.json lists no such verb", name))
		}
	}
	for _, v := range verbs {
		if binders[v.Name] == nil {
			panic(fmt.Sprintf("deadset: cli.json lists the verb %s, and this build binds none", v.Name))
		}
	}
}
