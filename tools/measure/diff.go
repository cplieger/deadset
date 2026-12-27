package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The sides: the head, which every comparison holds the others against, the
// pinned trio, and the previous train tag's pair.
const (
	headSide = "head"
	trioSide = "trio"
	prevSide = "prev"
)

// legs are the settings legs run.sh writes, each a directory of $OUT.
var legs = []string{legDefaults, legPossible, legCap1}

// The status column of a TSV row.
const (
	statusBlocking = "blocking"
	statusAccepted = "accepted"
	statusExpected = "expected"
)

// tsvHeader names the TSV columns diff writes: n is the row's occurrence
// among the target's rows equal in every other identity column, and input
// what the head analyzed (inputOf).
const tsvHeader = "leg\ttarget\tsubject\tn\tclass\tbefore\tafter\trule\tstatus\tinput"

// targetDirs is every directory below leg that a side wrote an exit record in,
// by its slash path from the leg's directory.
func targetDirs(legDir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(legDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".exit") {
			return err
		}
		rel, err := filepath.Rel(legDir, filepath.Dir(p))
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if !slices.Contains(out, rel) {
			out = append(out, rel)
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	slices.Sort(out)
	return out, err
}

// compareOut is every row between the head side and the side against, in
// every leg and target under out.
func compareOut(out, against string) ([]row, error) {
	var rows []row
	for _, leg := range legs {
		dirs, err := targetDirs(filepath.Join(out, leg))
		if err != nil {
			return nil, err
		}
		for _, target := range dirs {
			found, err := compareDir(out, leg, target, against)
			if err != nil {
				return nil, err
			}
			rows = append(rows, found...)
		}
	}
	return rows, nil
}

// compareDir is every row between the head side and the side against in one
// leg and target. A target where exactly one of the two ran is a missing row.
func compareDir(out, leg, target, against string) ([]row, error) {
	expect, err := expectOf(out, target)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(out, leg, filepath.FromSlash(target))
	before, okBefore, err := readSide(dir, against)
	if err != nil {
		return nil, err
	}
	after, okAfter, err := readSide(dir, headSide)
	if err != nil {
		return nil, err
	}
	for _, s := range []*side{before, after} {
		if s == nil {
			continue
		}
		if err = validated(s); err != nil {
			return nil, fmt.Errorf("%s %s: %w", leg, target, err)
		}
	}
	input, err := inputOf(filepath.Join(dir, headSide+".identity"))
	if err != nil {
		return nil, err
	}
	var rows []row
	switch {
	case !okBefore && !okAfter:
		return nil, nil
	case !okBefore:
		rows = []row{{Leg: leg, Target: target, Subject: "side " + against, N: 1, Class: classMissing, Before: absent, After: "ran"}}
	case !okAfter:
		rows = []row{{Leg: leg, Target: target, Subject: "side head", N: 1, Class: classMissing, Before: "ran", After: absent}}
	default:
		if rows, err = compareSides(out, leg, target, against, expect, before, after); err != nil {
			return nil, err
		}
	}
	for i := range rows {
		rows[i].Input = input
	}
	return rows, nil
}

// compareSides is every row between two sides that both ran, beside each
// one's evidence.
func compareSides(out, leg, target, against, expect string, before, after *side) ([]row, error) {
	evBefore, err := readEvidence(out, leg, target, against, before)
	if err != nil {
		return nil, err
	}
	evAfter, err := readEvidence(out, leg, target, headSide, after)
	if err != nil {
		return nil, err
	}
	return compareTarget(leg, target, expect, before, after, evBefore, evAfter), nil
}

// inputOf is what the head analyzed, as its identity record names it: every
// line before the leg's but the candidate's, today the target, the central
// file and the repository configuration. An acceptance holds for this input
// only.
func inputOf(name string) (string, error) {
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return absent, nil
	}
	if err != nil {
		return "", err
	}
	var lines []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "leg ") {
			break
		}
		if !strings.HasPrefix(line, "candidate ") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "; "), nil
}

// expectOf is what render-corpus wrote a corpus target declares, empty for
// any other target.
func expectOf(out, target string) (string, error) {
	if !strings.HasPrefix(target, "corpus/") {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(out, "targets", filepath.FromSlash(target), "expect"))
	if err != nil {
		return "", fmt.Errorf("corpus target %s: %w", target, err)
	}
	return strings.TrimSpace(string(data)), nil
}

// tsvField keeps a value on one TSV line.
func tsvField(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r").Replace(s)
}

func (r *row) identity() string {
	return strings.Join([]string{tsvField(r.Leg), tsvField(r.Target), tsvField(r.Subject), strconv.Itoa(r.N), tsvField(r.Class), tsvField(r.Before), tsvField(r.After)}, "\t")
}

func (r *row) line() string {
	return r.identity() + "\t" + tsvField(r.Rule) + "\t" + r.Status + "\t" + tsvField(r.Input)
}

// accepted is the key an acceptance of the row is held under: its identity
// and the input it was judged on.
func (r *row) accepted() string { return r.identity() + "\t" + tsvField(r.Input) }

// identityColumns is how many leading columns of a row line are its identity:
// leg, target, subject, n, class, before and after.
const identityColumns = 7

// ledgerLine is one row line of a ledger: its line number, the key it holds
// rows under (the identity columns, and in accepted.tsv the input) and its
// rule.
type ledgerLine struct {
	id, rule string
	n        int
}

// ledgerLines reads a TSV of rows: leg, target, subject, n, class, before,
// after, the rule, in accepted.tsv (bound) the input, then any further
// columns. A line starting with # is a comment, and the first line may be the
// header. An empty name is an empty ledger.
func ledgerLines(name string, bound bool) ([]ledgerLine, error) {
	if name == "" {
		return nil, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<24)
	var lines []ledgerLine
	for n := 1; scanner.Scan(); n++ {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "leg\t") {
			continue
		}
		read, err := ledgerLineOf(strings.Split(line, "\t"), bound)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", name, n, err)
		}
		read.n = n
		lines = append(lines, read)
	}
	return lines, scanner.Err()
}

// ledgerLineOf reads one row's columns.
func ledgerLineOf(cols []string, bound bool) (ledgerLine, error) {
	want := identityColumns + 1
	if bound {
		want++
	}
	if len(cols) < want {
		return ledgerLine{}, fmt.Errorf("%d columns, want at least %d (leg, target, subject, n, class, before, after, rule, and in accepted.tsv input)", len(cols), want)
	}
	if k, err := strconv.Atoi(cols[3]); err != nil || k < 1 {
		return ledgerLine{}, fmt.Errorf("the occurrence %q is not a number from 1", cols[3])
	}
	if strings.TrimSpace(cols[identityColumns]) == "" {
		return ledgerLine{}, errors.New("the line gives no rule")
	}
	id := strings.Join(cols[:identityColumns], "\t")
	if bound {
		id += "\t" + cols[identityColumns+1]
	}
	return ledgerLine{id: id, rule: cols[identityColumns]}, nil
}

// listed is each ledger row's rule by the key it holds rows under.
func listed(name string, bound bool) (map[string]string, error) {
	lines, err := ledgerLines(name, bound)
	if err != nil {
		return nil, err
	}
	held := make(map[string]string, len(lines))
	for _, l := range lines {
		held[l.id] = l.rule
	}
	return held, nil
}

// blockedClasses are the classes no ledger line accepts or expects: an added
// risk to a user, which a change must remove rather than record.
var blockedClasses = []string{classRaised, classUnresolved, classCrash, classHang, classRefused}

// reconcile sets each row's status against the side against. A row of a
// blocked class always blocks. An acceptance line for the row's identity and
// input gives its rule to a trio row, to a bound row against either side,
// and to a fixture both sides answer alike. A bound row is a new row or the
// head evidence row: each needs an independent judgment on its input, which
// no expectation stands for. Against prev an expectation line gives its rule
// to any other row. Every other row blocks.
func reconcile(rows []row, against string, accepted, expected map[string]string) {
	for i := range rows {
		r := &rows[i]
		r.Status = statusBlocking
		if slices.Contains(blockedClasses, r.Class) {
			continue
		}
		bound := r.Class == classNew || r.Subject == rowHeadEvidence
		if rule, ok := accepted[r.accepted()]; ok && (against == trioSide || bound || r.Subject == bothAnsweredAlike) {
			r.Status, r.Rule = statusAccepted, rule
		} else if rule, ok := expected[r.identity()]; ok && against == prevSide && !bound {
			r.Status, r.Rule = statusExpected, rule
		}
	}
}

func writeTSV(w io.Writer, rows []row) (blocking int, err error) {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, tsvHeader)
	for i := range rows {
		fmt.Fprintln(bw, rows[i].line())
		if rows[i].Status == statusBlocking {
			blocking++
		}
	}
	return blocking, bw.Flush()
}

func cmdDiff(args []string) (int, error) {
	flags := flag.NewFlagSet("diff", flag.ContinueOnError)
	out := flags.String("out", "", "the measurement directory")
	against := flags.String("against", "", "the side the head is compared with: trio or prev")
	acceptedFile := flags.String("accepted", "", "the accepted rows")
	expectFile := flags.String("expect", "", "the rows this change expects")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if *out == "" || (*against != trioSide && *against != prevSide) {
		return 2, fmt.Errorf("%w: diff needs --out and --against trio|prev", errUsage)
	}
	accepted, err := listed(*acceptedFile, true)
	if err != nil {
		return 1, err
	}
	expected, err := listed(*expectFile, false)
	if err != nil {
		return 1, err
	}
	rows, err := compareOut(*out, *against)
	if err != nil {
		return 1, err
	}
	reconcile(rows, *against, accepted, expected)
	blocking, err := writeTSV(os.Stdout, rows)
	if err != nil {
		return 1, err
	}
	if blocking > 0 {
		fmt.Fprintf(os.Stderr, "measure diff: %d of %d rows block\n", blocking, len(rows))
		return 1, nil
	}
	return 0, nil
}
