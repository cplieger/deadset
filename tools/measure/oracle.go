package main

import (
	"bytes"
	"context"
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

// fullLeg is the leg whose head report lists every member of a component the
// other legs may leave out: no cap, and the lowest minimum confidence.
const fullLeg = "possible"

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
// of the head's report, its joint deletions among them, and the build
// configurations those findings hold in. missing names why the reports do
// not list every member of the component, empty where they do.
type unit struct {
	leg, target, component, missing string
	findings                        []map[string]any
	configurations                  []configuration
}

// configuration is one build configuration of a report.
type configuration struct {
	ID   string   `json:"id"`
	OS   string   `json:"os"`
	Arch string   `json:"arch"`
	Tags []string `json:"tags"`
}

func (u *unit) refs() string {
	refs := make([]string, 0, len(u.findings))
	for _, f := range u.findings {
		refs = append(refs, fmt.Sprint(field(asObject(f["symbol"]), "ref")))
	}
	slices.Sort(refs)
	return strings.Join(refs, ",")
}

// edit is the unit's identity for judging once: the subjects it deletes, by
// file and position, and the configurations it is checked under.
func (u *unit) edit() string {
	parts := make([]string, 0, len(u.findings)+len(u.configurations))
	for _, f := range u.findings {
		pos := asObject(f["position"])
		parts = append(parts, fmt.Sprintf("%v:%v:%v-%v", field(pos, "path"), field(pos, "line"), field(pos, "column"), field(pos, "end_line")))
	}
	slices.Sort(parts)
	for _, c := range u.configurations {
		parts = append(parts, "@"+c.ID)
	}
	return u.target + " " + strings.Join(parts, " ")
}

// changedUnits is, for one leg and target, each component of the head's
// report holding a deletable finding that no finding of the side against
// matches field for field: a new finding, or one whose membership,
// fixability, confidence or component changed. Each unit holds every member
// the head lists, from full (the full leg's head report, nil where absent)
// where after leaves members out.
func changedUnits(leg, target string, before, after, full map[string]any) []unit {
	var units []unit
	for _, id := range changedComponents(objects(before["findings"]), objects(after["findings"])) {
		u := completeUnit(leg, target, id, after, full)
		if len(u.findings) > 0 || u.missing != "" {
			units = append(units, u)
		}
	}
	return units
}

// completeUnit is component id of report as a unit, read from full instead
// where report lists fewer members than the component counts.
func completeUnit(leg, target, id string, report, full map[string]any) unit {
	u := unit{leg: leg, target: target, component: id}
	members, count := componentMembers(report, id)
	if len(members) != count && full != nil {
		if fullID, ok := sameComponent(members, full); ok {
			report = full
			members, count = componentMembers(full, fullID)
		}
	}
	if len(members) != count {
		u.missing = fmt.Sprintf("the reports list %d of the %d members of component %s", len(members), count, id)
	}
	for _, f := range members {
		if f["fixability"] == fixabilityDeletable {
			u.findings = append(u.findings, f)
		}
	}
	u.configurations = configurationsOf(report)
	return u
}

// sameComponent is the id full gives the component one of members is in.
func sameComponent(members []map[string]any, full map[string]any) (string, bool) {
	refs := map[any]bool{}
	for _, f := range members {
		refs[field(asObject(f["symbol"]), "ref")] = true
	}
	for _, f := range objects(full["findings"]) {
		if refs[field(asObject(f["symbol"]), "ref")] {
			return componentOf(f), true
		}
	}
	return "", false
}

// configurationsOf is, in id order, every configuration report declares:
// deleting a declaration changes every build of its file, the ones the
// finding does not hold in included.
func configurationsOf(report map[string]any) []configuration {
	configs := map[string]configuration{}
	for _, c := range objects(report["configurations"]) {
		var one configuration
		if data, err := json.Marshal(c); err == nil && json.Unmarshal(data, &one) == nil {
			configs[one.ID] = one
		}
	}
	out := make([]configuration, 0, len(configs))
	for _, id := range slices.Sorted(maps.Keys(configs)) {
		out = append(out, configs[id])
	}
	return out
}

// componentMembers is every finding of component id in report, and the
// member count the component states (the members' count where none does).
func componentMembers(report map[string]any, id string) (members []map[string]any, count int) {
	count = -1
	for _, f := range objects(report["findings"]) {
		if componentOf(f) != id {
			continue
		}
		members = append(members, f)
		if n := lineOf(field(asObject(f["component"]), "symbol_count")); n > 0 {
			count = n
		}
	}
	if count < 0 {
		count = len(members)
	}
	return members, count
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

// checkCommand is one build or test command of a module or package of a
// tree, run in its directory under env added to the sandbox.
type checkCommand struct {
	// fn runs in place of argv, in the command's directory.
	fn        func(ctx context.Context, dir string) ([]byte, error)
	rel, name string
	argv      []string
	env       []string
	// surface marks a consumer leg: its output is a surface, and an edit
	// that loses a name of the control's surface fails it.
	surface bool
}

func (c *checkCommand) key() string { return c.rel + ": " + c.name }

func (c *checkCommand) run(ctx context.Context, root string, sandbox []string) ([]byte, error) {
	if c.fn != nil {
		return c.fn(ctx, filepath.Join(root, c.rel))
	}
	cmd := exec.CommandContext(ctx, c.argv[0], c.argv[1:]...) //nolint:gosec // the oracle's own fixed commands
	cmd.Dir = filepath.Join(root, c.rel)
	cmd.Env = append(slices.Clone(sandbox), c.env...)
	out, err := c.output(cmd)
	if err != nil {
		return out, fmt.Errorf("%s: %w", strings.Join(c.argv, " "), err)
	}
	return out, nil
}

// output is what cmd prints: its standard output alone for a surface, both
// streams for any other command.
func (c *checkCommand) output(cmd *exec.Cmd) ([]byte, error) {
	if !c.surface {
		return cmd.CombinedOutput()
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return append(out, stderr.Bytes()...), err
	}
	return out, nil
}

// skippedDirs are the directories below a tree that hold no module of its own.
var skippedDirs = []string{".git", "node_modules", "vendor", "testdata", "dist"}

// checkCommands is every check command of the tree at root, in the order
// they run: each Go module builds, vets and tests natively and vets under
// each of configurations that is not the native build; each npm package
// type-checks where it has a tsconfig.json and runs its build and test
// scripts where its package.json names them.
func checkCommands(root string, configurations []configuration) ([]checkCommand, error) {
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
			out = append(out, goCommands(rel, configurations)...)
		case "package.json":
			commands, err := npmCommands(p, rel)
			if err != nil {
				return err
			}
			out = append(out, commands...)
		}
		return nil
	})
	return out, err
}

func goCommands(rel string, configurations []configuration) []checkCommand {
	out := []checkCommand{
		{rel: rel, name: "go build", argv: []string{"go", "build", allPackages}},
		{rel: rel, name: "go vet", argv: []string{"go", "vet", allPackages}},
		{rel: rel, name: "go test", argv: []string{"go", "test", "-count=1", allPackages}},
	}
	for _, c := range configurations {
		if c.ID == "" || c.OS == nativeOS && c.Arch == nativeArch && len(c.Tags) == 0 {
			continue
		}
		out = append(out, checkCommand{
			rel: rel, name: "go vet " + c.ID, argv: []string{"go", "vet", "-tags=" + strings.Join(c.Tags, ","), allPackages},
			env: []string{"GOOS=" + c.OS, "GOARCH=" + c.Arch},
		})
	}
	return out
}

// The configuration the oracle's go commands build natively, the one run.sh
// analyzes a corpus fixture under.
const (
	nativeOS   = "linux"
	nativeArch = "amd64"
)

func npmCommands(manifest, rel string) ([]checkCommand, error) {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return nil, err
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, fmt.Errorf("%s: %w", manifest, err)
	}
	var out []checkCommand
	if _, err := os.Stat(filepath.Join(filepath.Dir(manifest), "tsconfig.json")); err == nil {
		out = append(out, checkCommand{rel: rel, name: "tsc", argv: []string{"npx", "--no-install", "tsc", "--noEmit", "-p", "."}})
	}
	for _, script := range []string{"build", "test"} {
		if _, ok := pkg.Scripts[script]; ok {
			out = append(out, checkCommand{rel: rel, name: "npm " + script, argv: []string{npmTool, "run", script}})
		}
	}
	return out, nil
}

// targetJudge judges the units of one target: its tree, its check commands,
// which of them pass on both control runs of an unmodified copy, the surface
// each consumer leg printed there, and the scratch directory the sandbox
// writes in.
type targetJudge struct {
	tree     *targetTree
	refused  error
	stable   map[string]bool
	surfaces map[string][]byte
	scratch  string
	sandbox  []string
	commands []checkCommand
}

// newTargetJudge copies the tree twice and runs every check command in
// order in each copy: a command is judged only where both runs pass, and a
// consumer leg only where both print one surface. A tree the oracle cannot
// copy whole is refused, and every unit of it unjudged.
func newTargetJudge(ctx context.Context, tree *targetTree, units []unit, head map[string]any) (*targetJudge, error) {
	scratch, err := os.MkdirTemp("", "measure-oracle-")
	if err != nil {
		return nil, err
	}
	j := &targetJudge{tree: tree, scratch: scratch, stable: map[string]bool{}, surfaces: map[string][]byte{}}
	if j.sandbox, err = sandbox(ctx, scratch); err != nil {
		return j, err
	}
	if j.commands, err = judgeCommands(tree.root, units, head); err != nil {
		return j, err
	}
	passed := map[string]int{}
	for round := range 2 {
		if err := j.control(ctx, filepath.Join(scratch, fmt.Sprintf("control-%d", round)), passed); err != nil || j.refused != nil {
			return j, err
		}
	}
	for key, n := range passed {
		j.stable[key] = n == 2
	}
	return j, nil
}

// judgeCommands is every command a unit of the tree at root is judged by, in
// the order they run: each module's go generate first where a unit edits a
// schema, then the build and test commands under every configuration head
// declares, then the consumer leg of each library language of head.
func judgeCommands(root string, units []unit, head map[string]any) ([]checkCommand, error) {
	checks, err := checkCommands(root, configurationsOf(head))
	if err != nil {
		return nil, err
	}
	var commands []checkCommand
	if slices.ContainsFunc(units, func(u unit) bool { return editsSchema(&u) }) {
		for i := range checks {
			if checks[i].name != "go build" {
				continue
			}
			generate, genErr := generateCommand(root, checks[i].rel)
			if genErr != nil {
				return nil, genErr
			}
			if generate != nil {
				commands = append(commands, *generate)
			}
		}
	}
	consumers, err := surfaceCommands(root, libraryLanguages(head))
	if err != nil {
		return nil, err
	}
	return append(append(commands, checks...), consumers...), nil
}

// control runs every check command in order in one unmodified copy at
// copyRoot, counting each that passes in passed; a consumer leg passes the
// second round only by printing the first round's surface.
func (j *targetJudge) control(ctx context.Context, copyRoot string, passed map[string]int) error {
	if err := copyTree(ctx, j.tree.root, copyRoot); err != nil {
		if errors.Is(err, errOutwardLink) {
			j.refused = err
			return nil
		}
		return err
	}
	for i := range j.commands {
		c := &j.commands[i]
		out, runErr := c.run(ctx, copyRoot, j.sandbox)
		if runErr != nil {
			continue
		}
		if c.surface {
			if first, ok := j.surfaces[c.key()]; ok && !bytes.Equal(first, out) {
				continue
			}
			j.surfaces[c.key()] = out
		}
		passed[c.key()]++
	}
	return os.RemoveAll(copyRoot)
}

func (j *targetJudge) close() { _ = os.RemoveAll(j.scratch) }

// judge deletes the unit in a fresh copy and runs the check commands in
// order: a stable command that fails, or a consumer leg whose surface loses a
// name, makes the unit a false dead. A unit the oracle cannot delete
// exactly, that no stable command checks, or that edits a schema no stable
// go generate regenerates, is unjudged.
func (j *targetJudge) judge(ctx context.Context, u *unit) (oracleResult, error) {
	unjudged := func(detail string) (oracleResult, error) {
		return oracleResult{unit: *u, verdict: verdictUnjudged, detail: detail}, nil
	}
	if reason := j.unjudgeable(u); reason != "" {
		return unjudged(reason)
	}
	copyRoot := filepath.Join(j.scratch, "unit")
	defer os.RemoveAll(copyRoot)
	if err := copyTree(ctx, j.tree.root, copyRoot); err != nil {
		return oracleResult{}, err
	}
	root, err := os.OpenRoot(filepath.Join(copyRoot, j.tree.target))
	if err != nil {
		return oracleResult{}, err
	}
	err = deleteUnit(root, u.findings)
	root.Close()
	if errors.Is(err, errNoEdit) {
		return unjudged(err.Error())
	}
	if err != nil {
		return oracleResult{}, err
	}
	var judged, unstable []string
	for i := range j.commands {
		c := &j.commands[i]
		if !j.stable[c.key()] {
			unstable = append(unstable, c.key())
			continue
		}
		judged = append(judged, c.key())
		if failure := j.check(ctx, c, copyRoot); failure != "" {
			return oracleResult{unit: *u, verdict: verdictFalseDead, detail: failure}, nil
		}
	}
	if len(judged) == 0 {
		return unjudged("no check command passes twice on the unmodified tree: " + strings.Join(unstable, ", "))
	}
	detail := "passed " + strings.Join(judged, ", ")
	if len(unstable) > 0 {
		detail += "; not judged, failing on the unmodified tree: " + strings.Join(unstable, ", ")
	}
	return oracleResult{unit: *u, verdict: verdictPass, detail: detail}, nil
}

// unjudgeable is why the oracle cannot judge u before it edits anything,
// empty where it can.
func (j *targetJudge) unjudgeable(u *unit) string {
	regenerates := func(c checkCommand) bool { return c.name == goGenerate && j.stable[c.key()] }
	switch {
	case j.refused != nil:
		return j.refused.Error()
	case u.missing != "":
		return u.missing
	case editsSchema(u) && !slices.ContainsFunc(j.commands, regenerates):
		return "the unit edits a schema whose bindings no go generate of the tree regenerates on the unmodified tree"
	}
	return ""
}

// check runs c in the edited copy at copyRoot: its failure, or the names its
// surface loses against the control's, empty where it holds.
func (j *targetJudge) check(ctx context.Context, c *checkCommand, copyRoot string) string {
	out, err := c.run(ctx, copyRoot, j.sandbox)
	if err != nil {
		return fmt.Sprintf("%s: %v\n%s", c.key(), err, tail(out, 20))
	}
	if lost := lostNames(j.surfaces[c.key()], out); c.surface && len(lost) > 0 {
		return fmt.Sprintf("%s: a consumer loses %s", c.key(), strings.Join(lost, ", "))
	}
	return ""
}

func tail(out []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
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

func cmdOracle(args []string) (int, error) {
	flags := flag.NewFlagSet("oracle", flag.ContinueOnError)
	out := flags.String("out", "", "the measurement directory")
	against := flags.String("against", "trio,prev", "the sides whose differences the oracle checks")
	known := flags.String("known", "", "the known-failure list a failure must be in, and every entry of a checked target a failure of")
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
	counts := map[string]int{}
	var listing bytes.Buffer
	var failures []string
	for i := range results {
		r := &results[i]
		counts[r.verdict]++
		key := strings.Join([]string{r.verdict, r.unit.leg, r.unit.target, r.unit.component, r.unit.refs()}, "\t")
		fmt.Fprintf(&listing, "%s\t%s\n", key, strings.ReplaceAll(r.detail, "\n", " | "))
		if r.verdict != verdictPass {
			failures = append(failures, key)
		}
	}
	fmt.Print(listing.String())
	fmt.Printf("oracle: %d units, %d pass, %d false dead, %d unjudged\n", len(results), counts[verdictPass], counts[verdictFalseDead], counts[verdictUnjudged])
	if *known == "" {
		return min(len(failures), 1), nil
	}
	checked, err := measuredTargets(*out)
	if err != nil {
		return 1, err
	}
	problems, err := reconcileKnown(*known, toolOracle, failures, checked)
	if err != nil {
		return 1, err
	}
	return min(printKnown(problems), 1), nil
}

// measuredTargets is every target some leg of the measurement at out holds.
func measuredTargets(out string) ([]string, error) {
	var all []string
	for _, leg := range legs {
		dirs, err := targetDirs(filepath.Join(out, leg))
		if err != nil {
			return nil, err
		}
		all = append(all, dirs...)
	}
	return slices.Compact(slices.Sorted(slices.Values(all))), nil
}

// runOracle judges every unit a side against changed, each edit once though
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
			found, err := judgeTarget(ctx, out, leg, target, against, seen)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", leg, target, err)
			}
			results = append(results, found...)
		}
	}
	return results, nil
}

func judgeTarget(ctx context.Context, out, leg, target string, against []string, seen map[string]bool) ([]oracleResult, error) {
	dir := filepath.Join(out, leg, filepath.FromSlash(target))
	head, ok, err := readSide(dir, headSide)
	if err != nil || !ok || head.report == nil {
		return nil, err
	}
	var full map[string]any
	fullHead, hasFull, err := readSide(filepath.Join(out, fullLeg, filepath.FromSlash(target)), headSide)
	if err != nil {
		return nil, err
	}
	if hasFull {
		full = fullHead.report
	}
	units, err := unitsOf(dir, leg, target, against, head.report, full, seen)
	if err != nil || len(units) == 0 {
		return nil, err
	}
	tree, err := readTargetTree(dir)
	if err != nil {
		return nil, err
	}
	judge, err := newTargetJudge(ctx, tree, units, head.report)
	if judge != nil {
		defer judge.close()
	}
	if err != nil {
		return nil, err
	}
	results := make([]oracleResult, 0, len(units))
	for i := range units {
		r, judgeErr := judge.judge(ctx, &units[i])
		if judgeErr != nil {
			return nil, judgeErr
		}
		results = append(results, r)
	}
	return results, nil
}

// unitsOf is each unit of the head's report that a side against changed and
// whose edit no earlier target or leg already gave, marked in seen.
func unitsOf(dir, leg, target string, against []string, head, full map[string]any, seen map[string]bool) ([]unit, error) {
	var units []unit
	for _, name := range against {
		other, ok, err := readSide(dir, name)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		// A side that wrote no report holds no finding, so every unit of
		// the head's report is new against it.
		before := other.report
		if before == nil {
			before = map[string]any{}
		}
		for _, u := range changedUnits(leg, target, before, head, full) {
			if key := u.edit(); !seen[key] {
				seen[key] = true
				units = append(units, u)
			}
		}
	}
	return units, nil
}
