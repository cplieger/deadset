package golang_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/config"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/run"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
	"golang.org/x/tools/txtar"
)

// repositoryDocument is the repository configuration's name at a target root.
const repositoryDocument = "deadset.json"

// hostOS and hostArch are the host every run of this package's tests derives
// for, in the host it starts, whatever the runner: [runTests] sets them as
// GOOS and GOARCH, so a derived matrix and the expectations naming it are the
// same on every runner.
const (
	hostOS   = "linux"
	hostArch = "amd64"
)

// fixtureBase is the directory the host and the shared fixture modules are
// written under, which outlives every test.
var fixtureBase string

// host is the deadset command [runTests] built before any test ran.
var host struct {
	path string
	out  []byte
	err  error
}

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

// runTests is TestMain's body, written so that the removal of the fixture
// directory runs before the exit. It builds the host for the host platform,
// then pins GOOS and GOARCH for the runs it starts.
func runTests(m *testing.M) int {
	base, err := sandbox.MkdirTemp("", "deadset-golang")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create the fixture directory: %v\n", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(base) }()
	fixtureBase = base
	host.path = filepath.Join(base, "bin", "deadset")
	build := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-tags=deadset_names", "-o", host.path, "../../../cmd/deadset")
	build.Env = append(build.Environ(), "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
	host.out, host.err = build.CombinedOutput()
	for name, value := range map[string]string{"GOOS": hostOS, "GOARCH": hostArch} {
		if err := os.Setenv(name, value); err != nil {
			fmt.Fprintf(os.Stderr, "pin the host: %v\n", err)
			return 1
		}
	}
	if err := testsupport.WaitOnTheToolchain(); err != nil {
		fmt.Fprintf(os.Stderr, "set the test parallelism: %v\n", err)
		return 1
	}
	return m.Run()
}

// failureSink is what a fixture helper needs of the test that calls it. Both
// *testing.T and *rapid.T satisfy it.
type failureSink interface {
	Helper()
	Fatalf(format string, args ...any)
}

// invoked is what one invocation of the host wrote and the code it exited
// with.
type invoked struct {
	stdout, stderr string
	code           int
}

// invokedIn runs one invocation of the host as a process from dir.
func invokedIn(t *testing.T, dir string, args ...string) invoked {
	t.Helper()
	return processIn(t, dir, nil, args...)
}

// processIn runs one invocation of the host as a process from dir, with env
// added to the environment the test's own children take.
func processIn(t failureSink, dir string, env []string, args ...string) invoked {
	t.Helper()
	got, err := runHost(context.Background(), dir, env, args...)
	if err != nil {
		t.Fatalf("Setup: run %q from %s: %v", args, dir, err)
	}
	return got
}

// runHost is one invocation of the host from dir.
func runHost(ctx context.Context, dir string, env []string, args ...string) (invoked, error) {
	if host.err != nil || host.path == "" {
		return invoked{}, fmt.Errorf("build the host: %w\n%s", host.err, host.out)
	}
	cmd := exec.CommandContext(ctx, host.path, args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if _, exited := errors.AsType[*exec.ExitError](err); !exited {
			return invoked{}, err
		}
	}
	return invoked{stdout: stdout.String(), stderr: stderr.String(), code: cmd.ProcessState.ExitCode()}, nil
}

// analyzeArgs is the invocation every analysis of these tests starts with:
// the Go of the target the host runs from, the report on standard output.
var analyzeArgs = []string{"analyze", "--target=.", "--languages=go", "--formats=json"}

// analyzed is one run of the analyze verb over dir: the report it wrote, kept
// in a file outside the target, what it wrote on standard error and its code.
type analyzed struct {
	reportPath string
	stderr     string
	code       int
}

// runAnalyze analyzes the Go of dir from dir with the flags given and keeps
// the report it wrote on standard output.
func runAnalyze(t *testing.T, dir string, args ...string) analyzed {
	t.Helper()

	got := invokedIn(t, dir, append(slices.Clone(analyzeArgs), args...)...)
	reportPath := filepath.Join(sandbox.Dir(t), "report.json")
	keepReport(t, reportPath, got)
	return analyzed{reportPath: reportPath, stderr: got.stderr, code: got.code}
}

// reportFlags are the flags that have the host write the Go of the target's
// report on standard output as JSON.
var reportFlags = []string{"--languages=go", "--formats=json"}

// keepReport writes the report one invocation wrote on standard output to
// path, and writes nothing where the invocation wrote no report.
func keepReport(t failureSink, path string, got invoked) {
	t.Helper()

	if got.stdout == "" {
		return
	}
	if err := sandbox.WriteFile(path, []byte(got.stdout), 0o600); err != nil {
		t.Fatalf("Setup: keep the report: %v", err)
	}
}

// envelopeAt reads the report one run wrote, refusing a member the report
// package does not declare.
func envelopeAt(t *testing.T, path string) *report.Report {
	t.Helper()

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the report %s: %v", path, err)
	}
	return mustDecode(t, "the report "+path, body)
}

// mustDecode is the report document data holds.
func mustDecode(t failureSink, what string, data []byte) *report.Report {
	t.Helper()

	read, err := report.Decode(data)
	if err != nil {
		t.Fatalf("decode %s: %v", what, err)
	}
	return read
}

// reportOfDir is the report of one analysis of dir with the flags given,
// which must end in a verdict.
func reportOfDir(t failureSink, dir string, args ...string) *report.Report {
	t.Helper()

	envelope, err := reportIn(context.Background(), dir, args...)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return envelope
}

// reportIn is [reportOfDir] answering its failure.
func reportIn(ctx context.Context, dir string, args ...string) (*report.Report, error) {
	got, err := runHost(ctx, dir, nil, append(slices.Clone(analyzeArgs), args...)...)
	if err != nil {
		return nil, err
	}
	if got.code != vocab.ExitClean && got.code != vocab.ExitFindings {
		return nil, fmt.Errorf("analyze %s = %d, want a verdict\nstderr: %s", dir, got.code, got.stderr)
	}
	return report.Decode([]byte(got.stdout))
}

// findingsAbout maps the subject of every finding of a run at every
// confidence to the finding.
func findingsAbout(t *testing.T, dir string) map[string]*report.Finding {
	t.Helper()

	about := make(map[string]*report.Finding)
	for _, found := range reportOfDir(t, dir, "--min-confidence=possible").Findings {
		about[found.Symbol.Ref] = &found
	}
	return about
}

// wantNoFinding fails for every one of refs a run reports a finding about at
// any confidence.
func wantNoFinding(t *testing.T, about map[string]*report.Finding, why string, refs ...string) {
	t.Helper()

	for _, ref := range refs {
		if found := about[ref]; found != nil {
			t.Errorf("%s is %s %s (%s), want no finding: %s", ref, found.Code, found.Confidence, found.Message, why)
		}
	}
}

// wantFinding fails unless a run reports a finding about ref under code at
// confidence.
func wantFinding(t *testing.T, about map[string]*report.Finding, ref string, code vocab.Code, confidence vocab.Class) {
	t.Helper()

	found := about[ref]
	switch {
	case found == nil:
		t.Errorf("the run has no finding about %s, want %s %s", ref, code, confidence)
	case found.Code != code || found.Confidence != confidence:
		t.Errorf("%s is %s %s, want %s %s", ref, found.Code, found.Confidence, code, confidence)
	}
}

// writeModule writes one fixture module into a directory of the test's and
// returns the directory.
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := sandbox.Dir(t)
	if err := writeFiles(dir, files); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return dir
}

// writeFiles writes every file of files under dir.
func writeFiles(dir string, files map[string]string) error {
	for _, base := range slices.Sorted(maps.Keys(files)) {
		file := filepath.Join(dir, base)
		if err := sandbox.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Dir(file), err)
		}
		if err := sandbox.WriteFile(file, []byte(files[base]), 0o600); err != nil {
			return fmt.Errorf("write %s: %w", file, err)
		}
	}
	return nil
}

// writeDocument writes one document into dir.
func writeDocument(t *testing.T, dir, base, body string) {
	t.Helper()

	file := filepath.Join(dir, base)
	if err := sandbox.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatalf("Setup: write %s: %v", file, err)
	}
}

// archiveModule writes one txtar archive of testdata, named by its path
// there, into a module directory of its own.
func archiveModule(t *testing.T, archive string) string {
	t.Helper()
	return writeModule(t, archiveFiles(t, archive))
}

// archiveFiles is the content of every file of one txtar archive of testdata,
// by its name there.
func archiveFiles(t *testing.T, archive string) map[string]string {
	t.Helper()

	parsed, err := txtar.ParseFile(filepath.Join("testdata", archive))
	if err != nil {
		t.Fatalf("Setup: parse testdata/%s: %v", archive, err)
	}
	files := make(map[string]string, len(parsed.Files))
	for _, f := range parsed.Files {
		files[f.Name] = string(f.Data)
	}
	return files
}

// fixtures holds one entry per distinct archive, keyed by its contents, so a
// module several tests declare is written once and analyzed once.
var fixtures sync.Map

// fixture is one archive as the cache holds it.
type fixture struct {
	files map[string]string

	once     sync.Once
	dir      string
	envelope *report.Report
	err      error
}

// archiveKey names one archive by its contents: every path and every body,
// in path order.
func archiveKey(files map[string]string) string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%d:%s%d:%s", len(name), name, len(files[name]), files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// cachedEnvelope is the report of one analysis of the archive's module with
// the flags given, computed once per archive and flags. Each caller gets its
// own copy.
func cachedEnvelope(ctx context.Context, sink failureSink, files map[string]string, args ...string) *report.Report {
	sink.Helper()

	key := archiveKey(files) + strings.Join(args, " ")
	held, _ := fixtures.LoadOrStore(key, &fixture{files: files})
	f := held.(*fixture)
	f.once.Do(func() {
		f.dir, f.err = sandbox.MkdirTemp(fixtureBase, "module")
		if f.err == nil {
			f.err = writeFiles(f.dir, f.files)
		}
		if f.err == nil {
			f.envelope, f.err = reportIn(ctx, f.dir, args...)
		}
	})
	if f.err != nil {
		sink.Fatalf("the report of the fixture module: %v", f.err)
	}
	return testsupport.Detached(sink, f.envelope)
}

// contractExitCodes is the exit codes the Contract publishes, keyed by name.
func contractExitCodes(t *testing.T) map[string]int {
	t.Helper()

	body, err := contract.FS.ReadFile("contract/exit-codes.json")
	if err != nil {
		t.Fatalf("Setup: read contract/exit-codes.json: %v", err)
	}
	var document struct {
		ExitCodes []struct {
			Name string `json:"name"`
			Code int    `json:"code"`
		} `json:"exit_codes"`
	}
	if err := json.Unmarshal(body, &document); err != nil {
		t.Fatalf("Setup: decode contract/exit-codes.json: %v", err)
	}
	codes := make(map[string]int, len(document.ExitCodes))
	for _, entry := range document.ExitCodes {
		codes[entry.Name] = entry.Code
	}
	return codes
}

// commandBinary is the host [runTests] built before any test ran.
func commandBinary(t *testing.T) string {
	t.Helper()
	if host.err != nil || host.path == "" {
		t.Fatalf("Setup: build the host: %v\n%s", host.err, host.out)
	}
	return host.path
}

// wantOneClassLine fails unless stderr holds exactly one failure class line
// and it opens with prefix.
func wantOneClassLine(t *testing.T, what, stderr, prefix string) {
	t.Helper()
	var held []string
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, vocab.SetupFailurePrefix) || strings.HasPrefix(line, vocab.RunFailurePrefix) {
			held = append(held, line)
		}
	}
	if len(held) != 1 || !strings.HasPrefix(held[0], prefix) {
		t.Errorf("%s printed the class lines %q, want exactly one opening %q\nstderr:\n%s", what, held, prefix, stderr)
	}
}

// positionKey is a finding's position as one string.
func positionKey(at *report.Position) string {
	return at.Path + ":" + strconv.Itoa(at.Line) + ":" + strconv.Itoa(at.Column)
}

// loadedOf is the Go front end's load stage over dir, under its repository
// configuration, as the host hands it over.
func loadedOf(t *testing.T, dir string) *run.Loaded {
	t.Helper()

	loaded, err := run.Load(t.Context(), requestOf(t, dir))
	if err != nil {
		t.Fatalf("load %s: %v", dir, err)
	}
	return loaded
}

// requestOf is the run the Go front end is asked for over dir, under its
// repository configuration and the scope of dir alone.
func requestOf(t *testing.T, dir string) *run.Request {
	t.Helper()

	label := filepath.Join(dir, repositoryDocument)
	data, err := os.ReadFile(label)
	if err != nil {
		t.Fatalf("Setup: read %s: %v", label, err)
	}
	resolved, err := config.Resolve(&config.Inputs{Repository: config.Document{Path: label, Data: data}})
	if err != nil {
		t.Fatalf("Setup: resolve %s: %v", label, err)
	}
	doc, err := scope.ForDir(dir)
	if err != nil {
		t.Fatalf("Setup: the scope of %s: %v", dir, err)
	}
	return &run.Request{Config: resolved.Config, Scope: doc, RunDir: dir}
}

// exportedFindings is the symbol of every DS1001 finding of a report.
func exportedFindings(envelope *report.Report) []string {
	var exported []string
	for i := range envelope.Findings {
		if envelope.Findings[i].Code == "DS1001" {
			exported = append(exported, envelope.Findings[i].Symbol.Ref)
		}
	}
	return exported
}
