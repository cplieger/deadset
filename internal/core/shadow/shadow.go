// Package shadow compares a front end's published report, which today's
// sweep in that front end decides, with the findings the core decides over
// the graph the same run emitted, one row per difference, each classed by
// whether the core's answer is at least as safe.
package shadow

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/documents"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// The classes of a row. Superset is a fail-closed superset change: the core
// reports less, at a lower confidence, or with a deletion it vetoes, so its
// answer is at least as safe. Listed is a component-root difference of a
// finding both sides report at one confidence: it adds no finding and
// raises none, and the switch's report differential compares the field and
// blocks until it is resolved. Duplicate is one subject both sides report
// dead under two codes of one fixability, the core's at no higher
// confidence: the two rules that pick the code disagreed. Unclassified is any other difference, which
// fails the shadow until it is fixed or explained.
const (
	Superset     = "fail-closed-superset"
	Listed       = "listed-for-switch"
	Duplicate    = "explained-duplicate"
	Unclassified = "unclassified"
)

// Row is one difference: the target and language, the finding's code, subject
// and site, the field that differs with each side's value, and its class and
// the reason for it.
type Row struct {
	Target, Language, Code, Ref, Site, Field, Old, Core, Class, Reason string
}

// Header is the TSV header Write writes.
const Header = "target\tlanguage\tcode\tref\tsite\tfield\told\tcore\tclass\treason"

// finding is one finding of either side, by the key the two are matched on.
type finding struct {
	confidence string
	root       bool
	deletable  bool
}

// Solve folds a transfer file, frames or for TypeScript one payload per
// line, with its plan file beside it, into a core, gives it the edges
// document of the target directory and, for TypeScript, the roots cap the
// configuration file's ts.roots_complete sets, as the host does, and solves
// it.
func Solve(language, transfer, target, config string) (*core.Result, error) {
	data, err := os.ReadFile(transfer)
	if err != nil {
		return nil, err
	}
	var payloads [][]byte
	if language == string(vocab.TS) {
		payloads = bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	} else if payloads, err = frontend.ReadTransfer(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	c := core.New()
	b := graph.NewBuilder(language, c.Fold)
	if fed := frontend.Feed(b, payloads); fed != nil {
		return nil, fed
	}
	covered, err := b.Covered()
	if err != nil {
		return nil, err
	}
	c.Coverage(language, covered)
	plan, err := os.ReadFile(transfer + ".plan")
	if err != nil {
		return nil, err
	}
	var expected []struct {
		Subject, Configuration string
		Consumer               bool
	}
	if err := json.Unmarshal(plan, &expected); err != nil {
		return nil, err
	}
	for _, e := range expected {
		c.Expect(language, e.Subject, e.Configuration, e.Consumer)
	}
	if err := edgesOf(c, target); err != nil {
		return nil, err
	}
	if language == string(vocab.TS) {
		complete, err := rootsComplete(config)
		if err != nil {
			return nil, err
		}
		c.RootsCap(language, complete)
	}
	return c.Solve()
}

// rootsComplete is the ts.roots_complete a configuration file sets, false
// where it sets none or there is no file.
func rootsComplete(config string) (bool, error) {
	data, err := os.ReadFile(config)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var doc struct {
		TS struct {
			RootsComplete bool `json:"roots_complete"`
		} `json:"ts"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("read %s: %w", config, err)
	}
	return doc.TS.RootsComplete, nil
}

// edgesOf gives the core every entry of the target's edges document, in
// identifier order. A target with no document declares no edge.
func edgesOf(c *core.Core, target string) error {
	data, err := documents.Read(context.Background(), target, vocab.EdgesFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc struct {
		Edges map[string]struct {
			Provides string `json:"provides"`
			UsedBy   string `json:"used_by"`
		} `json:"edges"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("read %s: %w", vocab.EdgesFileName, err)
	}
	for _, id := range slices.Sorted(maps.Keys(doc.Edges)) {
		c.EdgesEntry(id, doc.Edges[id].Provides, doc.Edges[id].UsedBy)
	}
	return nil
}

// Off reads the severity a configuration file sets and reports whether it
// turns a code off: allow for the code, else for its family. No file turns
// nothing off.
func Off(config string) (func(code string) bool, error) {
	data, err := os.ReadFile(config)
	if errors.Is(err, fs.ErrNotExist) {
		return func(string) bool { return false }, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Severity map[string]vocab.Severity `json:"severity"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("read %s: %w", config, err)
	}
	return func(code string) bool {
		if s, ok := doc.Severity[code]; ok {
			return s == vocab.Allow
		}
		return doc.Severity[vocab.FamilyOf(vocab.Code(code))] == vocab.Allow
	}, nil
}

// wireFinding is what the shadow reads of one finding of a report.
type wireFinding struct {
	Component *struct {
		Root bool `json:"root"`
	} `json:"component"`
	Symbol *struct {
		Ref string `json:"ref"`
	} `json:"symbol"`
	Code       string `json:"code"`
	Confidence string `json:"confidence"`
	Fixability string `json:"fixability"`
	Position   struct {
		Path   string `json:"path"`
		Line   int    `json:"line"`
		Column int    `json:"column"`
	} `json:"position"`
}

// Compare is every difference between a report and the core's findings over
// the same run's graph: a finding one side reports and the other does not,
// and for a finding both report, its confidence, whether its subject is a
// root of its component where the subject falls, and whether it is
// deletable. Codes the core leaves
// to the host, the record codes, are not compared, and a core finding of a
// code the configuration's severity turns off is not published.
func Compare(target, language string, report []byte, r *core.Result, off func(code string) bool) ([]Row, error) {
	old, err := reported(report)
	if err != nil {
		return nil, err
	}
	got := map[[3]string]finding{}
	findings := r.Findings()
	withheld := withheldComponents(findings, off)
	for i := range findings {
		f := &findings[i]
		if f.Marked && !off(f.Code) && !withheld[f.Component] {
			kind, _ := vocab.KindOf(vocab.Code(f.Code))
			got[keyOf(f.Code, f.Ref.Value, f.Path, int(f.Line))] = finding{confidence: string(f.Confidence), root: f.Root, deletable: f.Deletable && kind.Fixability == vocab.Deletable}
		}
	}
	var rows []Row
	for _, k := range sortedKeys(old, got) {
		o, inOld := old[k]
		g, inCore := got[k]
		row := Row{Target: target, Language: language, Code: k[0], Ref: k[1], Site: k[2]}
		switch {
		case !inCore:
			rows = append(rows, classed(&row, fieldReported, "yes", "no", true))
		case !inOld:
			rows = append(rows, classed(&row, fieldReported, "no", "yes", false))
		default:
			rows = append(rows, fields(&row, o, g, falls(k[0]))...)
		}
	}
	recoded(rows, old, got)
	return rows, nil
}

// pairRecoded classes rows g (only the report's) and a (only the core's) as
// Duplicate when their codes share a fixability and the core's confidence is
// no higher.
func pairRecoded(rows []Row, g, a int, old, got map[[3]string]finding) {
	o, c := old[[3]string{rows[g].Code, rows[g].Ref, rows[g].Site}], got[[3]string{rows[a].Code, rows[a].Ref, rows[a].Site}]
	ko, _ := vocab.KindOf(vocab.Code(rows[g].Code))
	kc, _ := vocab.KindOf(vocab.Code(rows[a].Code))
	if ko.Fixability != kc.Fixability || rank(c.confidence) > rank(o.confidence) {
		return
	}
	reason := "the sweeps pick another code for one dead subject at no higher confidence: " + rows[g].Code + " in the report, " + rows[a].Code + " in the core"
	rows[a].Class, rows[a].Reason = Duplicate, reason
	rows[g].Class, rows[g].Reason = Duplicate, reason
}

// recoded classes as Duplicate each pair of reported rows on one subject
// and site where the report holds one dead-declaration code and the core
// another of the same fixability, at no higher a confidence.
func recoded(rows []Row, old, got map[[3]string]finding) {
	type at struct{ ref, site string }
	only := map[at][]int{}
	for i := range rows {
		if r := &rows[i]; r.Field == fieldReported && falls(r.Code) && r.Ref != "" {
			only[at{r.Ref, r.Site}] = append(only[at{r.Ref, r.Site}], i)
		}
	}
	for _, ix := range only {
		gone, added := splitReported(rows, ix)
		for _, a := range added {
			for _, g := range gone {
				pairRecoded(rows, g, a, old, got)
			}
		}
	}
}

// splitReported splits row indexes ix into the rows only the report holds
// and those only the core holds.
func splitReported(rows []Row, ix []int) (gone, added []int) {
	for _, i := range ix {
		if rows[i].Old == "yes" {
			gone = append(gone, i)
		} else {
			added = append(added, i)
		}
	}
	return gone, added
}

// withheldComponents is each component a withheld finding about one of its
// root members withholds whole, as the host's dials do: a record or a
// severity that withholds a root withholds what falls with it. A root
// another finding stands for, a test of dead code, is not withheld.
func withheldComponents(findings []core.Finding, off func(code string) bool) map[int]bool {
	standing := map[int]bool{}
	for i := range findings {
		if f := &findings[i]; f.Marked && !off(f.Code) {
			standing[f.Node] = true
		}
	}
	out := map[int]bool{}
	for i := range findings {
		f := &findings[i]
		if f.Published && f.Root && f.Component >= 0 && ((!f.Marked && !standing[f.Node]) || off(f.Code)) {
			out[f.Component] = true
		}
	}
	return out
}

// reported is every finding of a report the core decides, by its key.
func reported(report []byte) (map[[3]string]finding, error) {
	var doc struct {
		Findings []wireFinding `json:"findings"`
	}
	if err := json.Unmarshal(report, &doc); err != nil {
		return nil, fmt.Errorf("read the report: %w", err)
	}
	old := map[[3]string]finding{}
	for i := range doc.Findings {
		f := &doc.Findings[i]
		if kind, ok := vocab.KindOf(vocab.Code(f.Code)); ok && kind.Subject != vocab.SubjectRecord {
			ref := ""
			if f.Symbol != nil {
				ref = f.Symbol.Ref
			}
			old[keyOf(f.Code, ref, f.Position.Path, f.Position.Line)] = finding{confidence: f.Confidence, root: f.Component != nil && f.Component.Root, deletable: f.Fixability == string(vocab.Deletable)}
		}
	}
	return old, nil
}

// falls reports whether a code's subject is a declaration its finding says
// is dead, the only subject a deletion component starts at.
func falls(code string) bool {
	kind, ok := vocab.KindOf(vocab.Code(code))
	return ok && kind.Subject == vocab.SubjectDeclaration && !kind.HoldsLive
}

// fields is a row per field two matched findings differ in; root is
// compared only where the subject falls.
func fields(row *Row, o, g finding, falls bool) []Row {
	var rows []Row
	if o.confidence != g.confidence {
		rows = append(rows, classed(row, fieldConfidence, o.confidence, g.confidence, rank(g.confidence) < rank(o.confidence)))
	}
	if falls && o.root != g.root {
		r := classed(row, "component-root", strconv.FormatBool(o.root), strconv.FormatBool(g.root), false)
		r.Class, r.Reason = Listed, "the component this finding roots differs; no finding is added and no confidence rises"
		rows = append(rows, r)
	}
	if o.deletable != g.deletable {
		rows = append(rows, classed(row, fieldDeletable, strconv.FormatBool(o.deletable), strconv.FormatBool(g.deletable), !g.deletable))
	}
	return rows
}

// The fields a row names whose classing reads them.
const (
	fieldReported   = "reported"
	fieldConfidence = "confidence"
	fieldDeletable  = "deletable"
)

// classed fills a row's field and values, classed a superset, with the
// rule that makes the core's side the safer one, where it is.
func classed(at *Row, field, old, got string, safer bool) Row {
	row := *at
	row.Field, row.Old, row.Core = field, old, got
	row.Class = Unclassified
	if safer {
		row.Class, row.Reason = Superset, supersetReason(row.Code, field)
	}
	return row
}

// supersetReason names the core rule behind a row where the core reports
// less, at a lower confidence, or without a deletion.
func supersetReason(code, field string) string {
	kind, _ := vocab.KindOf(vocab.Code(code))
	switch {
	case field == fieldConfidence:
		return "the core gives a lower confidence: production code only tests use, an unseen caller, the component cap or the inherited ceiling"
	case field == fieldDeletable && kind.Subject == vocab.SubjectPart:
		return "the core gives a part finding no deletion unit"
	case field == fieldDeletable && kind.HoldsLive:
		return "the core puts a live subject in no deletion component"
	case field == fieldDeletable:
		return "the core's component is held, hazarded or linked to a live declaration"
	}
	switch code {
	case "DS1601", "DS1602", "DS1701", "DS1702":
		return "the front end sends no file or module node finding, so the core decides no artifact finding"
	case "DS1502":
		return "the graph names no module, so the core decides no module-scope narrowing"
	case "DS1403":
		return "the core judges every result of a function at once, never one result alone"
	case "DS1501", "DS1503":
		return "the core counts a reference from another package as an outside use whether its source is live or dead"
	case "DS1301":
		return "the core counts every use but a write as a read"
	}
	return "the core holds the subject live, or another finding stands for it: a shared public ref, a falling container, a test of dead code, or a declaration inside a function body"
}

// rank orders confidences, certain highest.
func rank(c string) int {
	return slices.Index([]string{string(vocab.Possible), string(vocab.Probable), string(vocab.Certain)}, c)
}

// keyOf is a finding's key: code, subject ref and site. A part finding has
// no subject of its own to match on, and a DS1203 finding is one per
// assertion, so the site of each is its path and line.
func keyOf(code, ref, path string, line int) [3]string {
	if kind, ok := vocab.KindOf(vocab.Code(code)); ok && (kind.Subject == vocab.SubjectPart || code == string(vocab.UnusedSatisfactionAssertion)) {
		return [3]string{code, "", fmt.Sprintf("%s:%d", path, line)}
	}
	return [3]string{code, ref, path}
}

func sortedKeys(a, b map[[3]string]finding) [][3]string {
	var keys [][3]string
	for k := range a {
		keys = append(keys, k)
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(x, y [3]string) int { return slices.Compare(x[:], y[:]) })
	return keys
}

// Write writes rows as TSV under Header.
func Write(w io.Writer, rows []Row) error {
	var b strings.Builder
	b.WriteString(Header + "\n")
	for i := range rows {
		r := &rows[i]
		b.WriteString(strings.Join([]string{r.Target, r.Language, r.Code, r.Ref, r.Site, r.Field, r.Old, r.Core, r.Class, r.Reason}, "\t") + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}
