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
	"strings"
)

// legs are the settings legs run.sh writes, each a directory of $OUT.
var legs = []string{"defaults", "possible", "cap1"}

// The status column of a TSV row.
const (
	statusBlocking = "blocking"
	statusAccepted = "accepted"
	statusExpected = "expected"
)

// tsvHeader names the TSV columns diff writes.
const tsvHeader = "leg\ttarget\tsubject\tclass\tbefore\tafter\trule\tstatus"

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
// every leg and target under out. A target where exactly one of the two ran
// is a missing row.
func compareOut(out, against string) ([]row, error) {
	var rows []row
	for _, leg := range legs {
		dirs, err := targetDirs(filepath.Join(out, leg))
		if err != nil {
			return nil, err
		}
		for _, target := range dirs {
			dir := filepath.Join(out, leg, filepath.FromSlash(target))
			before, okBefore, err := readSide(dir, against)
			if err != nil {
				return nil, err
			}
			after, okAfter, err := readSide(dir, "head")
			if err != nil {
				return nil, err
			}
			switch {
			case !okBefore && !okAfter:
				continue
			case !okBefore:
				rows = append(rows, row{Leg: leg, Target: target, Subject: "side " + against, Class: classMissing, Before: absent, After: "ran"})
			case !okAfter:
				rows = append(rows, row{Leg: leg, Target: target, Subject: "side head", Class: classMissing, Before: "ran", After: absent})
			default:
				rows = append(rows, compareTarget(leg, target, before, after)...)
			}
		}
	}
	return rows, nil
}

// tsvField keeps a value on one TSV line.
func tsvField(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\t", "\\t", "\n", "\\n", "\r", "\\r").Replace(s)
}

func (r row) identity() string {
	return strings.Join([]string{tsvField(r.Leg), tsvField(r.Target), tsvField(r.Subject), tsvField(r.Class), tsvField(r.Before), tsvField(r.After)}, "\t")
}

func (r row) line() string {
	return r.identity() + "\t" + tsvField(r.Rule) + "\t" + r.Status
}

// listed reads a TSV of rows (accepted.tsv, expect-prev.tsv): leg, target,
// subject, class, before, after, then the rule and any further columns. A
// line starting with # is a comment, and the first line may be the header.
// It returns each row's rule by the row's first six columns.
func listed(name string) (map[string]string, error) {
	held := map[string]string{}
	if name == "" {
		return held, nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<24)
	for n := 1; scanner.Scan(); n++ {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "leg\t") {
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) < 7 {
			return nil, fmt.Errorf("%s:%d: %d columns, want at least 7 (leg, target, subject, class, before, after, rule)", name, n, len(cols))
		}
		held[strings.Join(cols[:6], "\t")] = cols[6]
	}
	return held, scanner.Err()
}

// reconcile sets each row's status: a raised row always blocks; any other
// row an identical acceptance or expectation line names takes that line's
// rule; every other row blocks.
func reconcile(rows []row, accepted, expected map[string]string) {
	for i := range rows {
		r := &rows[i]
		r.Status = statusBlocking
		if r.Class == classRaised {
			continue
		}
		if rule, ok := accepted[r.identity()]; ok {
			r.Status, r.Rule = statusAccepted, rule
		} else if rule, ok := expected[r.identity()]; ok {
			r.Status, r.Rule = statusExpected, rule
		}
	}
}

func writeTSV(w io.Writer, rows []row) (blocking int, err error) {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, tsvHeader)
	for _, r := range rows {
		fmt.Fprintln(bw, r.line())
		if r.Status == statusBlocking {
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
	if *out == "" || (*against != "trio" && *against != "prev") {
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
	reconcile(rows, accepted, expected)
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
