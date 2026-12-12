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

// The classes of a row.
const (
	// superset: the core reports less, lower or without a deletion, by a
	// named core rule, so its answer is at least as safe.
	superset = "fail-closed-superset"
	// listed: a component-root difference of a finding both sides report at
	// one confidence; the switch's report differential blocks on it.
	listed = "listed-for-switch"
	// duplicate: one dead subject under two codes of one fixability, the
	// core's at no higher confidence.
	duplicate = "explained-duplicate"
	// gap: a finding of a code the front end's graph does not emit yet, by
	// its ledger id; it passes here and blocks the switch until emitted.
	gap = "emitter-gap"
	// Unclassified is any other difference, which fails the shadow.
	Unclassified = "unclassified"
)

// Row is one difference: the target and language, the finding's code, subject
// and site, the field that differs with each side's value, and its class and
// the reason for it.
type Row struct {
	Target, Language, Code, Ref, Site, Field, Old, Core, Class, Reason string
}

// header is the TSV header Write writes.
const header = "target\tlanguage\tcode\tref\tsite\tfield\told\tcore\tclass\treason"

// Which sides report a finding about a ref.
const (
	byCore = 1 << iota
	byOld
)

// finding is the findings of either side under one key: the lines they
// sit on, which count them as the published report does (one per site,
// however many configurations decide it), the lowest and highest
// confidence, and whether any is a component root or deletable.
type finding struct {
	lines               map[int]bool
	confidence, highest string
	count               int
	root                bool
	deletable           bool
}

// add counts one more finding under the key, at line.
func (f *finding) add(line int, confidence string, root, deletable bool) {
	if f.lines == nil {
		f.lines = map[int]bool{}
	}
	if len(f.lines) == 0 || rank(confidence) < rank(f.confidence) {
		f.confidence = confidence
	}
	if len(f.lines) == 0 || rank(confidence) > rank(f.highest) {
		f.highest = confidence
	}
	f.lines[line] = true
	f.count = len(f.lines)
	f.root = f.root || root
	f.deletable = f.deletable || deletable
}

// gaps is, per language, each ledger row that owes codes its front end's
// graph does not emit yet, and those codes.
var gaps = map[string]map[string]string{
	string(vocab.Go): {
		"p4-go-artifacts-not-nodes": "DS1601 DS1602 DS1701 DS1702",
		"p4-ds1502-module-scope":    "DS1502",
		"p4-ds1403-per-result":      "DS1403",
	},
	string(vocab.TS): {
		"p4-ts-emitter-codes": "DS1301 DS1401 DS1403 DS1404 DS1405 DS1406 DS1501 DS1503 DS1601 DS1602 DS1701 DS1702",
	},
}

// gapOf is the ledger row that owes code in language's graph, or empty.
func gapOf(language, code string) string {
	for ledger, codes := range gaps[language] {
		if slices.Contains(strings.Fields(codes), code) {
			return ledger
		}
	}
	return ""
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
		Path string `json:"path"`
		Line int    `json:"line"`
	} `json:"position"`
}

// Compare is every difference between a report and the core's findings over
// the same run's graph: a finding one side reports and the other does not,
// and for a finding both report, its confidence, whether its subject is a
// root of its component where the subject falls, and whether it is
// deletable. Codes the core leaves
// to the host, the record codes, are not compared, and a core finding of a
// code the configuration's severity turns off is not published.
func Compare(target, language string, report []byte, decls []Declaration, r *core.Result, off func(code string) bool) ([]Row, error) {
	old, err := reported(report)
	if err != nil {
		return nil, err
	}
	got, componentOf := coreFindings(r, off)
	reportedRef := map[string]int{}
	for k := range got {
		reportedRef[k[1]] |= byCore
	}
	for k := range old {
		reportedRef[k[1]] |= byOld
	}
	var rows []Row
	for _, k := range sortedKeys(old, got) {
		o, g := old[k], got[k]
		row := Row{Target: target, Language: language, Code: k[0], Ref: k[1], Site: k[2]}
		switch {
		case g == nil && gapOf(language, k[0]) != "":
			r := classed(&row, fieldReported, "yes", "no", false)
			r.Class, r.Reason = gap, "the front end's graph does not emit "+k[0]+" yet ("+gapOf(language, k[0])+")"
			rows = append(rows, r)
		case g == nil:
			rows = append(rows, classed(&row, fieldReported, "yes", "no", true))
		case o == nil:
			rows = append(rows, classed(&row, fieldReported, "no", "yes", false))
		default:
			rows = append(rows, fields(&row, o, g, falls(k[0]))...)
		}
	}
	recoded(rows, old, got)
	rows = append(rows, compareDeclarations(target, language, decls, r, componentOf, reportedRef)...)
	return rows, nil
}

// coreFindings is the core's published findings by key, and the root refs
// of the component each reported subject falls in.
func coreFindings(r *core.Result, off func(code string) bool) (got map[[3]string]*finding, componentOf map[string][]string) {
	got = map[[3]string]*finding{}
	findings := r.Findings()
	withheld := withheldComponents(findings, off)
	roots := map[int][]string{}
	for i := range findings {
		f := &findings[i]
		if f.Marked && !off(f.Code) && !withheld[f.Component] {
			kind, _ := vocab.KindOf(vocab.Code(f.Code))
			k := keyOf(f.Code, f.Ref.Value, f.Path, int(f.Line))
			if got[k] == nil {
				got[k] = &finding{}
			}
			got[k].add(int(f.Line), string(f.Confidence), f.Root, f.Deletable && kind.Fixability == vocab.Deletable)
			if f.Root && f.Component >= 0 && !slices.Contains(roots[f.Component], f.Ref.Value) {
				roots[f.Component] = append(roots[f.Component], f.Ref.Value)
			}
		}
	}
	return got, componentsOf(findings, roots)
}

// componentsOf is the sorted root refs of the component each marked
// finding's subject falls in, where that component has a reported root.
func componentsOf(findings []core.Finding, roots map[int][]string) map[string][]string {
	componentOf := map[string][]string{}
	for i := range findings {
		if f := &findings[i]; f.Marked && f.Component >= 0 && roots[f.Component] != nil {
			componentOf[f.Ref.Value] = slices.Sorted(slices.Values(roots[f.Component]))
		}
	}
	return componentOf
}

// pairRecoded classes rows g (only the report's) and a (only the core's) as
// duplicate when their codes share a fixability and the core's confidence is
// no higher.
func pairRecoded(rows []Row, g, a int, old, got map[[3]string]*finding) {
	o, c := old[[3]string{rows[g].Code, rows[g].Ref, rows[g].Site}], got[[3]string{rows[a].Code, rows[a].Ref, rows[a].Site}]
	ko, _ := vocab.KindOf(vocab.Code(rows[g].Code))
	kc, _ := vocab.KindOf(vocab.Code(rows[a].Code))
	if ko.Fixability != kc.Fixability || rank(c.highest) > rank(o.confidence) {
		return
	}
	reason := "the sweeps pick another code for one dead subject at no higher confidence: " + rows[g].Code + " in the report, " + rows[a].Code + " in the core"
	rows[a].Class, rows[a].Reason = duplicate, reason
	rows[g].Class, rows[g].Reason = duplicate, reason
}

// recoded classes as duplicate each pair of reported rows on one subject
// and site where the report holds one dead-declaration code and the core
// another of the same fixability, at no higher a confidence.
func recoded(rows []Row, old, got map[[3]string]*finding) {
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
func reported(report []byte) (map[[3]string]*finding, error) {
	var doc struct {
		Findings []wireFinding `json:"findings"`
	}
	if err := json.Unmarshal(report, &doc); err != nil {
		return nil, fmt.Errorf("read the report: %w", err)
	}
	old := map[[3]string]*finding{}
	for i := range doc.Findings {
		f := &doc.Findings[i]
		if kind, ok := vocab.KindOf(vocab.Code(f.Code)); ok && kind.Subject != vocab.SubjectRecord {
			ref := ""
			if f.Symbol != nil {
				ref = f.Symbol.Ref
			}
			k := keyOf(f.Code, ref, f.Position.Path, f.Position.Line)
			if old[k] == nil {
				old[k] = &finding{}
			}
			old[k].add(f.Position.Line, f.Confidence, f.Component != nil && f.Component.Root, f.Fixability == string(vocab.Deletable))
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
func fields(row *Row, o, g *finding, falls bool) []Row {
	var rows []Row
	if o.count != g.count {
		rows = append(rows, classed(row, fieldCount, strconv.Itoa(o.count), strconv.Itoa(g.count), g.count < o.count))
	}
	if o.confidence != g.confidence {
		rows = append(rows, classed(row, fieldConfidence, o.confidence, g.confidence, rank(g.confidence) < rank(o.confidence)))
	}
	if o.highest != g.highest {
		rows = append(rows, classed(row, fieldHighest, o.highest, g.highest, rank(g.highest) < rank(o.highest)))
	}
	if falls && o.root != g.root {
		r := classed(row, "component-root", strconv.FormatBool(o.root), strconv.FormatBool(g.root), false)
		r.Class, r.Reason = listed, "the component this finding roots differs; no finding is added and no confidence rises"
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
	fieldCount      = "count"
	fieldConfidence = "confidence"
	fieldHighest    = "highest-confidence"
	fieldDeletable  = "deletable"
)

// classed fills a row's field and values, classed a superset, with the
// rule that makes the core's side the safer one, where it is.
func classed(at *Row, field, old, got string, safer bool) Row {
	row := *at
	row.Field, row.Old, row.Core = field, old, got
	row.Class = Unclassified
	if safer {
		row.Class, row.Reason = superset, supersetReason(row.Code, field)
	}
	return row
}

// supersetReason names the core rule behind a row where the core reports
// less, at a lower confidence, or without a deletion.
func supersetReason(code, field string) string {
	kind, _ := vocab.KindOf(vocab.Code(code))
	switch {
	case field == fieldCount:
		return "the core reports fewer findings under one subject and site: one per occurrence the graph sends"
	case field == fieldConfidence || field == fieldHighest:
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

func sortedKeys(a, b map[[3]string]*finding) [][3]string {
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

// Write writes rows as TSV under header.
func Write(w io.Writer, rows []Row) error {
	var b strings.Builder
	b.WriteString(header + "\n")
	for i := range rows {
		r := &rows[i]
		b.WriteString(strings.Join([]string{r.Target, r.Language, r.Code, r.Ref, r.Site, r.Field, r.Old, r.Core, r.Class, r.Reason}, "\t") + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}
