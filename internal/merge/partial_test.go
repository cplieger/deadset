package merge

import (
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

	merged, _ := mustMerge(t, inputs(planted(true), answeredTwin(true)))
	names := findingNames(merged)
	for _, want := range []string{"deadset-go:Dead", "deadset-go:ConfiguredRoot", "deadset-go:Pend", "deadset-ts:Pend"} {
		if !slices.Contains(names, want) {
			t.Errorf("Merge(answered) findings = %v, want %s among them", names, want)
		}
	}
	if !slices.ContainsFunc(merged.Findings, func(f report.Finding) bool { return f.Code == "DS9005" }) {
		t.Errorf("Merge(answered) findings = %v, want the stale edge of wire/Gone (DS9005)", names)
	}
	if len(merged.StaleSuppressions) != 1 || merged.Totals.CheckerFailures != 0 || len(merged.CheckerFailures) != 0 {
		t.Errorf("Merge(answered) = %d stale suppressions, %d checker failures (total %d), want 1, 0, 0",
			len(merged.StaleSuppressions), len(merged.CheckerFailures), merged.Totals.CheckerFailures)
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
			for _, entry := range merged.MergedFrom {
				want := report.Totals{}
				if entry.Name == "deadset-ts" {
					want.CheckerFailures = 1
				}
				if entry.Totals != want {
					t.Errorf("Merge(partial).merged_from[%s].totals = %+v, want %+v", entry.Name, entry.Totals, want)
				}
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

// Two inputs that stopped on one question give one merged entry, each input's
// own count staying in its merged_from entry.
func TestMergeOfTwoIdenticalStopsHoldsOneEntry(t *testing.T) {
	t.Parallel()

	other := stopped("src/legacy.js:120")
	other.Analyzer.Name = "deadset-ts-second"
	merged, _ := mustMerge(t, inputs(stopped("src/legacy.js:120"), other))
	if len(merged.CheckerFailures) != 1 || merged.Totals.CheckerFailures != 1 {
		t.Errorf("Merge(two identical stops) = %v (total %d), want one entry", merged.CheckerFailures, merged.Totals.CheckerFailures)
	}
	for _, entry := range merged.MergedFrom {
		if entry.Totals.CheckerFailures != 1 {
			t.Errorf("Merge(two identical stops).merged_from[%s].totals.checker_failures = %d, want 1", entry.Name, entry.Totals.CheckerFailures)
		}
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
