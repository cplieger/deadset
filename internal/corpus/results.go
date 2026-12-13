package corpus

import (
	"encoding/json"
)

// The results a fixture and an expectation end as, and Skipped, the result
// of a command-line case whose run needs a worker the caller has not
// installed.
const (
	Pass    = "pass"
	Fail    = "fail"
	Pending = "pending"
	Skipped = "skipped"
)

// Results is what one run answered: the language whose renderings the analyzer
// answered, the result over every fixture, the counts and one row per fixture.
type Results struct { //nolint:govet // the members in the order Encode writes them
	Language string          `json:"language"`
	Result   string          `json:"result"`
	Totals   Totals          `json:"totals"`
	Fixtures []FixtureResult `json:"fixtures"`
}

// Totals is the fixture count by result.
type Totals struct {
	Fixtures int `json:"fixtures"`
	Pass     int `json:"pass"`
	Fail     int `json:"fail"`
	Pending  int `json:"pending"`
}

// FixtureResult is one fixture's row.
type FixtureResult struct { //nolint:govet // the members in the order Encode writes them
	Fixture      string              `json:"fixture"`
	Result       string              `json:"result"`
	Expectations []ExpectationResult `json:"expectations"`
	Unexpected   []Unexpected        `json:"unexpected"`
	Message      string              `json:"message,omitempty"`
}

// ExpectationResult is one expectation's row.
type ExpectationResult struct { //nolint:govet // the members in the order Encode writes them
	Symbol      string       `json:"symbol"`
	Result      string       `json:"result"`
	Actual      Answer       `json:"actual"`
	Suppression *Suppression `json:"suppression,omitempty"`
	Message     string       `json:"message,omitempty"`
}

// Answer is what the analyzer reported for one expectation, carrying only the
// members the row names, in the expectation file's vocabulary.
type Answer struct {
	Report            string     `json:"report"`
	SymbolKind        string     `json:"symbol_kind,omitempty"`
	Confidence        string     `json:"confidence,omitempty"`
	ReachabilityClass string     `json:"reachability_class,omitempty"`
	LivenessRelation  string     `json:"liveness_relation,omitempty"`
	Fixability        string     `json:"fixability,omitempty"`
	Configurations    []string   `json:"configurations,omitempty"`
	RetainedBy        []string   `json:"retained_by,omitempty"`
	Details           *Details   `json:"details,omitempty"`
	Component         *Component `json:"component,omitempty"`
	Beside            []Beside   `json:"beside,omitempty"`
}

// Suppression is the second phase's outcome for one row.
type Suppression struct {
	Suppressed bool `json:"suppressed"`
	Stale      bool `json:"stale"`
}

// Unexpected is one finding or record no expectation names, by the rendering's path.
type Unexpected struct { //nolint:govet // the members in the order Encode writes them
	File   string `json:"file"`
	Line   int    `json:"line"`
	Report string `json:"report"`
}

// Encode renders results as JSON: two-space indentation and a final newline.
func Encode(results *Results) ([]byte, error) {
	data, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// tally sets the totals and the overall result from the fixture rows.
func (r *Results) tally() {
	r.Totals = Totals{Fixtures: len(r.Fixtures)}
	for _, row := range r.Fixtures {
		switch row.Result {
		case Pass:
			r.Totals.Pass++
		case Fail:
			r.Totals.Fail++
		case Pending:
			r.Totals.Pending++
		}
	}
	r.Result = Pass
	if r.Totals.Fail > 0 {
		r.Result = Fail
	}
}
