package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/host/run"
)

// maxPartialMatches bounds the refs a refused explanation offers, so a
// misspelling over a large graph prints a list a reader can scan.
const maxPartialMatches = 20

// explainFlags is what one explain command line asked for.
type explainFlags struct {
	*command
	set                        *flag.FlagSet
	target, scopePath, central string
}

// bindExplain binds the explain verb, which analyzes the target as analyze
// does and says why the declarations its argument names are live or dead.
func (c *command) bindExplain(set *flag.FlagSet) runner {
	e := &explainFlags{command: c, set: set}
	set.StringVar(&e.target, "target", ".", "")
	set.StringVar(&e.scopePath, scopeOption, "", "")
	set.StringVar(&e.central, "central", "", "")
	return e.explain
}

// explain runs the analysis, then writes the explanation of the public ref
// the argument names. A ref no declaration of the run carries is a command
// line the run refuses.
func (e *explainFlags) explain(ctx context.Context, stdout, stderr io.Writer) (int, error) {
	resolved, root, err := resolveConfiguration(ctx, e.set, e.target, e.central)
	if err != nil {
		return 0, err
	}
	// The cap only shortens the list, so lifting it lists every finding
	// about the symbol without changing what is decided.
	resolved.Config.Reporters.MaxFindings = 0
	result, err := e.run(ctx, stderr, &run.Request{Resolved: resolved, Root: root, Evidence: true}, e.scopePath)
	if err != nil {
		return 0, err
	}
	symbol := e.set.Arg(0)
	nodes := result.Core.Nodes(graph.Bytes(symbol))
	if len(nodes) == 0 {
		return 0, &usageError{err: unknownSymbol(result.Core, symbol)}
	}
	_, err = io.WriteString(stdout, explanation(result, symbol, nodes))
	return 0, err
}

// unknownSymbol is the refusal of a ref no declaration carries, with the
// refs that contain it, ignoring letter case.
func unknownSymbol(res *core.Result, symbol string) error {
	var text strings.Builder
	fmt.Fprintf(&text, "%q is the public ref of no declaration of the run", symbol)
	folded := strings.ToLower(symbol)
	matched := 0
	for _, ref := range res.Refs() {
		if !strings.Contains(strings.ToLower(ref.Value), folded) {
			continue
		}
		if matched == maxPartialMatches {
			text.WriteString("\n  and more")
			break
		}
		if matched == 0 {
			text.WriteString("; the refs that contain it:")
		}
		matched++
		fmt.Fprintf(&text, "\n  %s", ref.Value)
	}
	return errors.New(text.String())
}

// explanation is what the run decided about the declarations carrying one
// public ref: whether the ref is live, each declaration with the facts it
// holds and the path that gives it its strongest one, from the declaration
// back to the seed, then each finding about the ref, listed or withheld.
func explanation(result *run.Result, symbol string, nodes []int) string {
	res := result.Core
	var text strings.Builder
	fmt.Fprintf(&text, "symbol: %s\n", symbol)
	answer := "dead"
	if res.Live(graph.Bytes(symbol)) {
		answer = "live"
	}
	fmt.Fprintf(&text, "answer: %s\n", answer)
	for _, n := range nodes {
		writeDeclaration(&text, res, n)
	}
	for i := range result.Evidence {
		if one := &result.Evidence[i]; one.Ref == symbol {
			fmt.Fprintf(&text, "%s: %s at %s:%d:%d, %s\n", one.As, one.Kind, one.At.Path, one.At.Line, one.At.Column, evidence(one))
		}
	}
	findings := 0
	for i := range result.Report.Findings {
		if f := &result.Report.Findings[i]; f.Symbol.Ref == symbol {
			findings++
			fmt.Fprintf(&text, "finding: %s %s at %s:%d:%d, %s\n", f.Code, f.Kind, f.Position.Path, f.Position.Line, f.Position.Column, f.Confidence)
		}
	}
	for _, u := range result.Unlisted {
		if u.Ref == symbol {
			findings++
			fmt.Fprintf(&text, "withheld: %s, %s, by %s\n", u.Code, u.Confidence, u.By)
		}
	}
	if findings == 0 {
		text.WriteString("findings: none\n")
	}
	return text.String()
}

// writeDeclaration writes one declaration: its language, kind, site and
// configurations, the facts it holds, and the steps of its explanation.
func writeDeclaration(text *strings.Builder, res *core.Result, n int) {
	fmt.Fprintf(text, "declaration: %s %s", res.Language(n), res.Kind(n))
	if spans := res.Spans(n); len(spans) > 0 {
		fmt.Fprintf(text, " at %s:%d:%d", spans[0].Path, spans[0].Line, spans[0].Column)
	}
	text.WriteString("\n")
	if configs := res.Configurations(n); len(configs) > 0 {
		fmt.Fprintf(text, "  configurations: %s\n", strings.Join(configs, " "))
	}
	holds := res.Holds(n)
	if len(holds) == 0 {
		text.WriteString("  holds: nothing\n")
		return
	}
	held := make([]string, len(holds))
	for i, h := range holds {
		held[i] = string(h.Fact) + " at " + string(h.Tier)
	}
	fmt.Fprintf(text, "  holds: %s\n", strings.Join(held, ", "))
	for _, s := range res.Explain(n) {
		writeStep(text, res, &s)
	}
}

// writeStep writes one step of an explanation: the seed the path starts at,
// or the edge from another node, with its role where the core made it.
func writeStep(text *strings.Builder, res *core.Result, s *core.Step) {
	crossing := ""
	if s.Role != "" {
		crossing = ", crossing " + string(s.Role)
	}
	if s.Seed {
		fmt.Fprintf(text, "  seed: %s at %s by %s%s\n", s.Fact, s.Tier, s.Reason, crossing)
		return
	}
	fmt.Fprintf(text, "  step: %s at %s by %s%s, from %s\n", s.Fact, s.Tier, s.Reason, crossing, res.Ref(s.From).Value)
}
