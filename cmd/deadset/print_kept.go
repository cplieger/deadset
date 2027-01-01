package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/host/run"
)

// keptAs is the word a line of print-kept opens with, by the tier of its reason.
var keptAs = map[graph.Tier]string{graph.TierCaller: "root", graph.TierExemption: "kept", graph.TierMark: "kept"}

// bindPrintKept binds the print-kept verb, which analyzes the target as analyze does and
// lists what the run read and what it keeps without a reference.
func (c *command) bindPrintKept(set *flag.FlagSet) runner {
	target := set.String("target", ".", "")
	scopePath := set.String(scopeOption, "", "")
	central := set.String("central", "", "")
	return func(ctx context.Context, stdout, stderr io.Writer) (int, error) {
		resolved, root, err := resolveConfiguration(ctx, set, *target, *central)
		if err != nil {
			return 0, err
		}
		result, err := c.run(ctx, stderr, &run.Request{Resolved: resolved, Root: root, Evidence: true}, *scopePath)
		if err != nil {
			return 0, err
		}
		_, err = io.WriteString(stdout, keptList(result))
		return 0, err
	}
}

// keptList is one line for each configuration the run read or could not build, one for
// each declaration and reason that keeps it, the readings of one declaration in several
// configurations as one, an exemption's with the evidence it rests on, one for each
// declaration only a test file's evidence speaks for, and one for each finding the report
// does not list.
func keptList(result *run.Result) string {
	var text strings.Builder
	listed := make(map[string]bool)
	once := func(line string) {
		if !listed[line] {
			listed[line] = true
			text.WriteString(line)
		}
	}
	for i := range result.Report.Configurations {
		fmt.Fprintf(&text, "configuration %s\n", result.Report.Configurations[i].ID)
	}
	for i := range result.Report.ConfigurationsNotBuilt {
		fmt.Fprintf(&text, "configuration %s: not built\n", result.Report.ConfigurationsNotBuilt[i].ID)
	}
	res, rests := result.Core, make(map[[2]string]bool)
	for i := range result.Evidence {
		one := &result.Evidence[i]
		rests[[2]string{one.Ref, one.Class}] = true
	}
	for _, one := range res.Kept() {
		if rests[[2]string{res.Ref(one.Node).Value, one.Reason}] {
			continue
		}
		at := ""
		if spans := res.Spans(one.Node); len(spans) > 0 {
			at = fmt.Sprintf(" %s:%d:%d", spans[0].Path, spans[0].Line, spans[0].Column)
		}
		once(fmt.Sprintf("%s%s %s %s: %s\n", keptAs[one.Tier], at, res.Kind(one.Node), res.Ref(one.Node).Value, one.Reason))
	}
	for i := range result.Evidence {
		one := &result.Evidence[i]
		as := "kept"
		if one.Test {
			as = "tested"
		}
		once(fmt.Sprintf("%s %s:%d:%d %s %s: %s\n", as, one.At.Path, one.At.Line, one.At.Column, one.Kind, one.Ref, evidence(one)))
	}
	for _, one := range result.Unlisted {
		fmt.Fprintf(&text, "withheld %s: %s, %s, by %s\n", one.Ref, one.Code, one.Confidence, one.By)
	}
	return text.String()
}

// evidence is what an exemption rests on: its class, one clause naming the evidence and
// the place it is written at.
func evidence(one *graph.Evidence) string {
	text := one.Class + ", " + one.Detail
	if one.Site != nil {
		text += fmt.Sprintf(" at %s:%d:%d", one.Site.Path, one.Site.Line, one.Site.Column)
	}
	return text
}
