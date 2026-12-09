package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/imports"
)

// fixabilityDeletable is the fixability of a finding whose subject the report
// advertises for deletion.
const fixabilityDeletable = "deletable"

// The verdicts of the oracle and the metamorphic checks.
const (
	verdictPass         = "pass"
	verdictFail         = "fail"
	verdictFalseDead    = "false-dead"
	verdictUnjudged     = "unjudged"
	verdictInapplicable = "inapplicable"
)

// The kinds of target tree run.sh records: a corpus fixture (also the corpus
// set's name) or a repository.
const (
	setCorpus = "corpus"
	setFleet  = "fleet"
	kindRepo  = "repo"
)

// The tools the oracle's check commands run, and the pattern of every package
// of a Go module.
const (
	npmTool     = "npm"
	allPackages = "./..."
)

// targetTree is where run.sh recorded a target's analyzed tree: the tree to
// copy, the target's path inside it (report paths are relative to it), and
// whether it runs as a corpus fixture or a repository.
type targetTree struct {
	root, target, kind string
}

func readTargetTree(dir string) (*targetTree, error) {
	data, err := os.ReadFile(filepath.Join(dir, "target"))
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 3 || lines[0] == "" || lines[1] == "" || (lines[2] != setCorpus && lines[2] != kindRepo) {
		return nil, fmt.Errorf("%s: want the tree, the target and its kind on three lines", filepath.Join(dir, "target"))
	}
	return &targetTree{root: lines[0], target: lines[1], kind: lines[2]}, nil
}

// unit is one advertised deletion: every deletable finding of one component
// of the head's report, its joint deletions among them.
type unit struct {
	leg, target, component string
	findings               []map[string]any
}

func (u *unit) refs() string {
	refs := make([]string, 0, len(u.findings))
	for _, f := range u.findings {
		refs = append(refs, fmt.Sprint(field(asObject(f["symbol"]), "ref")))
	}
	slices.Sort(refs)
	return strings.Join(refs, ",")
}

// changedUnits is, for one leg and target, each component of the head's
// report holding a deletable finding that no finding of the side against
// matches field for field: a new finding, or one whose membership,
// fixability, confidence or component changed.
func changedUnits(leg, target string, before, after map[string]any) []unit {
	head := objects(after["findings"])
	var units []unit
	for _, id := range changedComponents(objects(before["findings"]), head) {
		u := unit{leg: leg, target: target, component: id}
		for _, f := range head {
			if componentOf(f) == id && f["fixability"] == fixabilityDeletable {
				u.findings = append(u.findings, f)
			}
		}
		if len(u.findings) > 0 {
			units = append(units, u)
		}
	}
	return units
}

// changedComponents is, sorted once each, the component of every finding of
// head that no finding of before matches field for field.
func changedComponents(before, head []map[string]any) []string {
	var changed []string
	for _, p := range pairFindings(before, head, canonFinding, pairOrder) {
		for _, pair := range p.pairs {
			if canon(pair[0]) != canon(pair[1]) {
				changed = append(changed, componentOf(pair[1]))
			}
		}
		for _, f := range p.onlyAfter {
			changed = append(changed, componentOf(f))
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(changed)))
}

func componentOf(f map[string]any) string {
	return fmt.Sprint(field(asObject(f["component"]), "id"))
}

// oracleResult is the oracle's answer for one unit.
type oracleResult struct {
	verdict string // verdictPass, verdictFalseDead or verdictUnjudged
	detail  string
	unit    unit
}

// judgeUnit deletes the unit in a scratch copy of the tree and runs every
// check command the copy holds; a command that passes on an unmodified copy
// and fails with the unit deleted makes the unit a false dead. control holds
// whether each command passes unmodified, by its directory and name, filled
// on first use.
func judgeUnit(ctx context.Context, tree *targetTree, u *unit, control map[string]bool) (oracleResult, error) {
	scratch, err := os.MkdirTemp("", "measure-oracle-")
	if err != nil {
		return oracleResult{}, err
	}
	defer os.RemoveAll(scratch)
	copyRoot := filepath.Join(scratch, "tree")
	err = copyTree(ctx, tree.root, copyRoot)
	if err != nil {
		return oracleResult{}, err
	}
	if err = deleteUnit(filepath.Join(copyRoot, tree.target), u.findings); err != nil {
		return oracleResult{unit: *u, verdict: verdictUnjudged, detail: err.Error()}, nil
	}
	checks, err := checkCommands(copyRoot)
	if err != nil {
		return oracleResult{}, err
	}
	var judged int
	for _, c := range checks {
		key := c.rel + " " + c.name
		passes, seen := control[key]
		if !seen {
			passes, err = controlPasses(ctx, tree.root, c)
			if err != nil {
				return oracleResult{}, err
			}
			control[key] = passes
		}
		if !passes {
			continue
		}
		judged++
		if out, runErr := c.run(ctx, filepath.Join(copyRoot, c.rel)); runErr != nil {
			return oracleResult{unit: *u, verdict: verdictFalseDead, detail: fmt.Sprintf("%s in %s: %v\n%s", c.name, c.rel, runErr, tail(out, 20))}, nil
		}
	}
	if judged == 0 {
		return oracleResult{unit: *u, verdict: verdictUnjudged, detail: "no check command passes on the unmodified tree"}, nil
	}
	return oracleResult{unit: *u, verdict: verdictPass, detail: fmt.Sprintf("%d check commands", judged)}, nil
}

// controlPasses runs one check command on its own unmodified copy of the tree,
// since a command may write into the tree it runs in.
func controlPasses(ctx context.Context, root string, c checkCommand) (bool, error) {
	scratch, err := os.MkdirTemp("", "measure-oracle-control-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(scratch)
	copyRoot := filepath.Join(scratch, "tree")
	err = copyTree(ctx, root, copyRoot)
	if err != nil {
		return false, err
	}
	_, runErr := c.run(ctx, filepath.Join(copyRoot, c.rel))
	return runErr == nil, nil
}

func copyTree(ctx context.Context, from, to string) error {
	if out, err := exec.CommandContext(ctx, "cp", "-a", from, to).CombinedOutput(); err != nil {
		return fmt.Errorf("cp -a %s: %w: %s", from, err, out)
	}
	return nil
}

func tail(out []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

// deleteUnit removes each finding's declaration lines, position.line through
// position.end_line, from its file below target, the lines of each file
// removed from the last up, then drops the imports a removal left unused in
// each Go file. A finding whose file is the whole subject (its span covers
// every line) removes the file.
func deleteUnit(target string, findings []map[string]any) error {
	spans := map[string][][2]int{}
	for _, f := range findings {
		pos := asObject(f["position"])
		path, _ := field(pos, "path").(string)
		line, end := lineOf(field(pos, "line")), lineOf(field(pos, "end_line"))
		if path == "" || line < 1 {
			return fmt.Errorf("a finding of %s names no position", field(asObject(f["symbol"]), "ref"))
		}
		spans[path] = append(spans[path], [2]int{line, max(end, line)})
	}
	for _, path := range slices.Sorted(maps.Keys(spans)) {
		if err := deleteSpans(filepath.Join(target, filepath.FromSlash(path)), spans[path]); err != nil {
			return err
		}
	}
	return nil
}

// lineOf is a report's line number, decoded as a json.Number; zero where the
// value is no positive integer.
func lineOf(v any) int {
	n, ok := v.(json.Number)
	if !ok {
		return 0
	}
	i, err := n.Int64()
	if err != nil || i < 1 {
		return 0
	}
	return int(i)
}

func deleteSpans(file string, spans [][2]int) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	slices.SortFunc(spans, func(a, b [2]int) int { return b[0] - a[0] })
	if len(spans) == 1 && spans[0][0] == 1 && spans[0][1] >= len(lines) {
		return os.Remove(file)
	}
	for _, s := range spans {
		if s[1] > len(lines) {
			return fmt.Errorf("%s has %d lines, and a finding spans %d to %d", file, len(lines), s[0], s[1])
		}
		lines = slices.Delete(lines, s[0]-1, s[1])
	}
	out := []byte(strings.Join(lines, ""))
	if strings.HasSuffix(file, ".go") {
		if fixed, err := imports.Process(file, out, &imports.Options{Comments: true, TabIndent: true, TabWidth: 8}); err == nil {
			out = fixed
		}
	}
	return os.WriteFile(file, out, 0o600) //nolint:gosec // G703: a file of the oracle's own scratch copy
}

// checkCommand is one build or test command of a module or package in a
// tree: every Go module builds, vets and tests; every npm package with a
// package.json runs its build and test scripts where it names them, after its
// type check where it has a tsconfig.json.
type checkCommand struct {
	rel, name string
	argv      [][]string
}

func (c checkCommand) run(ctx context.Context, dir string) ([]byte, error) {
	var all bytes.Buffer
	for _, argv := range c.argv {
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // the oracle's own fixed commands
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CI=true")
		out, err := cmd.CombinedOutput()
		all.Write(out)
		if err != nil {
			return all.Bytes(), fmt.Errorf("%s: %w", strings.Join(argv, " "), err)
		}
	}
	return all.Bytes(), nil
}

// skippedDirs are the directories below a tree that hold no module of its own.
var skippedDirs = []string{".git", "node_modules", "vendor", "testdata", "dist"}

func checkCommands(root string) ([]checkCommand, error) {
	var out []checkCommand
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && slices.Contains(skippedDirs, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(p))
		if err != nil {
			return err
		}
		switch d.Name() {
		case "go.mod":
			out = append(out, checkCommand{rel: rel, name: "go", argv: [][]string{
				{"go", "build", allPackages}, {"go", "vet", allPackages}, {"go", "test", "-count=1", allPackages},
			}})
		case "package.json":
			argv := [][]string{}
			if _, statErr := os.Stat(filepath.Join(filepath.Dir(p), "tsconfig.json")); statErr == nil {
				argv = append(argv, []string{"npx", "--no-install", "tsc", "--noEmit", "-p", "."})
			}
			argv = append(argv, []string{npmTool, "run", "--if-present", "build"}, []string{npmTool, "test", "--if-present"})
			out = append(out, checkCommand{rel: rel, name: npmTool, argv: argv})
		}
		return nil
	})
	return out, err
}

func cmdOracle(args []string) (int, error) {
	flags := flag.NewFlagSet("oracle", flag.ContinueOnError)
	out := flags.String("out", "", "the measurement directory")
	against := flags.String("against", "trio,prev", "the sides whose differences the oracle checks")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if *out == "" {
		return 2, fmt.Errorf("%w: oracle needs --out", errUsage)
	}
	results, err := runOracle(context.Background(), *out, strings.Split(*against, ","))
	if err != nil {
		return 1, err
	}
	falseDead := 0
	for _, r := range results {
		fmt.Printf("%s\t%s\t%s\t%s\t%s\t%s\n", r.verdict, r.unit.leg, r.unit.target, r.unit.component, r.unit.refs(), strings.ReplaceAll(r.detail, "\n", " | "))
		if r.verdict == verdictFalseDead {
			falseDead++
		}
	}
	fmt.Printf("oracle: %d units, %d false dead\n", len(results), falseDead)
	if falseDead > 0 {
		return 1, nil
	}
	return 0, nil
}

// runOracle judges every unit a side against changed, each unit once though
// several legs or sides change it.
func runOracle(ctx context.Context, out string, against []string) ([]oracleResult, error) {
	var results []oracleResult
	seen := map[string]bool{}
	for _, leg := range legs {
		dirs, err := targetDirs(filepath.Join(out, leg))
		if err != nil {
			return nil, err
		}
		for _, target := range dirs {
			dir := filepath.Join(out, leg, filepath.FromSlash(target))
			found, err := judgeTarget(ctx, dir, leg, target, against, seen)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", leg, target, err)
			}
			results = append(results, found...)
		}
	}
	return results, nil
}

func judgeTarget(ctx context.Context, dir, leg, target string, against []string, seen map[string]bool) ([]oracleResult, error) {
	head, ok, err := readSide(dir, headSide)
	if err != nil || !ok || head.report == nil {
		return nil, err
	}
	units, err := unitsOf(dir, leg, target, against, head.report, seen)
	if err != nil || len(units) == 0 {
		return nil, err
	}
	tree, err := readTargetTree(dir)
	if err != nil {
		return nil, err
	}
	control := map[string]bool{}
	results := make([]oracleResult, 0, len(units))
	for i := range units {
		r, judgeErr := judgeUnit(ctx, tree, &units[i], control)
		if judgeErr != nil {
			return nil, judgeErr
		}
		results = append(results, r)
	}
	return results, nil
}

// unitsOf is each unit of the head's report that a side against changed and
// that no earlier target or leg already gave, marked in seen.
func unitsOf(dir, leg, target string, against []string, head map[string]any, seen map[string]bool) ([]unit, error) {
	var units []unit
	for _, name := range against {
		other, ok, err := readSide(dir, name)
		if err != nil {
			return nil, err
		}
		// A side that wrote no report already gives a blocking row, and
		// nothing of the head's report is checked against it here.
		if !ok || other.report == nil {
			continue
		}
		for _, u := range changedUnits(leg, target, other.report, head) {
			key := target + " " + u.refs()
			if !seen[key] {
				seen[key] = true
				units = append(units, u)
			}
		}
	}
	return units, nil
}
