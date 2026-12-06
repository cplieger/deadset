package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// runRecord is the record run.sh writes for one set it ran, as
// $OUT/runs/<set>.json.
type runRecord struct {
	Set       string   `json:"set"`
	Candidate string   `json:"candidate"`
	Sides     []string `json:"sides"`
	Legs      []string `json:"legs"`
	Targets   []string `json:"targets"`
}

// knownClasses are the classes a diff row may take.
var knownClasses = []string{classNew, classRaised, classLostTrue, classChanged, classStale, classNote, classMissing, classCrash, classHang, classRefused}

// outputsOf are the files a side that answered writes beside its exit record.
var outputsOf = []string{".json", ".sarif", ".text", ".time", ".identity"}

func cmdVerdict(args []string) (int, error) {
	flags := flag.NewFlagSet("verdict", flag.ContinueOnError)
	out := flags.String("out", "", "the measurement directory")
	candidate := flags.String("candidate", "", "the head commit every run must have measured; HEAD of the working directory where empty")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if *out == "" {
		return 2, fmt.Errorf("%w: verdict needs --out", errUsage)
	}
	if *candidate == "" {
		head, err := exec.Command("git", "rev-parse", "HEAD").Output()
		if err != nil {
			return 1, fmt.Errorf("git rev-parse HEAD: %w", err)
		}
		*candidate = strings.TrimSpace(string(head))
	}
	problems, err := verdict(*out, *candidate)
	if err != nil {
		return 1, err
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	if len(problems) > 0 {
		fmt.Printf("verdict: fail, %d problems\n", len(problems))
		return 1, nil
	}
	fmt.Println("verdict: pass")
	return 0, nil
}

// verdict is every reason the measurement under out does not pass for the
// candidate commit.
func verdict(out, candidate string) ([]string, error) {
	var problems []string
	records, err := filepath.Glob(filepath.Join(out, "runs", "*.json"))
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []string{"no run record under " + filepath.Join(out, "runs")}, nil
	}
	compared := map[string]bool{}
	for _, name := range records {
		data, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		var rec runRecord
		if err := json.Unmarshal(data, &rec); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if rec.Candidate != candidate {
			problems = append(problems, fmt.Sprintf("set %s measured candidate %s, not the head %s", rec.Set, rec.Candidate, candidate))
		}
		for _, s := range rec.Sides {
			if s != "head" {
				compared[s] = true
			}
		}
		found, err := checkOutputs(out, candidate, &rec)
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	for _, against := range slices.Sorted(func(yield func(string) bool) {
		for k := range compared {
			if !yield(k) {
				return
			}
		}
	}) {
		found, err := checkTSV(out, against)
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	found, err := checkShared(out)
	if err != nil {
		return nil, err
	}
	return append(problems, found...), nil
}

// checkOutputs names every side output of one set's run that is missing
// without a classified failure, and every head identity record naming another
// candidate.
func checkOutputs(out, candidate string, rec *runRecord) ([]string, error) {
	var problems []string
	for _, leg := range rec.Legs {
		for _, target := range rec.Targets {
			dir := filepath.Join(out, leg, filepath.FromSlash(target))
			for _, s := range rec.Sides {
				exit, err := os.ReadFile(filepath.Join(dir, s+".exit"))
				if errors.Is(err, fs.ErrNotExist) {
					problems = append(problems, fmt.Sprintf("%s %s: side %s wrote no exit record", leg, target, s))
					continue
				}
				if err != nil {
					return nil, err
				}
				code := strings.TrimSpace(string(exit))
				want := []string{".time", ".identity"}
				if code == "0" || code == "1" || code == "4" {
					want = outputsOf
				}
				for _, ext := range want {
					if _, err := os.Stat(filepath.Join(dir, s+ext)); err != nil {
						problems = append(problems, fmt.Sprintf("%s %s: side %s exited %s and wrote no %s%s", leg, target, s, code, s, ext))
					}
				}
				if s != "head" {
					continue
				}
				identity, err := os.ReadFile(filepath.Join(dir, "head.identity"))
				if err == nil && !slices.Contains(strings.Split(string(identity), "\n"), "candidate "+candidate) {
					problems = append(problems, fmt.Sprintf("%s %s: head.identity names no candidate %s", leg, target, candidate))
				}
			}
		}
	}
	return problems, nil
}

// checkTSV names every row of $OUT/<against>.tsv that is unclassified or
// blocks, and a TSV that is missing or does not hold the comparison as it now
// stands.
func checkTSV(out, against string) ([]string, error) {
	name := filepath.Join(out, against+".tsv")
	f, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{"no " + name}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var problems []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<24)
	var held []string
	for n := 1; scanner.Scan(); n++ {
		line := scanner.Text()
		if n == 1 {
			if line != tsvHeader {
				problems = append(problems, fmt.Sprintf("%s: the first line is not the header", name))
			}
			continue
		}
		cols := strings.Split(line, "\t")
		if len(cols) != 8 {
			problems = append(problems, fmt.Sprintf("%s:%d: %d columns, want 8", name, n, len(cols)))
			continue
		}
		held = append(held, strings.Join(cols[:6], "\t"))
		switch {
		case !slices.Contains(knownClasses, cols[3]):
			problems = append(problems, fmt.Sprintf("%s:%d: unclassified row %q", name, n, line))
		case cols[7] != statusAccepted && cols[7] != statusExpected:
			problems = append(problems, fmt.Sprintf("%s:%d: blocking row %q", name, n, line))
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	rows, err := compareOut(out, against)
	if err != nil {
		return nil, err
	}
	now := make([]string, len(rows))
	for i, r := range rows {
		now[i] = r.identity()
	}
	if !slices.Equal(held, now) {
		problems = append(problems, fmt.Sprintf("%s holds %d rows and the outputs now give %d: rerun diff", name, len(held), len(now)))
	}
	return problems, nil
}

// checkShared names every line on which report-diff.py --shared and this
// program's shared rows disagree, for the trio comparison.
func checkShared(out string) ([]string, error) {
	name := filepath.Join(out, "report-diff.txt")
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{"no " + name}, nil
	}
	if err != nil {
		return nil, err
	}
	var theirs []string
	for line := range strings.SplitSeq(string(data), "\n") {
		if line != "" {
			theirs = append(theirs, line)
		}
	}
	slices.Sort(theirs)
	ours, err := sharedLines(out, "trio")
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, line := range theirs {
		if _, found := slices.BinarySearch(ours, line); !found {
			problems = append(problems, "report-diff.py alone: "+line)
		}
	}
	for _, line := range ours {
		if _, found := slices.BinarySearch(theirs, line); !found {
			problems = append(problems, "measure alone: "+line)
		}
	}
	rows, err := compareOut(out, "trio")
	if err != nil {
		return nil, err
	}
	return append(problems, sharedAgainstRows(ours, rows)...), nil
}

// sharedAgainstRows names every shared finding line no full-comparison row of
// its leg and target names, and every full-comparison row adding, losing or
// raising a finding that no shared line names.
func sharedAgainstRows(shared []string, rows []row) []string {
	var problems []string
	named := func(leg, target, key string) bool {
		return slices.ContainsFunc(rows, func(r row) bool {
			return r.Leg == leg && r.Target == target && (r.Subject == key || strings.HasPrefix(r.Subject, key+" "))
		})
	}
	keys := map[string]bool{}
	for _, line := range shared {
		cols := strings.Split(line, "\t")
		if cols[2] == classMissing {
			continue
		}
		keys[strings.Join(cols[:2], "\t")+"\t"+cols[3]] = true
		if !named(cols[0], cols[1], cols[3]) {
			problems = append(problems, "no full-comparison row for the shared line: "+line)
		}
	}
	for _, r := range rows {
		if r.Class != classNew && r.Class != classLostTrue && r.Class != classRaised {
			continue
		}
		key := strings.TrimSuffix(r.Subject, " confidence")
		if !keys[r.Leg+"\t"+r.Target+"\t"+key] {
			problems = append(problems, "no shared line for the row: "+r.line())
		}
	}
	return problems
}
