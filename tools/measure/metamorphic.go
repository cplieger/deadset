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
	checkOrder    = "order"    // the configurations and languages reversed: the same report
	checkCaller   = "caller"   // a real caller of a reported declaration: its finding goes, none rises
	checkUnread   = "unread"   // a target package unreadable: nothing added, none rises
	checkConsumer = "consumer" // a declared consumer unreadable: what changes is probable, none rises
)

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
	out, repo, side   string
	callers, packages int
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
	targets, err := metamorphicTargets(m.out, *set, *only)
	if err != nil {
		return 1, err
	}
	var (
		mu      sync.Mutex
		results []metamorphicResult
	)
	group := errgroup.Group{}
	group.SetLimit(*jobs)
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
	if err := group.Wait(); err != nil {
		return 1, err
	}
	if printResults(results, len(targets)) > 0 {
		return 1, nil
	}
	return 0, nil
}

// printResults prints every result that did not pass and the counts, and
// returns how many failed.
func printResults(results []metamorphicResult, targets int) int {
	slices.SortFunc(results, func(a, b metamorphicResult) int {
		return strings.Compare(a.target+" "+a.check+" "+a.detail, b.target+" "+b.check+" "+b.detail)
	})
	counts := map[string]int{}
	for _, r := range results {
		counts[r.verdict]++
		if r.verdict != verdictPass {
			fmt.Printf("%s\t%s\t%s\t%s\n", r.verdict, r.check, r.target, strings.ReplaceAll(r.detail, "\n", " | "))
		}
	}
	fmt.Printf("metamorphic: %d targets, %d pass, %d fail, %d inapplicable\n", targets, counts[verdictPass], counts[verdictFail], counts[verdictInapplicable])
	return counts[verdictFail]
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
	checks := []namedCheck{{name: checkOrder, run: func() (metamorphicResult, error) { return m.orderCheck(ctx, tree, target) }}}
	for _, f := range callerCandidates(tree, report, m.callers) {
		checks = append(checks, namedCheck{name: checkCaller, run: func() (metamorphicResult, error) {
			return m.callerCheck(ctx, tree, target, report, f)
		}})
	}
	packages, err := goPackages(filepath.Join(tree.root, tree.target), m.packages)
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

// analyze runs the head side over a copied tree the way run.sh ran it, and
// returns the published report, nil where the run wrote none.
func (m *metamorphic) analyze(ctx context.Context, tree *targetTree, target string) (map[string]any, error) {
	run, err := os.MkdirTemp("", "measure-metamorphic-run-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(run)
	head := filepath.Join(m.out, m.side)
	var cmd *exec.Cmd
	report := filepath.Join(run, "out", "report.json")
	if tree.kind == setCorpus {
		options, readErr := os.ReadFile(filepath.Join(tree.root, "options"))
		if readErr != nil {
			return nil, readErr
		}
		args := []string{"analyze"}
		for opt := range strings.FieldsSeq(string(options)) {
			if strings.HasPrefix(opt, "--config=") {
				opt = "--central=" + filepath.Join(tree.root, "deadset.json")
			}
			args = append(args, opt)
		}
		args = append(args, "--languages="+target[strings.LastIndexByte(target, '/')+1:],
			"--run-dir="+filepath.Join(run, "out"), "--formats=text,sarif", "--exit-code=on")
		cmd = exec.CommandContext(ctx, filepath.Join(head, "bin", "deadset"), args...) //nolint:gosec // the head side's own host
		cmd.Dir = tree.root
		cmd.Env = append(os.Environ(), "PATH="+sidePath(head), "GOOS=linux", "GOARCH=amd64")
	} else {
		cmd = exec.CommandContext(ctx, filepath.Join(m.repo, "tools", "measure", "ci-steps.sh"), "analyze", //nolint:gosec // this repository's own script
			"--side", head, "--root", tree.root, "--target", tree.target, "--leg", "defaults", "--out", filepath.Join(run, "out"))
	}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	runErr := cmd.Run()
	data, err := os.ReadFile(report)
	if errors.Is(err, fs.ErrNotExist) {
		var exitErr *exec.ExitError
		if runErr != nil && !errors.As(runErr, &exitErr) {
			return nil, runErr
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeObject(data)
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

// orderCheck reverses the configuration's analysis.configurations and
// analysis.languages, where either names two or more, and requires the same
// report in both orders.
func (m *metamorphic) orderCheck(ctx context.Context, tree *targetTree, target string) (metamorphicResult, error) {
	copied, cleanup, err := scratchCopy(ctx, tree)
	if err != nil {
		return metamorphicResult{}, err
	}
	defer cleanup()
	path := configFile(copied)
	config, reordered, err := reversedConfig(path)
	if err != nil || len(reordered) == 0 {
		return metamorphicResult{verdict: verdictInapplicable, detail: "no configuration lists an order"}, err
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
	detail := "reversed analysis." + strings.Join(reordered, " and analysis.")
	switch {
	case before == nil && after == nil:
		return metamorphicResult{verdict: verdictPass, detail: detail + ": no report in either order"}, nil
	case before == nil || after == nil:
		return metamorphicResult{verdict: verdictFail, detail: detail + ": a report in one order only"}, nil
	case canon(normalizeReport(before)) != canon(normalizeReport(after)):
		return metamorphicResult{verdict: verdictFail, detail: detail + ": another report"}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
}

// reversedConfig is the configuration at path with its analysis.configurations
// and analysis.languages reversed where either names two or more, and the keys
// it reversed; no keys where the file is absent.
func reversedConfig(path string) (config map[string]any, reordered []string, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	config, err = decodeObject(data)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	analysis := asObject(config["analysis"])
	for _, key := range []string{"configurations", "languages"} {
		if list, ok := analysis[key].([]any); ok && len(list) >= 2 {
			slices.Reverse(list)
			reordered = append(reordered, key)
		}
	}
	return config, reordered, nil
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
			!slices.Contains([]any{"function", "var", "const"}, field(sym, "kind")) ||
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
	if after == nil {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": no report"}, nil
	}
	if slices.ContainsFunc(objects(after["findings"]), func(g map[string]any) bool {
		path, _ := field(asObject(g["position"]), "path").(string)
		return filepath.Base(path) == callerFile
	}) {
		return metamorphicResult{verdict: verdictInapplicable, detail: detail + ": the added caller is itself reported"}, nil
	}
	if problems := judgeCaller(before, after, f); len(problems) > 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + strings.Join(problems, "; ")}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
}

// judgeCaller is every way after breaks the caller rule for subject.
func judgeCaller(before, after, subject map[string]any) []string {
	ref := field(asObject(subject["symbol"]), "ref")
	problems := risen(before, after)
	for _, f := range objects(after["findings"]) {
		if field(asObject(f["symbol"]), "ref") == ref && f["code"] == subject["code"] {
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

// unreadCheck makes one target package unreadable: no finding may be added
// and none may rise.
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
	if after == nil {
		return metamorphicResult{verdict: verdictPass, detail: detail + ": no report"}, nil
	}
	problems := risen(before, after)
	for _, f := range added(before, after) {
		problems = append(problems, "added "+findingKey(f))
	}
	if len(problems) > 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + strings.Join(problems, "; ")}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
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

// consumerCheck makes every package of a declared consumer unreadable: what
// that adds or changes must be probable (G3's class for the exposed surface
// of a consumer that did not load), and no finding may rise.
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
	if after == nil {
		return metamorphicResult{verdict: verdictPass, detail: detail + ": no report"}, nil
	}
	if problems := judgeConsumer(before, after); len(problems) > 0 {
		return metamorphicResult{verdict: verdictFail, detail: detail + ": " + strings.Join(problems, "; ")}, nil
	}
	return metamorphicResult{verdict: verdictPass, detail: detail}, nil
}

// judgeConsumer is every way after breaks the removed-consumer rule.
func judgeConsumer(before, after map[string]any) []string {
	problems := risen(before, after)
	for _, f := range added(before, after) {
		if f["confidence"] != confidenceProbable {
			problems = append(problems, fmt.Sprintf("added %s at %v", findingKey(f), f["confidence"]))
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
