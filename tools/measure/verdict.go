package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
)

// runRecord is the part verdict reads of the record run.sh writes for one set
// it ran, as $OUT/runs/<set>.json; the matrix comes from the run directories.
type runRecord struct {
	Set       string `json:"set"`
	Candidate string `json:"candidate"`
}

// knownClasses are the classes a diff row may take.
var knownClasses = []string{classNew, classRaised, classLostTrue, classChanged, classStale, classNote, classMissing, classCrash, classHang, classRefused, classUnresolved}

// outputsOf are the files a side that answered writes beside its exit record.
var outputsOf = []string{".json", ".sarif", ".text", ".time", ".identity"}

// verdictInput is what one verdict judges: the measurement, the head it must
// have measured, and the files that say what it must hold.
type verdictInput struct {
	out, candidate, targets, accepted, expect string
	sides, sets                               []string
}

func cmdVerdict(args []string) (int, error) {
	flags := flag.NewFlagSet("verdict", flag.ContinueOnError)
	in := verdictInput{}
	flags.StringVar(&in.out, "out", "", "the measurement directory")
	flags.StringVar(&in.candidate, "candidate", "", "the head commit every run must have measured; HEAD of the working directory where empty")
	flags.StringVar(&in.targets, "targets", filepath.Join("tools", "measure", "targets.json"), "the repository targets the measurement must cover")
	flags.StringVar(&in.accepted, "accepted", filepath.Join("tools", "measure", "accepted.tsv"), "the accepted rows")
	flags.StringVar(&in.expect, "expect", "", "the rows this change expects")
	sides := flags.String("sides", "trio,head", "the sides every target must have run")
	sets := flags.String("sets", "corpus,own,fleet", "the target sets the measurement must cover")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if in.out == "" {
		return 2, fmt.Errorf("%w: verdict needs --out", errUsage)
	}
	in.sides = strings.Split(*sides, ",")
	in.sets = strings.Split(*sets, ",")
	for _, set := range in.sets {
		if !slices.Contains([]string{setCorpus, "own", setFleet}, set) {
			return 2, fmt.Errorf("%w: unknown set %s", errUsage, set)
		}
	}
	if !slices.Contains(in.sides, headSide) {
		return 2, fmt.Errorf("%w: --sides must name head", errUsage)
	}
	if in.candidate == "" {
		head, err := exec.CommandContext(context.Background(), "git", "rev-parse", "HEAD").Output()
		if err != nil {
			return 1, fmt.Errorf("git rev-parse HEAD: %w", err)
		}
		in.candidate = strings.TrimSpace(string(head))
	}
	problems, missing, notes, err := verdict(&in)
	if err != nil {
		return 1, err
	}
	for _, p := range slices.Concat(notes, problems, missing) {
		fmt.Println(p)
	}
	switch {
	case len(problems) > 0:
		fmt.Printf("verdict: fail, %d problems, %d runs missing\n", len(problems), len(missing))
		return 1, nil
	case len(missing) > 0:
		fmt.Printf("verdict: partial, %d runs missing\n", len(missing))
		return 1, nil
	}
	fmt.Println("verdict: pass")
	return 0, nil
}

// verdict is every reason the measurement does not pass for the candidate,
// apart from them every run of the expected matrix it does not hold, and the
// accepted rows it names without failing on them.
func verdict(in *verdictInput) (problems, missing, notes []string, err error) {
	expected, err := expectedTargets(in.targets, in.sets)
	if err != nil {
		return nil, nil, nil, err
	}
	problems, err = checkRecords(in.out, in.candidate)
	if err != nil {
		return nil, nil, nil, err
	}
	found, missing, err := checkMatrix(in, expected)
	if err != nil {
		return nil, nil, nil, err
	}
	problems = append(problems, found...)
	ledgers, found, err := readLedgers(in.accepted, in.expect)
	if err != nil {
		return nil, nil, nil, err
	}
	problems = append(problems, found...)
	// Each ledger line must match a row of a measured target: an acceptance
	// one of any side, an expectation one of prev.
	matched := map[string]bool{}
	for _, against := range in.sides {
		if against == headSide {
			continue
		}
		var named []string
		found, named, err = checkTSV(in.out, against, ledgers, matched)
		if err != nil {
			return nil, nil, nil, err
		}
		problems, notes = append(problems, found...), append(notes, named...)
	}
	problems = append(problems, unmatched(ledgers, matched, expected)...)
	for _, against := range in.sides {
		if against == headSide {
			continue
		}
		found, err = checkCrossCheck(in.out, against)
		if err != nil {
			return nil, nil, nil, err
		}
		problems = append(problems, found...)
	}
	return problems, missing, notes, nil
}

// expectedTargets is every target a measurement of sets runs: for corpus each
// fixture in each language it lists, for own and fleet each repository target
// of the targets file with its nested targets.
func expectedTargets(targetsFile string, sets []string) ([]string, error) {
	var out []string
	if slices.Contains(sets, setCorpus) {
		fixtures, err := corpusTargets()
		if err != nil {
			return nil, err
		}
		out = fixtures
	}
	repos, err := repositoryTargets(targetsFile, sets)
	if err != nil {
		return nil, err
	}
	out = append(out, repos...)
	slices.Sort(out)
	return out, nil
}

// corpusTargets is each corpus fixture in each language it lists.
func corpusTargets() ([]string, error) {
	if _, err := contract.Root(); err != nil {
		return nil, err
	}
	fixtures, err := corpus.Load(contract.Corpus())
	if err != nil {
		return nil, err
	}
	var out []string
	for i := range fixtures {
		for _, language := range fixtures[i].Expect.Languages {
			out = append(out, "corpus/"+fixtures[i].Name+"/"+language)
		}
	}
	return out, nil
}

// repositoryTargets is each target the targets file lists in the own and
// fleet sets named, with its nested targets.
func repositoryTargets(targetsFile string, sets []string) ([]string, error) {
	data, err := os.ReadFile(targetsFile)
	if err != nil {
		return nil, err
	}
	var listed map[string][]struct {
		Name   string   `json:"name"`
		Nested []string `json:"nested"`
	}
	if err := json.Unmarshal(data, &listed); err != nil {
		return nil, fmt.Errorf("%s: %w", targetsFile, err)
	}
	var out []string
	for _, set := range []string{"own", "fleet"} {
		if !slices.Contains(sets, set) {
			continue
		}
		for _, target := range listed[set] {
			out = append(out, set+"/"+target.Name)
			for _, nested := range target.Nested {
				out = append(out, set+"/"+target.Name+"@"+strings.ReplaceAll(nested, "/", ":"))
			}
		}
	}
	return out, nil
}

// checkRecords names every set record that measured another candidate.
func checkRecords(out, candidate string) ([]string, error) {
	records, err := filepath.Glob(filepath.Join(out, "runs", "*.json"))
	if err != nil {
		return nil, err
	}
	var problems []string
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
	}
	return problems, nil
}

// checkMatrix names every run of the expected matrix that is malformed, as a
// problem, or absent, as missing, and every target outside the matrix.
func checkMatrix(in *verdictInput, expected []string) (problems, missing []string, err error) {
	for _, leg := range legs {
		dirs, dirErr := targetDirs(filepath.Join(in.out, leg))
		if dirErr != nil {
			return nil, nil, dirErr
		}
		for _, dir := range dirs {
			if _, found := slices.BinarySearch(expected, dir); !found {
				problems = append(problems, fmt.Sprintf("%s %s: a target outside the expected matrix", leg, dir))
			}
		}
		for _, target := range expected {
			found, absentRuns, runErr := checkTarget(in, leg, target)
			if runErr != nil {
				return nil, nil, runErr
			}
			problems = append(problems, found...)
			missing = append(missing, absentRuns...)
		}
	}
	return problems, missing, nil
}

// checkTarget names what each side's run of one leg and target lacks, and
// each side that did not run there.
func checkTarget(in *verdictInput, leg, target string) (problems, missing []string, err error) {
	for _, s := range in.sides {
		found, absentRun, runErr := checkRun(filepath.Join(in.out, leg, filepath.FromSlash(target)), s, in.candidate)
		if runErr != nil {
			return nil, nil, runErr
		}
		if absentRun {
			missing = append(missing, fmt.Sprintf("%s %s: side %s did not run", leg, target, s))
		}
		for _, p := range found {
			problems = append(problems, fmt.Sprintf("%s %s: side %s %s", leg, target, s, p))
		}
	}
	return problems, missing, nil
}

// checkRun names what one side's run in dir lacks, or reports that it did not
// run: every output its exit calls for, and an identity naming only the
// candidate.
func checkRun(dir, s, candidate string) (problems []string, absentRun bool, err error) {
	exit, err := os.ReadFile(filepath.Join(dir, s+".exit"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	code := strings.TrimSpace(string(exit))
	want := []string{".time", ".identity"}
	if code == "0" || code == "1" || code == "4" {
		want = outputsOf
	}
	for _, ext := range want {
		if _, statErr := os.Stat(filepath.Join(dir, s+ext)); statErr != nil {
			problems = append(problems, fmt.Sprintf("exited %s and wrote no %s%s", code, s, ext))
		}
	}
	return append(problems, identityProblems(filepath.Join(dir, s+".identity"), s, candidate)...), false, nil
}

// identityProblems names every candidate line of an identity other than the
// candidate, and a head identity naming none. An absent identity names
// nothing here: checkRun reports it as a missing output.
func identityProblems(name, s, candidate string) []string {
	identity, err := os.ReadFile(name)
	if err != nil {
		return nil
	}
	var problems []string
	named := false
	for line := range strings.SplitSeq(string(identity), "\n") {
		if built, ok := strings.CutPrefix(line, "candidate "); ok {
			named = true
			if built != candidate {
				problems = append(problems, "identity names candidate "+built+", not "+candidate)
			}
		}
	}
	if s == headSide && !named {
		problems = append(problems, "identity names no candidate")
	}
	return problems
}

// ledgers are the accepted and expected rows a verdict reconciles with.
type ledgers struct {
	accepted, expected map[string]string
}

// readLedgers reads both ledgers and names every line that may not stand: a
// duplicate, or a row of a class nothing accepts.
func readLedgers(accepted, expect string) (*ledgers, []string, error) {
	var problems []string
	read := func(name string, bound bool) (map[string]string, error) {
		lines, err := ledgerLines(name, bound)
		if err != nil {
			return nil, err
		}
		held := map[string]string{}
		for _, l := range lines {
			if _, dup := held[l.id]; dup {
				problems = append(problems, fmt.Sprintf("%s:%d: a duplicate line", name, l.n))
			}
			if class := strings.Split(l.id, "\t")[4]; slices.Contains(blockedClasses, class) {
				problems = append(problems, fmt.Sprintf("%s:%d: a %s row, which nothing accepts", name, l.n, class))
			}
			held[l.id] = l.rule
		}
		return held, nil
	}
	a, err := read(accepted, true)
	if err != nil {
		return nil, nil, err
	}
	e, err := read(expect, false)
	if err != nil {
		return nil, nil, err
	}
	return &ledgers{accepted: a, expected: e}, problems, nil
}

// checkTSV names every row of $OUT/<against>.tsv that is unclassified or
// blocks, and a TSV that is missing or differs from the rows and statuses
// the outputs and ledgers now give. A head evidence row an acceptance clears
// is a note, so the verdict still names it; a blocking one is a problem. It
// marks in matched each ledger line a row took its status from.
func checkTSV(out, against string, l *ledgers, matched map[string]bool) (problems, notes []string, err error) {
	name := filepath.Join(out, against+".tsv")
	held, err := readTSV(name)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{"no " + name}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	rows, err := compareOut(out, against)
	if err != nil {
		return nil, nil, err
	}
	reconcile(rows, against, l.accepted, l.expected)
	now := make([]string, len(rows))
	for i := range rows {
		now[i] = rows[i].line()
		switch rows[i].Status {
		case statusAccepted:
			matched["accepted\t"+rows[i].accepted()] = true
		case statusExpected:
			matched["expected\t"+rows[i].identity()] = true
		}
		switch {
		case !slices.Contains(knownClasses, rows[i].Class):
			problems = append(problems, fmt.Sprintf("%s: unclassified row %q", against, now[i]))
		case rows[i].Status == statusBlocking:
			problems = append(problems, fmt.Sprintf("%s: blocking row %q", against, now[i]))
		case rows[i].Subject == rowHeadEvidence:
			notes = append(notes, fmt.Sprintf("%s: accepted row %q", against, now[i]))
		}
	}
	if !slices.Equal(held, now) {
		problems = append(problems, fmt.Sprintf("%s holds %d rows and the outputs now give %d, or other statuses: rerun diff", name, len(held), len(now)))
	}
	return problems, notes, nil
}

// unmatched names each ledger line of a target of targets that no row took
// its status from, as checkTSV marked them in matched.
func unmatched(l *ledgers, matched map[string]bool, targets []string) []string {
	var problems []string
	for _, ledger := range []struct {
		name string
		held map[string]string
	}{{"accepted", l.accepted}, {"expected", l.expected}} {
		for _, id := range slices.Sorted(maps.Keys(ledger.held)) {
			if target := strings.Split(id, "\t")[1]; !matched[ledger.name+"\t"+id] && slices.Contains(targets, target) {
				problems = append(problems, fmt.Sprintf("the %s line %q matches no row", ledger.name, id))
			}
		}
	}
	return problems
}

// readTSV is every row line of a TSV diff wrote, after its header.
func readTSV(name string) ([]string, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<24)
	if !scanner.Scan() || scanner.Text() != tsvHeader {
		if err := scanner.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s: the first line is not the header, so diff did not finish", name)
	}
	var lines []string
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines, scanner.Err()
}

// checkCrossCheck names a cross-check of $OUT/<against>.tsv that is missing,
// found a problem, or checked another TSV: report-diff.py --check derives
// the finding, evidence and report rows on its own and holds the TSV's rows
// of those subjects to them, and its last line names the digest of the TSV
// it read.
func checkCrossCheck(out, against string) ([]string, error) {
	name := filepath.Join(out, "report-diff."+against+".txt")
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{"no " + name}, nil
	}
	if err != nil {
		return nil, err
	}
	tsv, err := os.ReadFile(filepath.Join(out, against+".tsv"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // checkTSV names the missing TSV
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	last := lines[len(lines)-1]
	want := fmt.Sprintf("report-diff check: %s sha256:%x ", against, sha256.Sum256(tsv))
	switch {
	case !strings.HasPrefix(last, want):
		return []string{fmt.Sprintf("%s does not end with the check of %s.tsv as it is now (%q)", name, against, last)}, nil
	case !strings.HasSuffix(last, ", 0 problems"):
		return append([]string{name + ": " + last}, lines[:len(lines)-1]...), nil
	}
	return nil, nil
}
