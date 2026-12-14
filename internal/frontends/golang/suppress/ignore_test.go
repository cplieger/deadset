package suppress

import (
	"testing"
)

// entryOutcome is what a reader makes of one entry.
type entryOutcome string

const (
	outcomeRecord    entryOutcome = "a record"
	outcomeNoReason  entryOutcome = "DS9001"
	outcomeUnscoped  entryOutcome = "DS9002"
	outcomeMalformed entryOutcome = "malformed"
)

// entryOutcomes maps one rule of the corpus vocabulary to what a reader makes of
// a case under it: the outcome for an accepted case and the outcome for a refused
// one.
func entryOutcomes() map[string][2]entryOutcome {
	return map[string][2]entryOutcome{
		"entry-shape":     {outcomeRecord, outcomeMalformed},
		"row-shape":       {outcomeRecord, outcomeMalformed},
		"reason-required": {outcomeRecord, outcomeNoReason},
		"reason-text":     {outcomeRecord, outcomeNoReason},
		"path-required":   {outcomeRecord, outcomeUnscoped},
		"path-form":       {outcomeRecord, outcomeMalformed},
		"symbol-form":     {outcomeRecord, outcomeMalformed},
		"code-form":       {outcomeRecord, outcomeMalformed},
		"closed-keys":     {outcomeRecord, outcomeMalformed},
		"value-type":      {outcomeRecord, outcomeMalformed},
	}
}

func TestIgnoreFileHasAnArmForEveryPublishedRuleAndNoneTheCorpusLacks(t *testing.T) {
	exercised := make(map[string]bool)
	for _, kind := range []string{"ignore-entry", "baseline-row"} {
		for _, c := range readCorpus(t, kind) {
			exercised[c.Rule] = true
		}
	}
	declared := entryOutcomes()
	for rule := range exercised {
		if _, ok := declared[rule]; !ok {
			t.Errorf("the published corpus exercises rule %s and no outcome is declared for it", rule)
		}
	}
	for rule := range declared {
		if !exercised[rule] {
			t.Errorf("an outcome is declared for rule %s, which the published corpus does not exercise", rule)
		}
	}
}
