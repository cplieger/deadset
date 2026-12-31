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
		result, err := c.run(ctx, stderr, &run.Request{Resolved: resolved, Root: root}, *scopePath)
		if err != nil {
			return 0, err
		}
		_, err = io.WriteString(stdout, keptList(result))
		return 0, err
	}
}

// keptList is one line for each configuration the run read or could not build, one for
// each declaration and reason that keeps it, the readings of one declaration in several
// configurations as one, and one for each finding the report does not list.
func keptList(result *run.Result) string {
	var text strings.Builder
	for i := range result.Report.Configurations {
		fmt.Fprintf(&text, "configuration %s\n", result.Report.Configurations[i].ID)
	}
	for i := range result.Report.ConfigurationsNotBuilt {
		fmt.Fprintf(&text, "configuration %s: not built\n", result.Report.ConfigurationsNotBuilt[i].ID)
	}
	res, listed := result.Core, make(map[string]bool)
	for _, one := range res.Kept() {
		at := ""
		if spans := res.Spans(one.Node); len(spans) > 0 {
			at = fmt.Sprintf(" %s:%d:%d", spans[0].Path, spans[0].Line, spans[0].Column)
		}
		line := fmt.Sprintf("%s%s %s %s: %s\n", keptAs[one.Tier], at, res.Kind(one.Node), res.Ref(one.Node).Value, one.Reason)
		if !listed[line] {
			listed[line] = true
			text.WriteString(line)
		}
	}
	for _, one := range result.Unlisted {
		fmt.Fprintf(&text, "withheld %s: %s, %s, by %s\n", one.Ref, one.Code, one.Confidence, one.By)
	}
	return text.String()
}
