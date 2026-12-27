package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
)

// The forms a side is invoked in: a run directory holding the report, or the
// report on stdout.
const (
	formRunDir = "run-dir"
	formStdout = "stdout"
)

// exitRefused is the exit code of a run that cannot answer, for a setup or
// run failure class it names.
const exitRefused = 3

// analysis is one run of a side over a copied tree: the report and its bytes,
// nil where the run wrote none, its exit code (-1 where a signal ended it),
// and the failure class its diagnostics name, empty where they name none.
type analysis struct {
	report map[string]any
	class  string
	raw    []byte
	exit   int
}

// refused reports whether the run wrote no report and ended with the exit
// code and the class of a run that cannot answer: a stop the user sees,
// never a silent answer.
func (a *analysis) refused() bool {
	return a.report == nil && a.exit == exitRefused && a.class != ""
}

func (a *analysis) failure() string {
	class := a.class
	if class == "" {
		class = "no failure class"
	}
	return fmt.Sprintf("no report, exit %d, %s", a.exit, class)
}

var classLine = regexp.MustCompile(`(?m)^(?:setup|run) failure: [a-z0-9-]+`)

// generatedAt is the report member that names when the run happened, the one
// part of the bytes two runs of one tree differ in.
var generatedAt = regexp.MustCompile(`"generated_at":\s*"[^"]*"`)

// sameBytes reports whether two reports are the same bytes, their run times
// aside: an order check compares what a reader of the file sees, member order
// included.
func sameBytes(a, b []byte) bool {
	return bytes.Equal(generatedAt.ReplaceAll(a, nil), generatedAt.ReplaceAll(b, nil))
}

// sideForm is the form side runs in, as run.sh invokes it: the trio a run
// directory, the head stdout, and prev the form its pair manifest records.
func sideForm(repo, side string) (string, error) {
	switch side {
	case trioSide:
		return formRunDir, nil
	case headSide:
		return formStdout, nil
	}
	manifests, err := filepath.Glob(filepath.Join(repo, "tools", "measure", "pairs", "*.json"))
	if err != nil || len(manifests) != 1 {
		return "", fmt.Errorf("want one pair manifest in tools/measure/pairs, found %d: %w", len(manifests), err)
	}
	data, err := os.ReadFile(manifests[0])
	if err != nil {
		return "", err
	}
	var manifest struct {
		Invocation string `json:"invocation"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("%s: %w", manifests[0], err)
	}
	if manifest.Invocation != formRunDir && manifest.Invocation != formStdout {
		return "", fmt.Errorf("%s: invocation %q is no form", manifests[0], manifest.Invocation)
	}
	return manifest.Invocation, nil
}

// analyze runs the side over a copied tree the way run.sh ran it, in the
// side's form, under the sandbox of a scratch directory of its own.
func (m *metamorphic) analyze(ctx context.Context, tree *targetTree, target string) (*analysis, error) {
	run, err := os.MkdirTemp("", "measure-metamorphic-run-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(run)
	env, err := sandbox(ctx, run)
	if err != nil {
		return nil, err
	}
	side := filepath.Join(m.out, m.side)
	out := filepath.Join(run, "out")
	var stdout, stderr bytes.Buffer
	var cmd *exec.Cmd
	reportPath := filepath.Join(out, "report.json")
	if tree.kind == setCorpus {
		args, argErr := corpusArgs(tree, target, m.form, out)
		if argErr != nil {
			return nil, argErr
		}
		cmd = exec.CommandContext(ctx, filepath.Join(side, "bin", "deadset"), args...) //nolint:gosec // the side's own host
		cmd.Dir = tree.root
		cmd.Env = append(slices.Clone(env), "PATH="+sidePath(side), "GOOS=linux", "GOARCH=amd64")
		if m.form == formStdout {
			reportPath = ""
		}
	} else {
		cmd = exec.CommandContext(ctx, filepath.Join(m.repo, "tools", "measure", "ci-steps.sh"), "analyze", //nolint:gosec // this repository's own script
			"--side", side, "--form", m.form, "--root", tree.root, "--target", tree.target, "--leg", "defaults", "--out", out)
		// A repository's own install fetches its modules and packages,
		// which the scratch caches start without.
		cmd.Env = slices.DeleteFunc(env, func(v string) bool { return v == "GOPROXY=off" })
	}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	a := &analysis{exit: 0}
	if runErr := cmd.Run(); runErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(runErr, &exitErr) {
			return nil, runErr
		}
		a.exit = exitErr.ExitCode()
	}
	if tree.kind != setCorpus {
		a.exit = recordedExit(filepath.Join(out, "exit"), a.exit)
	}
	a.class = classLine.FindString(stderr.String() + stdout.String())
	if err := a.read(reportPath, stdout.Bytes()); err != nil {
		return nil, err
	}
	return a, nil
}

// read takes the run's report from the file at reportPath, or from stdout
// where reportPath is empty; a run that wrote none leaves a.report nil.
func (a *analysis) read(reportPath string, stdout []byte) error {
	a.raw = stdout
	if reportPath != "" {
		data, err := os.ReadFile(reportPath)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		a.raw = data
	}
	if len(a.raw) == 0 {
		a.raw = nil
		return nil
	}
	var err error
	if a.report, err = decodeObject(a.raw); err != nil {
		return fmt.Errorf("the side's report: %w", err)
	}
	return nil
}

// recordedExit is the analyze step's exit code ci-steps.sh wrote at file, or
// fallback where it wrote none.
func recordedExit(file string, fallback int) int {
	data, err := os.ReadFile(file)
	if err != nil {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return fallback
	}
	return n
}

// corpusArgs is the command line a corpus fixture's run takes in form, its
// central file and scope read from the copied tree.
func corpusArgs(tree *targetTree, target, form, out string) ([]string, error) {
	options, err := os.ReadFile(filepath.Join(tree.root, "options"))
	if err != nil {
		return nil, err
	}
	args := []string{"analyze"}
	for opt := range strings.FieldsSeq(string(options)) {
		if strings.HasPrefix(opt, "--config=") {
			opt = "--central=" + filepath.Join(tree.root, "deadset.json")
		}
		args = append(args, opt)
	}
	args = append(args, "--languages="+target[strings.LastIndexByte(target, '/')+1:], "--exit-code=on")
	if form == formStdout {
		return append(args, "--formats=json"), nil
	}
	return append(args, "--run-dir="+out, "--formats=text,sarif"), nil
}

// soleCallers is up to n package directories below target each of which is,
// in the source, the only package naming some exported declaration of
// another package of the target that report does not list: a package whose
// lost reading would leave a live declaration without its one caller.
func soleCallers(target string, report map[string]any, n int) ([]string, error) {
	declared, users, err := sourceUses(target)
	if err != nil {
		return nil, err
	}
	reported := map[string]bool{}
	for _, f := range objects(report["findings"]) {
		if ref, ok := field(asObject(f["symbol"]), "ref").(string); ok {
			reported[strings.TrimPrefix(ref, "go://")] = true
		}
	}
	var out []string
	for _, key := range slices.Sorted(maps.Keys(users)) {
		if len(out) == n {
			break
		}
		if !declared[key] || reported[key] || len(users[key]) != 1 {
			continue
		}
		for dir := range users[key] {
			if !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	return out, nil
}

// sourceUses is, for the Go files below target, every exported declaration
// as "<import path>#<name>", and for each such key the package directories
// whose files select it. A file that does not parse names nothing.
func sourceUses(target string) (declared map[string]bool, users map[string]map[string]bool, err error) {
	files, err := goSources(target)
	if err != nil {
		return nil, nil, err
	}
	declared, users = map[string]bool{}, map[string]map[string]bool{}
	for _, file := range files {
		ip, err := importPathOf(target, filepath.Dir(file))
		if err != nil {
			return nil, nil, err
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			continue
		}
		for _, name := range exportedNames(parsed) {
			declared[ip+"#"+name] = true
		}
		for key := range namedImports(parsed) {
			if users[key] == nil {
				users[key] = map[string]bool{}
			}
			users[key][filepath.Dir(file)] = true
		}
	}
	return declared, users, nil
}

// goSources is every Go file below target that every configuration builds,
// outside tests and the directories the go tool skips.
func goSources(target string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			if p != target && (slices.Contains(skippedDirs, d.Name()) || strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_")) {
				return filepath.SkipDir
			}
		case strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go"):
			if _, ok := packageOf(p); ok {
				out = append(out, p)
			}
		}
		return nil
	})
	return out, err
}

// importPathOf is the import path of the package in dir, read from the
// go.mod file of the nearest directory at or above it below target.
func importPathOf(target, dir string) (string, error) {
	mod, data, err := goModAbove(target, dir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(mod, dir)
	if err != nil {
		return "", err
	}
	return path.Join(modfile.ModulePath(data), filepath.ToSlash(rel)), nil
}

// goModAbove is the nearest directory at or above dir, below target, that
// holds a go.mod file, and that file.
func goModAbove(target, dir string) (mod string, data []byte, err error) {
	for mod = dir; ; mod = filepath.Dir(mod) {
		data, err = os.ReadFile(filepath.Join(mod, "go.mod")) //nolint:gosec // G703: a module file of the target this check copied
		if err == nil {
			return mod, data, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", nil, err
		}
		if mod == target || mod == filepath.Dir(mod) {
			return "", nil, fmt.Errorf("%s: no go.mod at or above it below the target", dir)
		}
	}
}

// droppedAllows is whether the rule of a module the run dropped, each named by
// its directory below target, makes Go finding f possible: an export of a
// module a dropped module requires, or any export where a dropped module's
// go.mod is in the tree and cannot be read. A note naming a directory with no
// go.mod allows nothing, and neither does any case the harness cannot check.
func droppedAllows(target string, dropped []string, f map[string]any) bool {
	name, _ := field(asObject(f["symbol"]), "name").(string)
	at, _ := field(asObject(f["position"]), "path").(string)
	if f["language"] != "go" || at == "" || f["confidence"] != confidencePossible || !token.IsExported(name[strings.LastIndex(name, ".")+1:]) {
		return false
	}
	_, data, err := goModAbove(target, filepath.Dir(filepath.Join(target, filepath.FromSlash(at))))
	if err != nil {
		return false
	}
	declaring := modfile.ModulePath(data)
	for _, dir := range dropped {
		gomod, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(dir), "go.mod"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		parsed, parseErr := modfile.ParseLax("go.mod", gomod, nil)
		if err != nil || parseErr != nil {
			return true
		}
		for _, r := range parsed.Require {
			if r.Mod.Path == declaring {
				return true
			}
		}
	}
	return false
}

// exportedNames is every exported package-level name of file, methods aside.
func exportedNames(file *ast.File) []string {
	var out []string
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.IsExported() {
				out = append(out, d.Name.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				out = append(out, exportedSpecNames(spec)...)
			}
		}
	}
	return out
}

func exportedSpecNames(spec ast.Spec) []string {
	var ids []*ast.Ident
	switch s := spec.(type) {
	case *ast.TypeSpec:
		ids = []*ast.Ident{s.Name}
	case *ast.ValueSpec:
		ids = s.Names
	}
	var out []string
	for _, id := range ids {
		if id.IsExported() {
			out = append(out, id.Name)
		}
	}
	return out
}

// namedImports is each name file selects from a package it imports, as
// "<import path>#<name>", the package taken by its import name, else by the
// last element of its path.
func namedImports(file *ast.File) map[string]bool {
	local := map[string]string{}
	for _, spec := range file.Imports {
		ip, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(ip)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		local[name] = ip
	}
	out := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && local[id.Name] != "" {
				out[local[id.Name]+"#"+sel.Sel.Name] = true
			}
		}
		return true
	})
	return out
}

// exposedNames is every name the Go files below dir select from a package
// they import: what a consumer keeps live in the target.
func exposedNames(dir string) (map[string]bool, error) {
	files, err := goSources(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for key := range namedImports(parsed) {
			out[key[strings.LastIndexByte(key, '#')+1:]] = true
		}
	}
	return out, nil
}
