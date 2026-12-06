package corpus

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// casesDir is where the command-line vectors live in the spec module's vectors,
// and reportAbsent the outcome of a case that may write no report.
const (
	casesDir     = "vectors/cli"
	reportAbsent = "absent"
)

// Case is one command-line vector: an invocation of a product over a small tree
// and the outcome it must have.
type Case struct {
	ArgvByProduct map[string][]string `json:"argv_by_product"`
	Rename        map[string]string   `json:"rename"`
	Env           map[string]string   `json:"env"`
	Description   string              `json:"description"`
	Pending       string              `json:"pending"`
	Interrupt     string              `json:"interrupt"`
	ReportFile    string              `json:"report_file"`
	Products      []string            `json:"products"`
	Argv          []string            `json:"argv"`
	Stubs         []string            `json:"stubs"`
	Expect        CaseOutcome         `json:"expect"`
}

// CaseOutcome is what a case's run must end with; a member it omits is not
// compared.
type CaseOutcome struct {
	FilesContain   map[string][]string `json:"files_contain"`
	StdoutJSON     json.RawMessage     `json:"stdout_json"`
	Report         string              `json:"report"`
	StdoutContains []string            `json:"stdout_contains"`
	StderrContains []string            `json:"stderr_contains"`
	FindingPaths   []string            `json:"finding_paths"`
	FindingSymbols []string            `json:"finding_symbols"`
	Exit           int                 `json:"exit"`
	Repeat         int                 `json:"repeat"`
}

// CaseResult is one case's result for one product: pass, fail or pending, and
// what differed.
type CaseResult struct {
	Case    string
	Result  string
	Message string
}

// RunCases runs every command-line vector of the vectors tree that names the
// product through the product's command line, each in a fresh copy of its tree. A
// case listing stubs needs the go command, which builds the stub program once.
func RunCases(ctx context.Context, vectors fs.FS, product string, analyzer Analyzer) ([]CaseResult, error) {
	entries, err := fs.ReadDir(vectors, casesDir)
	if err != nil {
		return nil, err
	}
	stubs := &stubBuild{}
	defer stubs.remove()
	var results []CaseResult
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		c, err := readCase(vectors, entry.Name())
		if err != nil {
			return nil, err
		}
		if !slices.Contains(c.Products, product) {
			continue
		}
		if reason := unrunnable(c, &analyzer, runtime.GOOS); reason != "" {
			results = append(results, CaseResult{Case: entry.Name(), Result: Unsupported, Message: reason})
			continue
		}
		message, err := runCase(ctx, vectors, entry.Name(), c, product, analyzer, stubs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		result := CaseResult{Case: entry.Name(), Result: Pass, Message: message}
		switch {
		case c.Pending != "":
			result.Result = Pending
		case message != "":
			result.Result = Fail
		}
		results = append(results, result)
	}
	return results, nil
}

// unrunnable is why a host of operating system goos cannot run case c through
// analyzer, or "": Windows delivers no interrupt to another process
// (os.Process.Signal), so only a product answered in process takes one there.
func unrunnable(c *Case, analyzer *Analyzer, goos string) string {
	if goos == "windows" && c.Interrupt != "" && analyzer.InProcess == nil {
		return goos + " delivers no interrupt to another process"
	}
	return ""
}

// readCase decodes one case's case.json strictly.
func readCase(vectors fs.FS, name string) (*Case, error) {
	data, err := fs.ReadFile(vectors, path.Join(casesDir, name, "case.json"))
	if err != nil {
		return nil, err
	}
	var c Case
	if err := DecodeStrict(data, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &c, nil
}

// runCase runs one case as many times as it repeats and returns the first way a
// run departs from the outcome, or "".
func runCase(ctx context.Context, vectors fs.FS, name string, c *Case, product string, analyzer Analyzer, stubs *stubBuild) (string, error) {
	argv := c.Argv
	if own, ok := c.ArgvByProduct[product]; ok {
		argv = own
	}
	for range max(c.Expect.Repeat, 1) {
		message, err := runOnce(ctx, vectors, name, c, argv, analyzer, stubs)
		if err != nil || message != "" {
			return message, err
		}
	}
	return "", nil
}

func runOnce(ctx context.Context, vectors fs.FS, name string, c *Case, argv []string, analyzer Analyzer, stubs *stubBuild) (string, error) {
	dir, err := os.MkdirTemp("", "deadset-case-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	target, out := filepath.Join(dir, "target"), filepath.Join(dir, "out")
	if mkErr := os.MkdirAll(out, 0o750); mkErr != nil {
		return "", mkErr
	}
	program := ""
	if len(c.Stubs) > 0 {
		if program, err = stubs.program(ctx); err != nil {
			return "", err
		}
	}
	if copyErr := copyTree(vectors, path.Join(casesDir, name, "tree"), target, c, program); copyErr != nil {
		return "", copyErr
	}
	replace := strings.NewReplacer("@TARGET@", target, "@OUT@", out)
	args := make([]string, len(argv))
	report := replace.Replace(c.ReportFile)
	for i, arg := range argv {
		args[i] = replace.Replace(arg)
		if file, ok := strings.CutPrefix(args[i], "--report="); ok {
			report = file
		}
	}
	analyzer.Env = slices.Clone(analyzer.Env)
	for _, name := range slices.Sorted(maps.Keys(c.Env)) {
		analyzer.Env = append(analyzer.Env, name+"="+replace.Replace(c.Env[name]))
	}
	stdout, stderr, code, err := invoke(ctx, analyzer, target, replace.Replace(c.Interrupt), args...)
	if err != nil {
		return "", err
	}
	held := outcomeDifference(&c.Expect, code, string(stdout), stderr, report)
	if c.Expect.StdoutJSON != nil {
		held = append(held, documentDifference(stdout, c.Expect.StdoutJSON, replace)...)
	}
	for _, name := range slices.Sorted(maps.Keys(c.Expect.FilesContain)) {
		held = append(held, contentDifference(replace.Replace(name), c.Expect.FilesContain[name])...)
	}
	return strings.Join(held, "; "), nil
}

// copyTree copies a case's tree to dir, naming each file its rename gives it and
// writing @TARGET@ in its text as dir in forward slashes. Every operating system's
// paths accept forward slashes, and a backslash would open an escape in a JSON
// file. Each of the case's stubs is a stub document, written as <path>.stub.json
// beside a copy of the stub program at path (path.exe on Windows).
func copyTree(vectors fs.FS, root, dir string, c *Case, program string) error {
	replace := strings.NewReplacer("@TARGET@", filepath.ToSlash(dir))
	return fs.WalkDir(vectors, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(vectors, p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, root+"/")
		if renamed, ok := c.Rename[rel]; ok {
			rel = renamed
		}
		file := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return err
		}
		text := []byte(replace.Replace(string(data)))
		if !slices.Contains(c.Stubs, rel) {
			return os.WriteFile(file, text, 0o600)
		}
		if err := checkStub(text); err != nil {
			return fmt.Errorf("stub %s: %w", rel, err)
		}
		if err := os.WriteFile(file+stubDocumentSuffix, text, 0o600); err != nil {
			return err
		}
		return copyProgram(program, file+executableSuffix)
	})
}

// outcomeDifference is every way one run departs from the outcome.
func outcomeDifference(want *CaseOutcome, code int, stdout, stderr, report string) []string {
	var held []string
	if code != want.Exit {
		held = append(held, fmt.Sprintf("exit %d, want %d (stderr %q)", code, want.Exit, strings.TrimSpace(stderr)))
	}
	if n := classLines(stderr); code == vocab.ExitFailure && n != 1 {
		held = append(held, fmt.Sprintf("exit %d with %d class lines, want exactly one (stderr %q)", code, n, strings.TrimSpace(stderr)))
	}
	for _, text := range want.StderrContains {
		if !strings.Contains(stderr, text) {
			held = append(held, fmt.Sprintf("stderr %q holds no %q", strings.TrimSpace(stderr), text))
		}
	}
	for _, text := range want.StdoutContains {
		if !strings.Contains(stdout, text) {
			held = append(held, fmt.Sprintf("stdout %q holds no %q", strings.TrimSpace(stdout), text))
		}
	}
	if report != "" {
		held = append(held, reportDifference(want, report)...)
	}
	return held
}

// documentDifference is how standard output departs from the one JSON document
// a case expects, compared as decoded values once @TARGET@ and @OUT@ are
// replaced in the expected document's strings.
func documentDifference(stdout, expected []byte, replace *strings.Replacer) []string {
	var want any
	if err := json.Unmarshal(expected, &want); err != nil {
		return []string{fmt.Sprintf("the expected standard output: %v", err)}
	}
	want = replaced(want, replace)
	var got any
	if err := DecodeStrict(stdout, &got); err != nil {
		return []string{fmt.Sprintf("stdout %q is not one JSON document: %v", strings.TrimSpace(string(stdout)), err)}
	}
	if !reflect.DeepEqual(got, want) {
		return []string{fmt.Sprintf("stdout %s, want %s", compact(got), compact(want))}
	}
	return nil
}

// replaced is v with every string in it, a member name included, replaced.
func replaced(v any, replace *strings.Replacer) any {
	switch v := v.(type) {
	case string:
		return replace.Replace(v)
	case []any:
		for i := range v {
			v[i] = replaced(v[i], replace)
		}
	case map[string]any:
		out := make(map[string]any, len(v))
		for name, member := range v {
			out[replace.Replace(name)] = replaced(member, replace)
		}
		return out
	}
	return v
}

func compact(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// contentDifference is every string a file the run writes must hold and does
// not, or the file's absence.
func contentDifference(file string, texts []string) []string {
	data, err := os.ReadFile(file)
	if err != nil {
		return []string{fmt.Sprintf("no %s: %v", filepath.Base(file), err)}
	}
	var held []string
	for _, text := range texts {
		if !strings.Contains(string(data), text) {
			held = append(held, fmt.Sprintf("%s holds no %q", filepath.Base(file), text))
		}
	}
	return held
}

// reportDifference holds the report file the invocation names to the outcome:
// present and a report schema instance or absent, and its findings' paths and
// symbol names in order.
func reportDifference(want *CaseOutcome, report string) []string {
	data, err := os.ReadFile(report)
	switch {
	case want.Report == reportAbsent && err == nil:
		return []string{"a report was written, want none"}
	case want.Report == reportAbsent:
		return nil
	case err != nil:
		return []string{fmt.Sprintf("no report: %v", err)}
	}
	var held []string
	if err := ValidateReport(data); want.Report == "valid" && err != nil {
		held = append(held, fmt.Sprintf("the report does not meet the report schema: %v", err))
	}
	var findings struct {
		Findings []struct {
			Position struct {
				Path string `json:"path"`
			} `json:"position"`
			Symbol struct {
				Name string `json:"name"`
			} `json:"symbol"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(data, &findings); err != nil {
		return append(held, fmt.Sprintf("the report: %v", err))
	}
	paths, symbols := []string{}, []string{}
	for _, found := range findings.Findings {
		paths = append(paths, found.Position.Path)
		symbols = append(symbols, found.Symbol.Name)
	}
	if want.FindingPaths != nil && !slices.Equal(paths, want.FindingPaths) {
		held = append(held, fmt.Sprintf("finding paths %q, want %q", paths, want.FindingPaths))
	}
	if want.FindingSymbols != nil && !slices.Equal(symbols, want.FindingSymbols) {
		held = append(held, fmt.Sprintf("finding symbols %q, want %q", symbols, want.FindingSymbols))
	}
	return held
}
