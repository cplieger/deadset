package merge

import (
	"bytes"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/report"
)

// stopped is a TypeScript analyzer's report whose analysis a failed checker
// question stopped: no record, the stop named, every count 0 but its own.
func stopped(location string) *report.Report {
	r := analyzerReport("deadset-ts", "ts")
	r.CheckerFailures = []report.CheckerFailure{{Configuration: "linux-amd64", Question: "getSymbolAtLocation", Location: location}}
	r.Totals.CheckerFailures = 1
	return r
}

// planted is a Go report holding one of each verdict a merge publishes from a
// surviving input: a dead finding, a stale suppression, a dead evaluation of
// wire/Pend whose other side is TypeScript's (when withPair is true), an
// evaluation of wire/Gone that no input evaluates otherwise and reads absent,
// so step 5 reports the edge, and an unmatched root.
func planted(withPair bool) *report.Report {
	r := analyzerReport("deadset-go", "go")
	root := finding("deadset-go/c-4", "roots.go", 9, "ConfiguredRoot")
	root.Code, root.Kind = "DS9004", "unmatched-root"
	r.Findings = []report.Finding{finding("deadset-go/c-1", "dead.go", 3, "Dead"), root}
	r.StaleSuppressions = []report.StaleSuppression{stale("main.go", 7, "go://example.com/app#Kept")}
	r.EdgeEvaluations = []report.EdgeEvaluation{evaluation("wire/Gone", report.SideProvides, report.StateAbsent)}
	if withPair {
		r.EdgeEvaluations = append(r.EdgeEvaluations, pending("wire/Pend", report.SideProvides, finding("deadset-go/c-2", "wire.go", 5, "Pend")))
		r.Totals.Pending = 1
	}
	return r
}

// answeredTwin is the TypeScript report of the same run answered: it evaluates
// wire/Pend's other side dead, so the pending finding is promoted.
func answeredTwin(withPair bool) *report.Report {
	r := analyzerReport("deadset-ts", "ts")
	if withPair {
		r.EdgeEvaluations = []report.EdgeEvaluation{pending("wire/Pend", report.SideUsedBy, finding("deadset-ts/c-3", "src/pend.ts", 2, "Pend"))}
		r.Totals.Pending = 1
	}
	return r
}

// The answered twin publishes every planted verdict, so the partial case
// below cannot pass by the planted records being silent on their own: the
// dead finding, the unmatched root, the promoted pending pair, the stale
// edge of wire/Gone and the stale suppression.
func TestMergeOfThePlantedRunAnsweredPublishesEveryPlantedVerdict(t *testing.T) {
	t.Parallel()

	merged, written := mustMerge(t, inputs(planted(true), answeredTwin(true)))
	names := findingNames(merged)
	for _, want := range []string{"deadset-go:Dead", "deadset-go:ConfiguredRoot", "deadset-go:Pend", "deadset-ts:Pend"} {
		if !slices.Contains(names, want) {
			t.Errorf("Merge(answered) findings = %v, want %s among them", names, want)
		}
	}
	if !slices.ContainsFunc(merged.Findings, func(f report.Finding) bool { return f.Code == "DS9005" }) {
		t.Errorf("Merge(answered) findings = %v, want the stale edge of wire/Gone (DS9005)", names)
	}
	if len(merged.StaleSuppressions) != 1 || merged.Totals.CheckerFailures != 0 || !bytes.Contains(written, []byte(`"checker_failures": [],`)) {
		t.Errorf("Merge(answered) = %d stale suppressions, checker failures %v (total %d), want 1, [] and 0",
			len(merged.StaleSuppressions), merged.CheckerFailures, merged.Totals.CheckerFailures)
	}
}

// A partial input stops every verdict of the merge (admission rule 9): the
// surviving Go input's records reach the merge and none is published, no
// stale edge or unmatched root is reported, the stop is carried, and no count
// of anything withheld survives, in the totals or in merged_from. The case
// runs with and without the pending pair, so an unresolved-edge refusal
// cannot hide a merge that publishes from a partial input.
func TestMergeOfAPartialInputPublishesNoVerdict(t *testing.T) {
	t.Parallel()

	for _, withPair := range []bool{true, false} {
		t.Run(map[bool]string{true: "with-the-pending-pair", false: "without-the-pending-pair"}[withPair], func(t *testing.T) {
			t.Parallel()

			goReport := planted(withPair)
			goReport.Totals.SuppressionsInEffect, goReport.Totals.ReasonsRecorded = 2, 2
			goReport.Totals.Withheld = report.Withheld{Possible: 3}
			merged, _ := mustMerge(t, inputs(goReport, stopped("src/legacy.js:120")))
			if len(merged.Findings) != 0 || len(merged.StaleSuppressions) != 0 || len(merged.EdgeEvaluations) != 0 {
				t.Errorf("Merge(partial) = %v findings, %d stale suppressions, %d evaluations, want none",
					findingNames(merged), len(merged.StaleSuppressions), len(merged.EdgeEvaluations))
			}
			want := []report.CheckerFailure{{Configuration: "linux-amd64", Question: "getSymbolAtLocation", Location: "src/legacy.js:120"}}
			if !slices.Equal(merged.CheckerFailures, want) {
				t.Errorf("Merge(partial).checker_failures = %v, want %v", merged.CheckerFailures, want)
			}
			if zero := (report.Totals{CheckerFailures: 1}); merged.Totals != zero {
				t.Errorf("Merge(partial).totals = %+v, want %+v", merged.Totals, zero)
			}
			entries := []report.InputReport{{Name: "deadset-go"}, {Name: "deadset-ts", Totals: report.Totals{CheckerFailures: 1}}}
			if !slices.EqualFunc(merged.MergedFrom, entries, func(a, b report.InputReport) bool { return a.Name == b.Name && a.Totals == b.Totals }) {
				t.Errorf("Merge(partial).merged_from = %+v, want the Go and TypeScript entries, every count 0 but the stop", merged.MergedFrom)
			}
		})
	}
}

// A partial merge still carries a provider's declared gaps, which state a
// capability, not a verdict, each under its provider's name.
func TestMergeOfAPartialInputCarriesTheDeclaredGaps(t *testing.T) {
	t.Parallel()

	provider := analyzerReport("deadset-go", "go")
	provider.DeclaredGaps = []report.DeclaredGap{gap("struct-tags")}
	merged, _ := mustMerge(t, inputs(provider, stopped("src/legacy.js:120")))
	if len(merged.DeclaredGaps) != 1 || merged.DeclaredGaps[0].Analyzer != "deadset-go" {
		t.Errorf("Merge(partial).declared_gaps = %+v, want the provider's one gap under its name", merged.DeclaredGaps)
	}
}

// Two inputs that stopped on one question give one merged entry, and two that
// stopped on different questions in one configuration give both, in order;
// each input's own count stays in its merged_from entry.
func TestMergeHoldsOneEntryPerDistinctStop(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name, other string
		want        []string
	}{
		{name: "one-question", other: "src/legacy.js:120", want: []string{"src/legacy.js:120"}},
		{name: "two-questions-one-configuration", other: "src/app.js:40", want: []string{"src/app.js:40", "src/legacy.js:120"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			second := stopped(c.other)
			second.Analyzer.Name = "deadset-ts-second"
			merged, _ := mustMerge(t, inputs(stopped("src/legacy.js:120"), second))
			locations := make([]string, len(merged.CheckerFailures))
			for i := range merged.CheckerFailures {
				locations[i] = merged.CheckerFailures[i].Location
			}
			if !slices.Equal(locations, c.want) || merged.Totals.CheckerFailures != len(c.want) {
				t.Errorf("Merge(%s) = %v (total %d), want the stops at %v", c.name, merged.CheckerFailures, merged.Totals.CheckerFailures, c.want)
			}
			names := make([]string, len(merged.MergedFrom))
			for i, entry := range merged.MergedFrom {
				names[i] = entry.Name
				if entry.Totals != (report.Totals{CheckerFailures: 1}) {
					t.Errorf("Merge(%s).merged_from[%s].totals = %+v, want the one stop it wrote", c.name, entry.Name, entry.Totals)
				}
			}
			if !slices.Equal(names, []string{"deadset-ts", "deadset-ts-second"}) {
				t.Errorf("Merge(%s).merged_from = %v, want both inputs", c.name, names)
			}
		})
	}
}

// The binding pass publishes nothing either: the published case whose dead
// schema record every binding reads unreferenced promotes its finding when
// answered, and none once its TypeScript input is partial.
func TestMergeOfAPartialInputPromotesNoBinding(t *testing.T) {
	t.Parallel()

	answered := readCase(t, "binding-all-unreferenced")
	merged, err := Merge(answered.inputs, &answered.caller)
	if err != nil || len(merged.Findings) == 0 {
		t.Fatalf("Setup: Merge(binding-all-unreferenced) = %v findings, %v; want the promoted finding", findingNames(merged), err)
	}
	partial := readCase(t, "binding-all-unreferenced")
	ts := slices.IndexFunc(partial.inputs, func(in Input) bool { return in.Report.Analyzer.Name == "deadset-ts" })
	if ts < 0 {
		t.Fatalf("Setup: binding-all-unreferenced holds no deadset-ts input")
	}
	cut := *partial.inputs[ts].Report
	cut.Findings, cut.EdgeEvaluations, cut.StaleSuppressions = []report.Finding{}, []report.EdgeEvaluation{}, []report.StaleSuppression{}
	cut.CheckerFailures = []report.CheckerFailure{{Configuration: cut.Configurations[0].ID, Question: "getTypeAtLocation", Location: "src/client.ts:40"}}
	cut.Totals = report.Totals{CheckerFailures: 1}
	partial.inputs[ts].Report = &cut
	merged, err = Merge(partial.inputs, &partial.caller)
	if err != nil {
		t.Fatalf("Merge(binding-all-unreferenced, TypeScript partial) = %v, want a report", err)
	}
	if len(merged.Findings) != 0 || merged.Totals.CheckerFailures != 1 {
		t.Errorf("Merge(binding-all-unreferenced, TypeScript partial) = %v findings, %d checker failures, want none and 1",
			findingNames(merged), merged.Totals.CheckerFailures)
	}
}
