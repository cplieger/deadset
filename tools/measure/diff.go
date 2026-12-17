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
// among the target's rows equal in every other identity column.
const tsvHeader = "leg\ttarget\tsubject\tn\tclass\tbefore\tafter\trule\tstatus"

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
	switch {
	case !okBefore && !okAfter:
		return nil, nil
	case !okBefore:
		return []row{{Leg: leg, Target: target, Subject: "side " + against, N: 1, Class: classMissing, Before: absent, After: "ran"}}, nil
	case !okAfter:
		return []row{{Leg: leg, Target: target, Subject: "side head", N: 1, Class: classMissing, Before: "ran", After: absent}}, nil
	}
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
	return r.identity() + "\t" + tsvField(r.Rule) + "\t" + r.Status
}

// identityColumns is how many leading columns of a row line are its identity:
// leg, target, subject, n, class, before and after.
const identityColumns = 7

// ledgerLine is one row line of a ledger: its line number, the row's identity
// columns and its rule.
type ledgerLine struct {
	id, rule string
	n        int
}

// ledgerLines reads a TSV of rows (accepted.tsv, expect-prev.tsv): leg,
// target, subject, n, class, before, after, then the rule and any further
// columns. A line starting with # is a comment, and the first line may be the
// header. An empty name is an empty ledger.
func ledgerLines(name string) ([]ledgerLine, error) {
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
		cols := strings.Split(line, "\t")
		if len(cols) <= identityColumns {
			return nil, fmt.Errorf("%s:%d: %d columns, want at least 8 (leg, target, subject, n, class, before, after, rule)", name, n, len(cols))
		}
		if k, err := strconv.Atoi(cols[3]); err != nil || k < 1 {
			return nil, fmt.Errorf("%s:%d: the occurrence %q is not a number from 1", name, n, cols[3])
		}
		lines = append(lines, ledgerLine{id: strings.Join(cols[:identityColumns], "\t"), rule: cols[identityColumns], n: n})
	}
	return lines, scanner.Err()
}

// listed is each ledger row's rule by the row's identity columns.
func listed(name string) (map[string]string, error) {
	lines, err := ledgerLines(name)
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

// reconcile sets each row's status against the side against: a row of a
// blocked class always blocks; any other row an identical expectation line names takes that line's rule, and so
// does one an identical acceptance line names, which against prev only a row
// of a fixture both sides answer alike can be, since accepted rows are the
// head's change against the trio; every other row blocks.
func reconcile(rows []row, against string, accepted, expected map[string]string) {
	for i := range rows {
		r := &rows[i]
		r.Status = statusBlocking
		if slices.Contains(blockedClasses, r.Class) {
			continue
		}
		if rule, ok := accepted[r.identity()]; ok && (against == trioSide || r.Subject == bothAnsweredAlike) {
			r.Status, r.Rule = statusAccepted, rule
		} else if rule, ok := expected[r.identity()]; ok {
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
	accepted, err := listed(*acceptedFile)
	if err != nil {
		return 1, err
	}
	expected, err := listed(*expectFile)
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
