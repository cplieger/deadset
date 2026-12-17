package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/cplieger/deadset/v2/internal/contract"
	"golang.org/x/sync/errgroup"
)

// The metamorphic checks (each run over a scratch copy of a target the
// measurement analyzed, by the head side, in the defaults leg).
const (
	checkOrder    = "order"    // one ordered list of the configuration reversed: the same report bytes
	checkCaller   = "caller"   // a real caller of a reported declaration: its finding goes, none rises
	checkUnread   = "unread"   // the sole caller of a live declaration unreadable: the loss shows, nothing added, none rises
	checkConsumer = "consumer" // a declared consumer unreadable: the loss shows, what changes is probable, none rises
)

// orderedKeys are the members of analysis an order check reverses, each on
// its own, so a reversal one key hides another cannot undo.
var orderedKeys = []string{"configurations", "languages"}

// The files the checks add to a package.
const (
	callerFile = "zz_metamorphic_caller.go"
	unreadFile = "zz_metamorphic_unread.go"
)

// fleetMetamorphic are the fleet targets the checks run on, one per language.
var fleetMetamorphic = []string{"fleet/marotte", "fleet/web-terminal-ui", "fleet/subflux"}

// metamorphicResult is one check's answer for one target.
type metamorphicResult struct {
	verdict, check, target, detail string // verdict: verdictPass, verdictFail or verdictInapplicable
}

// metamorphic is one measurement's checks: the side whose build runs them
// (the head, or another side to show a failure predates it), and how many
// checks of each kind one target runs.
type metamorphic struct {
	out, repo, side, form string
	callers, packages     int
}

func cmdMetamorphic(args []string) (int, error) {
	flags := flag.NewFlagSet("metamorphic", flag.ContinueOnError)
	m := metamorphic{}
	flags.StringVar(&m.out, "out", "", "the measurement directory")
	flags.StringVar(&m.side, "side", headSide, "the side whose build runs the checks: head, trio or prev")
	set := flags.String("set", setCorpus, "the targets: corpus (every fixture) or fleet (one target per language)")
	only := flags.String("only", "", "one target to check, by its id")
	flags.IntVar(&m.callers, "callers", 1, "the reported declarations given a caller, per target")
	flags.IntVar(&m.packages, "packages", 1, "the packages made unreadable, per target")
	jobs := flags.Int("jobs", 4, "the targets checked at once")
	known := flags.String("known", "", "the known-failure list a failure must be in, and every entry of a checked target a failure of")
	if err := flags.Parse(args); err != nil {
		return 2, fmt.Errorf("%w: %v", errUsage, err)
	}
	if m.out == "" || (*set != setCorpus && *set != setFleet) || !isSide(m.side) {
		return 2, fmt.Errorf("%w: metamorphic needs --out, --set corpus or fleet, and --side head, trio or prev", errUsage)
	}
	root, err := contract.Root()
	if err != nil {
		return 1, err
	}
	m.repo = root
	if m.form, err = sideForm(root, m.side); err != nil {
		return 1, err
	}
	targets, err := metamorphicTargets(m.out, *set, *only)
	if err != nil {
		return 1, err
	}
	results, err := m.checkTargets(targets, *jobs)
	if err != nil {
		return 1, err
	}
	scope := targets
	if witnesses := witnessesOf(*set, *only); witnesses.scope != "" {
		results = append(results, witnesses.missing(results)...)
		scope = append(scope, witnesses.scope)
	}
	failures := printResults(results, len(targets))
	if *known == "" {
		return min(len(failures), 1), nil
	}
	problems, knownErr := reconcileKnown(*known, toolMetamorphic, failures, scope)
	if knownErr != nil {
		return 1, knownErr
	}
	return min(printKnown(problems), 1), nil
}

// checkTargets runs every check of each target, jobs targets at once.
func (m *metamorphic) checkTargets(targets []string, jobs int) ([]metamorphicResult, error) {
	var (
		mu      sync.Mutex
		results []metamorphicResult
	)
	group := errgroup.Group{}
	group.SetLimit(jobs)
	for _, target := range targets {
		group.Go(func() error {
			found, err := m.checkTarget(context.Background(), target)
			if err != nil {
				return fmt.Errorf("%s: %w", target, err)
			}
			mu.Lock()
			results = append(results, found...)
			mu.Unlock()
			return nil
		})
	}
	return results, group.Wait()
}

// witnesses are the properties a run must judge on some target, and the
// scope its failure names: a run whose every target leaves a property
// inapplicable checks nothing of it. The corpus set as a whole witnesses each
// Go property, and each Go fleet target witnesses the caller and unread
// checks on itself; a corpus run of one fixture, and a fleet target of
// another language, need none.
type witnesses struct {
	scope  string
	checks []string
}

func witnessesOf(set, only string) witnesses {
	switch {
	case set == setCorpus && only == "":
		return witnesses{scope: setCorpus, checks: []string{checkOrder + " configurations", checkCaller, checkUnread, checkConsumer}}
	case set == setFleet && slices.Contains(goFleetTargets, only):
		return witnesses{scope: only, checks: []string{checkCaller, checkUnread}}
	}
	return witnesses{}
}

// goFleetTargets are the fleet targets of fleetMetamorphic whose language is Go.
var goFleetTargets = []string{"fleet/marotte", "fleet/subflux"}

// missing is a failure for each check of w no result judged, pass or fail.
func (w witnesses) missing(results []metamorphicResult) []metamorphicResult {
	var out []metamorphicResult
	for _, check := range w.checks {
		if !slices.ContainsFunc(results, func(r metamorphicResult) bool {
			return r.check == check && r.verdict != verdictInapplicable
		}) {
			out = append(out, metamorphicResult{verdict: verdictFail, check: check, target: w.scope, detail: "no target judges the property"})
		}
	}
	return out
}

// printResults prints every result that did not pass and the counts, and
// returns the key of each failure.
func printResults(results []metamorphicResult, targets int) []string {
	slices.SortFunc(results, func(a, b metamorphicResult) int {
		return strings.Compare(a.target+" "+a.check+" "+a.detail, b.target+" "+b.check+" "+b.detail)
	})
	counts := map[string]int{}
	var failures []string
	for _, r := range results {
		counts[r.verdict]++
		if r.verdict == verdictPass {
			continue
		}
		key := strings.Join([]string{r.verdict, r.check, r.target, strings.ReplaceAll(r.detail, "\n", " | ")}, "\t")
		fmt.Println(key)
		if r.verdict == verdictFail {
			failures = append(failures, key)
		}
	}
	fmt.Printf("metamorphic: %d targets, %d pass, %d fail, %d inapplicable\n", targets, counts[verdictPass], counts[verdictFail], counts[verdictInapplicable])
	return failures
}

// isSide reports whether name is a side run.sh runs.
func isSide(name string) bool {
	return slices.Contains([]string{headSide, trioSide, prevSide}, name)
}

// metamorphicTargets is every target of the set the defaults leg holds a head
// report for.
func metamorphicTargets(out, set, only string) ([]string, error) {
	dirs, err := targetDirs(filepath.Join(out, "defaults"))
	if err != nil {
		return nil, err
	}
	var targets []string
	for _, target := range dirs {
		switch {
		case only != "" && target != only:
			continue
		case set == setCorpus && !strings.HasPrefix(target, "corpus/"):
			continue
		case set == setFleet && !slices.Contains(fleetMetamorphic, target):
			continue
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func (m *metamorphic) checkTarget(ctx context.Context, target string) ([]metamorphicResult, error) {
	dir := filepath.Join(m.out, "defaults", filepath.FromSlash(target))
	head, ok, err := readSide(dir, m.side)
	if err != nil {
		return nil, err
	}
	if !ok || head.report == nil {
		return []metamorphicResult{{verdictInapplicable, "all", target, "the head wrote no report"}}, nil
	}
	tree, err := readTargetTree(dir)
	if err != nil {
		return nil, err
	}
	checks, err := m.checksOf(ctx, tree, target, head.report)
	if err != nil {
		return nil, err
	}
	results := make([]metamorphicResult, 0, len(checks))
	for _, c := range checks {
		r, checkErr := c.run()
		if checkErr != nil {
			return nil, fmt.Errorf("%s: %w", c.name, checkErr)
		}
		r.check, r.target = c.name, target
		results = append(results, r)
	}
	return results, nil
}

// namedCheck is one check a target runs, by its name.
type namedCheck struct {
	run  func() (metamorphicResult, error)
	name string
}

// checksOf is every check a target's tree and head report admit.
func (m *metamorphic) checksOf(ctx context.Context, tree *targetTree, target string, report map[string]any) ([]namedCheck, error) {
	var checks []namedCheck
	for _, key := range orderedKeys {
		checks = append(checks, namedCheck{name: checkOrder + " " + key, run: func() (metamorphicResult, error) { return m.orderCheck(ctx, tree, target, key) }})
	}
	for _, f := range callerCandidates(tree, report, m.callers) {
		checks = append(checks, namedCheck{name: checkCaller, run: func() (metamorphicResult, error) {
			return m.callerCheck(ctx, tree, target, report, f)
		}})
	}
	packages, err := soleCallers(filepath.Join(tree.root, tree.target), report, m.packages)
	if err != nil {
		return nil, err
	}
	for _, pkg := range packages {
		checks = append(checks, namedCheck{name: checkUnread, run: func() (metamorphicResult, error) {
			return m.unreadCheck(ctx, tree, target, report, pkg)
		}})
	}
	consumers, err := goConsumers(tree)
	if err != nil {
		return nil, err
	}
	if len(consumers) > 0 {
		checks = append(checks, namedCheck{name: checkConsumer, run: func() (metamorphicResult, error) {
			return m.consumerCheck(ctx, tree, target, report, consumers[0])
		}})
	}
	return checks, nil
}

// scratchCopy copies the target's tree for one check and rewrites the
// absolute paths its corpus documents name into the copy.
func scratchCopy(ctx context.Context, tree *targetTree) (copied *targetTree, cleanup func(), err error) {
	scratch, err := os.MkdirTemp("", "measure-metamorphic-")
	if err != nil {
		return nil, nil, err
	}
	cleanup = func() { os.RemoveAll(scratch) }
	copyRoot := filepath.Join(scratch, "tree")
	err = copyTree(ctx, tree.root, copyRoot)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	if tree.kind == setCorpus {
		for _, name := range []string{"options", "deadset.json", "scope.json"} {
			path := filepath.Join(copyRoot, name)
			data, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err == nil {
				err = os.WriteFile(path, bytes.ReplaceAll(data, []byte(tree.root), []byte(copyRoot)), 0o600) //nolint:gosec // G703: a document of this check's own scratch copy
			}
			if err != nil {
				cleanup()
				return nil, nil, err
			}
		}
	}
	return &targetTree{root: copyRoot, target: tree.target, kind: tree.kind}, cleanup, nil
}

// sidePath is the PATH a side runs under, as run.sh builds it.
func sidePath(side string) string {
	dirs := []string{filepath.Join(side, "bin"), filepath.Join(side, "js", "bin")}
	for _, tool := range []string{"go", "node"} {
		if p, err := exec.LookPath(tool); err == nil {
			if resolved, err := filepath.EvalSymlinks(p); err == nil {
				dirs = append(dirs, filepath.Dir(resolved))
			}
		}
	}
	return strings.Join(append(dirs, "/usr/bin", "/bin"), string(os.PathListSeparator))
}

// configFile is the configuration a check may reorder: a corpus fixture's
// central file, else the target's own deadset.json.
func configFile(tree *targetTree) string {
	if tree.kind == setCorpus {
		return filepath.Join(tree.root, "deadset.json")
	}
	return filepath.Join(tree.root, tree.target, "deadset.json")
}

// orderCheck reverses the configuration's analysis member key, where it
// names two or more, and requires the same report bytes in both orders, or
// the same refusal.
func (m *metamorphic) orderCheck(ctx context.Context, tree *targetTree, target, key string) (metamorphicResult, error) {
	copied, cleanup, err := scratchCopy(ctx, tree)
	if err != nil {
		return metamorphicResult{}, err
	}
	defer cleanup()
	path := configFile(copied)
	config, reversed, err := reversedConfig(path, key)
	if err != nil || !reversed {
		return metamorphicResult{verdict: verdictInapplicable, detail: "no configuration lists analysis." + key + " in an order"}, err
	}
	before, err := m.analyze(ctx, copied, target)
	if err != nil {
		return metamorphicResult{}, err
	}
	err = writeJSON(path, config)
	if err != nil {
		return metamorphicResult{}, err
	}
	after, err := m.analyze(ctx, copied, target)
	if err != nil {
		return metamorphicResult{}, err
	}
	detail := "reversed analysis." + key
	switch {
	case before.refused() && after.refused() && before.class == after.class:
		return metamorphicResult{verdict: verdictPass, detail: detail + ": " + before.class + " in both orders"}, nil
	case before.report == nil || after.report == nil:
		return metamorphicResult{verdict: verdictFail, detail: fmt.Sprintf("%s: %s before, %s after", detail, outcome(before), outcome(after))}, nil
	case !sameBytes(before.raw, after.raw):
		return metamorphicResult{verdict: verdictFail, detail: detail + ": another report"}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
}

// outcome names what a run gave: a report, or its failure.
func outcome(a *analysis) string {
	if a.report != nil {
		return "a report"
	}
	return a.failure()
}

// reversedConfig is the configuration at path with its analysis member key
// reversed, and whether it names two or more; false where the file is absent.
func reversedConfig(path, key string) (config map[string]any, reversed bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	config, err = decodeObject(data)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", path, err)
	}
	list, ok := asObject(config["analysis"])[key].([]any)
	if !ok || len(list) < 2 {
		return config, false, nil
	}
	slices.Reverse(list)
	return config, true, nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

// platformWords are the GOOS and GOARCH values a file name's suffix can
// constrain a file by.
var platformWords = strings.Fields("aix android darwin dragonfly freebsd hurd illumos ios js linux nacl netbsd openbsd plan9 solaris wasip1 windows zos " +
	"386 amd64 amd64p32 arm arm64 arm64be armbe loong64 mips mipsle mips64 mips64le mips64p32 mips64p32le ppc ppc64 ppc64le riscv riscv64 s390 s390x sparc sparc64 wasm test")

// callerCandidates are up to n Go findings a caller can be written for: a
// deletable package-level function (not generic), variable or constant of a
// file every configuration builds, outside the tests.
func callerCandidates(tree *targetTree, report map[string]any, n int) []map[string]any {
	var out []map[string]any
	for _, f := range objects(report["findings"]) {
		if len(out) == n {
			break
		}
		sym := asObject(f["symbol"])
		path, _ := field(asObject(f["position"]), "path").(string)
		name, _ := field(sym, "name").(string)
		if f["language"] != "go" || f["fixability"] != fixabilityDeletable || f["test_only"] == true ||
			!slices.Contains([]any{"function", "variable", "constant"}, field(sym, "kind")) ||
			name == "" || name == "_" || name == "init" || name == "main" || strings.Contains(name, ".") {
			continue
		}
		if _, ok := declaresPlainly(filepath.Join(tree.root, tree.target, filepath.FromSlash(path)), name); ok {
			out = append(out, f)
		}
	}
	return out
}

// declaresPlainly reports the package name of a Go file every configuration
// builds that declares name at package level as a non-generic function, a
// variable or a constant.
func declaresPlainly(file, name string) (string, bool) {
	if _, ok := packageOf(file); !ok {
		return "", false
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return "", false
	}
	if slices.ContainsFunc(parsed.Decls, func(decl ast.Decl) bool { return declaresName(decl, name) }) {
		return parsed.Name.Name, true
	}
	return "", false
}

// declaresName reports whether decl declares name as a non-generic function,
// a variable or a constant.
func declaresName(decl ast.Decl, name string) bool {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		return d.Recv == nil && d.Name.Name == name && d.Type.TypeParams == nil
	case *ast.GenDecl:
		return slices.ContainsFunc(d.Specs, func(spec ast.Spec) bool {
			v, ok := spec.(*ast.ValueSpec)
			return ok && slices.ContainsFunc(v.Names, func(id *ast.Ident) bool { return id.Name == name })
		})
	}
	return false
}

// addFile writes a file into a copied tree, and stages it where the target is
// a repository, whose census reads git's index.
func addFile(ctx context.Context, tree *targetTree, path, content string) error {
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return err
	}
	if tree.kind != kindRepo {
		return nil
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", tree.root, "add", "--", path).CombinedOutput(); err != nil { //nolint:gosec // G204: git with a path of this check's own scratch copy
		return fmt.Errorf("git add %s: %w: %s", path, err, out)
	}
	return nil
}

// callerCheck adds an init function referencing the finding's subject beside
// it: the subject's finding must go and no finding may rise. Where the report
// names the added file, its package is linked into no program, so the init is
// no real caller and the check does not apply.
func (m *metamorphic) callerCheck(ctx context.Context, tree *targetTree, target string, before, f map[string]any) (metamorphicResult, error) {
	copied, cleanup, err := scratchCopy(ctx, tree)
	if err != nil {
		return metamorphicResult{}, err
	}
	defer cleanup()
	sym := asObject(f["symbol"])
	name, _ := field(sym, "name").(string)
	ref := fmt.Sprint(field(sym, "ref"))
	rel, _ := field(asObject(f["position"]), "path").(string)
	file := filepath.Join(copied.root, copied.target, filepath.FromSlash(rel))
	pkg, _ := declaresPlainly(file, name)
	err = addFile(ctx, copied, filepath.Join(filepath.Dir(file), callerFile), "package "+pkg+"\n\nfunc init() { _ = "+name+" }\n")
	if err != nil {
		return metamorphicResult{}, err
	}
	after, err := m.analyze(ctx, copied, target)
	if err != nil {
		return metamorphicResult{}, err
	}
	detail := "a caller of " + ref
	if after.report == nil {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + after.failure()}, nil
	}
	if slices.ContainsFunc(objects(after.report["findings"]), func(g map[string]any) bool {
		path, _ := field(asObject(g["position"]), "path").(string)
		return filepath.Base(path) == callerFile
	}) {
		return metamorphicResult{verdict: verdictInapplicable, detail: detail + ": the added caller is itself reported"}, nil
	}
	if problems := judgeCaller(before, after.report, f); len(problems) > 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + strings.Join(problems, "; ")}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
}

// judgeCaller is every way after breaks the caller rule for subject: any
// finding of its declaration, by ref whatever its code, stays.
func judgeCaller(before, after, subject map[string]any) []string {
	ref := field(asObject(subject["symbol"]), "ref")
	problems := risen(before, after)
	for _, f := range objects(after["findings"]) {
		if field(asObject(f["symbol"]), "ref") == ref {
			problems = append(problems, "its finding stays")
		}
	}
	return problems
}

// risen names each finding of after paired with one of before at a higher
// confidence.
func risen(before, after map[string]any) []string {
	var out []string
	for _, p := range pairFindings(objects(before["findings"]), objects(after["findings"]), sharedCanon, sharedOrder) {
		for _, pair := range p.pairs {
			if confidenceRank(pair[1]["confidence"]) > confidenceRank(pair[0]["confidence"]) {
				out = append(out, fmt.Sprintf("raised %s from %v to %v", p.key, pair[0]["confidence"], pair[1]["confidence"]))
			}
		}
	}
	return out
}

// added is each finding of after that no finding of before shares a key with.
func added(before, after map[string]any) []map[string]any {
	var out []map[string]any
	for _, p := range pairFindings(objects(before["findings"]), objects(after["findings"]), sharedCanon, sharedOrder) {
		out = append(out, p.onlyAfter...)
	}
	return out
}

// goPackages is up to n directories below target holding a Go file every
// configuration builds, outside tests, testdata, vendor and node_modules.
func goPackages(target string, n int) ([]string, error) {
	var out []string
	err := filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case len(out) == n:
			return filepath.SkipAll
		case d.IsDir():
			if p != target && (slices.Contains(skippedDirs, d.Name()) || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
		case strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") && !slices.Contains(out, filepath.Dir(p)):
			if _, ok := packageOf(p); ok {
				out = append(out, filepath.Dir(p))
			}
		}
		return nil
	})
	return out, err
}

// packageOf is the package name of a Go file every configuration builds.
func packageOf(file string) (string, bool) {
	base := strings.TrimSuffix(filepath.Base(file), ".go")
	for _, word := range strings.Split(base, "_")[1:] {
		if slices.Contains(platformWords, word) {
			return "", false
		}
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.PackageClauseOnly|parser.ParseComments)
	if err != nil {
		return "", false
	}
	for _, group := range parsed.Comments {
		for _, c := range group.List {
			if strings.HasPrefix(c.Text, "//go:build") || strings.HasPrefix(c.Text, "// +build") {
				return "", false
			}
		}
	}
	return parsed.Name.Name, true
}

// breakPackage adds to a package directory a file that does not type-check,
// so the package's reading is lost.
func breakPackage(ctx context.Context, tree *targetTree, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	pkg, ok := "", false
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			if pkg, ok = packageOf(filepath.Join(dir, e.Name())); ok {
				break
			}
		}
	}
	if !ok {
		return fmt.Errorf("%s holds no Go file every configuration builds", dir)
	}
	return addFile(ctx, tree, filepath.Join(dir, unreadFile), "package "+pkg+"\n\nvar _ int = \"this package does not type-check\"\n")
}

// unreadCheck makes unreadable a package that alone calls some live
// declaration: the run must show the lost reading (a type-error skip in the
// package, a dropped module, or a refusal naming a setup failure), add no
// finding and raise none. A dropped module makes possible the exports of the
// modules it builds against, or every export where its go.mod cannot be read,
// so a possible finding of such an export is the rule.
func (m *metamorphic) unreadCheck(ctx context.Context, tree *targetTree, target string, before map[string]any, pkg string) (metamorphicResult, error) {
	copied, cleanup, err := scratchCopy(ctx, tree)
	if err != nil {
		return metamorphicResult{}, err
	}
	defer cleanup()
	rel, err := filepath.Rel(tree.root, pkg)
	if err != nil {
		return metamorphicResult{}, err
	}
	err = breakPackage(ctx, copied, filepath.Join(copied.root, rel))
	if err != nil {
		return metamorphicResult{}, err
	}
	after, err := m.analyze(ctx, copied, target)
	if err != nil {
		return metamorphicResult{}, err
	}
	detail := "package " + filepath.ToSlash(rel) + " unread"
	if after.report == nil {
		if after.refused() && strings.HasPrefix(after.class, "setup failure: ") {
			return metamorphicResult{verdict: verdictPass, detail: detail + ": " + after.class}, nil
		}
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + after.failure()}, nil
	}
	dropped := newNotes(before, after.report, "module-not-loaded")
	if !skipped(after.report, unreadFile) && len(dropped) == 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": the report shows no lost reading"}, nil
	}
	problems := risen(before, after.report)
	base := filepath.Join(copied.root, copied.target)
	for _, f := range added(before, after.report) {
		if !droppedAllows(base, dropped, f) {
			problems = append(problems, fmt.Sprintf("added %s at %v", findingKey(f), f["confidence"]))
		}
	}
	if len(problems) > 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + strings.Join(problems, "; ")}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
}

// skipped reports whether report names a type error skipped in a file named
// base.
func skipped(report map[string]any, base string) bool {
	return slices.ContainsFunc(objects(report["type_error_skips"]), func(e map[string]any) bool {
		p, _ := e["path"].(string)
		return filepath.Base(filepath.FromSlash(p)) == base
	})
}

// newNotes is each note of kind after holds and before does not, by path.
func newNotes(before, after map[string]any, kind string) []string {
	had := map[any]bool{}
	for _, n := range objects(before["notes"]) {
		if n["kind"] == kind {
			had[n["path"]] = true
		}
	}
	var out []string
	for _, n := range objects(after["notes"]) {
		if n["kind"] == kind && !had[n["path"]] {
			out = append(out, fmt.Sprint(n["path"]))
		}
	}
	return out
}

// goConsumers is each Go consumer directory a corpus fixture's scope.json
// declares, by its path in the tree.
func goConsumers(tree *targetTree) ([]string, error) {
	if tree.kind != setCorpus {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(tree.root, "scope.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var scope struct {
		Consumers []struct {
			Path string `json:"path"`
		} `json:"consumers"`
	}
	if err := json.Unmarshal(data, &scope); err != nil {
		return nil, err
	}
	var out []string
	for _, c := range scope.Consumers {
		path := c.Path
		if !filepath.IsAbs(path) {
			path = filepath.Join(tree.root, path)
		}
		if packages, err := goPackages(path, 1); err == nil && len(packages) > 0 {
			out = append(out, path)
		}
	}
	return out, nil
}

// consumerCheck makes every package of a declared consumer unreadable: the
// run must show the consumer unloaded, or refuse naming a setup failure; what
// that adds or changes must be probable (G3's class for the exposed surface
// of a consumer that did not load) and a name the consumer selects, and no
// finding may rise.
func (m *metamorphic) consumerCheck(ctx context.Context, tree *targetTree, target string, before map[string]any, consumer string) (metamorphicResult, error) {
	copied, cleanup, err := scratchCopy(ctx, tree)
	if err != nil {
		return metamorphicResult{}, err
	}
	defer cleanup()
	rel, err := filepath.Rel(tree.root, consumer)
	if err != nil {
		return metamorphicResult{}, err
	}
	exposed, err := exposedNames(consumer)
	if err != nil {
		return metamorphicResult{}, err
	}
	packages, err := goPackages(filepath.Join(copied.root, rel), -1)
	if err != nil {
		return metamorphicResult{}, err
	}
	for _, pkg := range packages {
		if breakErr := breakPackage(ctx, copied, pkg); breakErr != nil {
			return metamorphicResult{}, breakErr
		}
	}
	after, err := m.analyze(ctx, copied, target)
	if err != nil {
		return metamorphicResult{}, err
	}
	detail := "consumer " + filepath.ToSlash(rel) + " unread"
	if after.report == nil {
		if after.refused() && strings.HasPrefix(after.class, "setup failure: ") {
			return metamorphicResult{verdict: verdictPass, detail: detail + ": " + after.class}, nil
		}
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + after.failure()}, nil
	}
	if len(objects(asObject(after.report["consumers"])["unavailable"])) == 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": the report names no unavailable consumer"}, nil
	}
	if problems := judgeConsumer(before, after.report, exposed); len(problems) > 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + strings.Join(problems, "; ")}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
}

// judgeConsumer is every way after breaks the removed-consumer rule: each
// added or changed finding is exactly probable and its subject a name the
// consumer selects, and none rises.
func judgeConsumer(before, after map[string]any, exposed map[string]bool) []string {
	problems := risen(before, after)
	for _, f := range added(before, after) {
		switch {
		case f["confidence"] != confidenceProbable:
			problems = append(problems, fmt.Sprintf("added %s at %v", findingKey(f), f["confidence"]))
		case !exposed[selectedName(f)]:
			problems = append(problems, fmt.Sprintf("added %s, which the consumer does not name", findingKey(f)))
		}
	}
	for _, p := range pairFindings(objects(before["findings"]), objects(after["findings"]), sharedCanon, sharedOrder) {
		for _, pair := range p.pairs {
			if pair[0]["confidence"] != pair[1]["confidence"] && pair[1]["confidence"] != confidenceProbable {
				problems = append(problems, fmt.Sprintf("changed %s to %v", p.key, pair[1]["confidence"]))
			}
		}
	}
	return problems
}

// selectedName is the name a consumer selects to reach a finding's subject:
// the last element of the declaration its ref names.
func selectedName(f map[string]any) string {
	ref := fmt.Sprint(field(asObject(f["symbol"]), "ref"))
	ref = ref[strings.LastIndexByte(ref, '#')+1:]
	return ref[strings.LastIndexByte(ref, '.')+1:]
}
