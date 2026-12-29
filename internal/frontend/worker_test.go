package frontend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

const hostIdentity = "devel+0123456789abcdef0123456789abcdef01234567"

// TestMain runs the test binary as a fake worker when a test's launcher
// script starts it so, the os/exec test pattern.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "fake-worker" {
		os.Exit(fakeWorker(os.Args[2]))
	}
	dir, err := os.MkdirTemp("", "deadset-workers-")
	if err == nil {
		err = writeLaunchers(dir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Setup:", err)
		os.Exit(2)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// launchers is the path of the script starting this test binary as the fake
// worker in each mode, and "unstartable" one naming no interpreter. TestMain
// writes them all before any test starts a process: a script written while a
// parallel test forks can be held open in that child and fail its exec with
// "text file busy".
var launchers = map[string]string{}

func writeLaunchers(dir string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	modes := []string{
		"ok", "exit1", "after-end", "other-build", "truncated", "oversize", "unknown", "counts",
		"no-hello", "chunks", "early", "killed", "heap", "stderr", "failure", "failure-exit0", "hang", "stubborn", "env",
	}
	scripts := map[string]string{"unstartable": "#!/nonexistent/interpreter\n"}
	for _, mode := range modes {
		scripts[mode] = fmt.Sprintf("#!/bin/sh\nexec '%s' fake-worker %s\n", self, mode)
	}
	for name, script := range scripts {
		path := filepath.Join(dir, name, "deadset-ts")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
			return err
		}
		launchers[name] = path
	}
	return nil
}

// fakeWorker acts out one way a worker behaves and returns its exit code.
func fakeWorker(mode string) int {
	scope, config, err := readRequest(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "request:", err)
		return 9
	}
	if want := os.Getenv("HOME"); mode == "ok" && (string(config) != "CONFIG" || !validScope(scope) || want == "") {
		fmt.Fprintf(os.Stderr, "request: scope %d bytes, config %q\n", len(scope), config)
		return 9
	}
	if mode == "env" {
		// The launcher script's shell adds its own PWD, SHLVL and _.
		for _, kv := range os.Environ() {
			if key, _, _ := strings.Cut(kv, "="); !slices.Contains(passedEnv, key) && !slices.Contains([]string{"PWD", "OLDPWD", "SHLVL", "_"}, key) {
				fmt.Fprintln(os.Stderr, "unexpected variable", key)
				return 8
			}
		}
		fmt.Fprintln(os.Stderr, os.Getenv(nodeOptions))
		mode = "ok"
	}
	out := os.Stdout
	w := newFrameWriter(out)
	hello := func(build string) { _ = w.write(&helloRecord{Type: "hello", Build: build}) }
	switch mode {
	case "ok", "exit1", "after-end":
		hello(hostIdentity)
		sendTransfer(w, graph.Counts{Names: 1, Nodes: 1})
		if mode == "after-end" {
			_ = w.End()
		}
		if mode == "exit1" {
			return 1
		}
	case "other-build":
		hello("devel+ffffffffffffffffffffffffffffffffffffffff")
	case "truncated":
		hello(hostIdentity)
		_, _ = out.Write([]byte{0, 0, 0, 100, '{', '"'})
	case "oversize":
		hello(hostIdentity)
		_, _ = out.Write([]byte{1, 0, 0, 1})
	case "unknown":
		hello(hostIdentity)
		_ = writeFrame(out, []byte(`{"type":"cache"}`))
	case "counts":
		hello(hostIdentity)
		sendTransfer(w, graph.Counts{Names: 1, Nodes: 2})
	case "no-hello":
		_ = w.End()
	case "chunks":
		hello(hostIdentity)
		_ = w.Coverage(1, 2, nil)
	case "early":
		hello(hostIdentity)
	case "killed":
		hello(hostIdentity)
		_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
		time.Sleep(time.Minute)
	case "heap":
		hello(hostIdentity)
		_, _ = out.Write([]byte{0, 0, 0, 9, '{'})
		fmt.Fprintln(os.Stderr, "FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory")
		_ = syscall.Kill(os.Getpid(), syscall.SIGABRT)
		time.Sleep(time.Minute)
	case "stderr":
		fmt.Fprintln(os.Stderr, "boom")
		return 1
	case "failure", "failure-exit0":
		hello(hostIdentity)
		_ = w.write(&failureRecord{Type: "failure", Class: vocab.SetupNoProgram, Lines: []string{"setup failure: no-program: no program here"}})
		if mode == "failure" {
			return vocab.ExitFailure
		}
	case "hang", "stubborn":
		interrupted := make(chan os.Signal, 1)
		if mode == "stubborn" {
			signal.Ignore(os.Interrupt)
		} else {
			signal.Notify(interrupted, os.Interrupt)
		}
		hello(hostIdentity)
		select {
		case <-interrupted:
			return vocab.ExitFailure
		case <-time.After(time.Minute):
		}
	}
	return 0
}

// validScope reports whether scope is the test's scope text, small or large.
func validScope(scope []byte) bool {
	return string(scope) == "SCOPE" || len(scope) > MaxFrame && strings.Trim(string(scope), "é") == ""
}

// readRequest is the worker's side of the request: every chunk in its
// numbering, then end-request.
func readRequest(r io.Reader) (scope, config []byte, err error) {
	docs := map[string][]byte{}
	next := map[string]uint32{}
	for {
		payload, err := readFrame(r)
		if err != nil {
			return nil, nil, err
		}
		record, err := Decode(payload)
		if err != nil {
			return nil, nil, err
		}
		switch rec := record.(type) {
		case *endRequestRecord:
			return docs["scope"], docs["config"], nil
		case *requestRecord:
			if rec.Index != next[rec.Document] || rec.Index >= rec.Total {
				return nil, nil, fmt.Errorf("chunk %d of %s out of order", rec.Index, rec.Document)
			}
			next[rec.Document]++
			docs[rec.Document] = append(docs[rec.Document], rec.Text...)
		default:
			return nil, nil, fmt.Errorf("a %T in the request", record)
		}
	}
}

// sendTransfer sends one fragment of one node, closed by counts, then its
// coverage and end.
func sendTransfer(w graph.Sink, counts graph.Counts) {
	fb, _ := w.Fragment(&graph.Fragment{
		Key:            graph.FragmentKey{Language: graph.Text("ts"), Package: graph.Text("a.ts"), Reading: graph.Text("tsconfig.json")},
		Configurations: []graph.Str{graph.Text("tsconfig.json")},
		Inputs:         graph.Inputs{FrontEnd: graph.Text(hostIdentity), Conventions: graph.Text("1")},
	})
	_ = fb.Names(0, []graph.Str{graph.Text("ts://a.ts#a"), graph.Text("function")})
	_ = fb.Node(&graph.Node{ID: 0, Ref: 0, Kind: 1})
	_ = fb.Complete(counts)
	_ = w.Coverage(0, 1, []graph.CoverageEntry{{Subject: graph.Text("a.ts"), Configuration: graph.Text("tsconfig.json"), State: graph.StateLoaded}})
	_ = w.End()
}

// launcher is the path of the script that starts this test binary as the
// fake worker in mode.
func launcher(t *testing.T, mode string) string {
	t.Helper()
	path, ok := launchers[mode]
	if !ok {
		t.Fatalf("Setup: no launcher for mode %q", mode)
	}
	return path
}

func worker(command string) *Worker {
	return &Worker{Lang: vocab.TS, Command: command, Identity: hostIdentity, Install: "install the matching worker", Grace: 200 * time.Millisecond}
}

func analyze(ctx context.Context, w *Worker, scope []byte) ([]*graph.Built, error) {
	var got []*graph.Built
	b := graph.NewBuilder("deadset-ts", func(f *graph.Built) error { got = append(got, f); return nil })
	err := w.Analyze(ctx, &Input{Root: os.TempDir(), Scope: scope, Config: []byte("CONFIG")}, b)
	return got, err
}

func classOf(err error) string {
	if err == nil {
		return ""
	}
	return failure.Of(err)[0].Class
}

func TestAWorkerTransfersItsGraphIntoTheSink(t *testing.T) {
	t.Parallel()
	got, err := analyze(t.Context(), worker(launcher(t, "ok")), []byte("SCOPE"))
	if err != nil || len(got) != 1 || len(got[0].Nodes) != 1 {
		t.Fatalf("Analyze = %d fragments, %v; want one fragment of one node", len(got), err)
	}
}

// TestARequestLargerThanOneFrameArrivesWhole sends a scope document of more
// than 16 MiB of two-byte characters, so the request is chunks cut between
// characters.
func TestARequestLargerThanOneFrameArrivesWhole(t *testing.T) {
	t.Parallel()
	scope := []byte(strings.Repeat("é", MaxFrame/2+1))
	if _, err := analyze(t.Context(), worker(launcher(t, "ok")), scope); err != nil {
		t.Fatalf("Analyze = %v, want the whole request read", err)
	}
}

func TestAWorkerGetsOnlyThePassedEnvironment(t *testing.T) {
	t.Setenv("DEADSET_TEST_SECRET", "x")
	if _, err := analyze(t.Context(), worker(launcher(t, "env")), []byte("SCOPE")); err != nil {
		t.Fatalf("Analyze = %v, want a worker that sees only %v", err, passedEnv)
	}
}

func TestAWorkerThatCannotStartIsAMissingFrontEnd(t *testing.T) {
	t.Parallel()
	bad := launcher(t, "unstartable")
	for name, command := range map[string]string{"absent": filepath.Join(t.TempDir(), "deadset-ts"), "unstartable": bad} {
		_, err := analyze(t.Context(), worker(command), nil)
		if classOf(err) != vocab.RunMissingFrontend || !strings.Contains(err.Error(), "install the matching worker") {
			t.Errorf("%s: Analyze = %v, want %s naming the install", name, err, vocab.RunMissingFrontend)
		}
	}
}

func TestAWorkerOfAnotherBuildIsRefused(t *testing.T) {
	t.Parallel()
	_, err := analyze(t.Context(), worker(launcher(t, "other-build")), []byte("SCOPE"))
	if classOf(err) != vocab.RunFrontendVersion || !strings.Contains(err.Error(), hostIdentity) || !strings.Contains(err.Error(), "devel+ffff") {
		t.Fatalf("Analyze = %v, want %s naming both builds", err, vocab.RunFrontendVersion)
	}
}

// The worker's heap may take a share of the machine's memory, unless
// NODE_OPTIONS already sets its size.
func TestAWorkerGetsAShareOfTheMachinesMemory(t *testing.T) {
	for given, want := range map[string]string{
		"":                                    "--max-old-space-size-percentage=50",
		"--no-warnings":                       "--no-warnings " + heapOption,
		"--require=./--max-old-space-size.js": "--require=./--max-old-space-size.js " + heapOption,
		"--max-old-space-size=4096":           "--max-old-space-size=4096",
		"--max_old_space_size=4096":           "--max_old_space_size=4096",
		`"--max-old-space-size=4096"`:         `"--max-old-space-size=4096"`,
		`-r "./a --max-old-space-size.cjs"`:   `-r "./a --max-old-space-size.cjs" ` + heapOption,
		"--max-old-space-size-percentage=80":  "--max-old-space-size-percentage=80",
	} {
		t.Setenv(nodeOptions, given)
		var printed strings.Builder
		w := worker(launcher(t, "env"))
		w.Printed = &printed
		if _, err := analyze(t.Context(), w, []byte("SCOPE")); err != nil || !strings.Contains(printed.String(), "deadset-ts: "+want+"\n") {
			t.Errorf("with NODE_OPTIONS %q the worker prints %q, %v, want it given %q", given, printed.String(), err, want)
		}
	}
}

func TestAWorkerWhoseHeapIsFullNeedsMoreMemory(t *testing.T) {
	t.Parallel()
	_, err := analyze(t.Context(), worker(launcher(t, "heap")), []byte("SCOPE"))
	if classOf(err) != vocab.RunMemoryExhausted || !strings.Contains(err.Error(), "run on a machine with more memory") {
		t.Fatalf("Analyze = %v, want %s", err, vocab.RunMemoryExhausted)
	}
}

// TestEveryBrokenTransferFailsTheFrontEnd covers each way a worker's output
// falls short of a complete transfer.
func TestEveryBrokenTransferFailsTheFrontEnd(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"truncated":     "stream ends inside a frame",
		"oversize":      "larger than 16 MiB",
		"unknown":       `no record type "cache"`,
		"counts":        "incomplete graph",
		"no-hello":      "before hello",
		"chunks":        "incomplete graph",
		"early":         "closed before the end record",
		"killed":        "ended without exiting",
		"exit1":         "exited with code 1",
		"after-end":     "a frame after its last record",
		"stderr":        "exited with code 1",
		"failure-exit0": "a failure record, then it exited with code 0",
	}
	for mode, want := range cases {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			_, err := analyze(t.Context(), worker(launcher(t, mode)), []byte("SCOPE"))
			if classOf(err) != vocab.RunFrontendFailed || !strings.Contains(err.Error(), want) {
				t.Fatalf("Analyze = %v, want %s saying %q", err, vocab.RunFrontendFailed, want)
			}
		})
	}
}

func TestAFailedWorkersStandardErrorIsRelayed(t *testing.T) {
	t.Parallel()
	_, err := analyze(t.Context(), worker(launcher(t, "stderr")), []byte("SCOPE"))
	relayed, ok := errors.AsType[*Error](err)
	if !ok || string(relayed.Printed) != "deadset-ts: boom\n" {
		t.Fatalf("Analyze = %#v, want an *Error relaying the worker's standard error", err)
	}
}

func TestAFailureRecordIsTheRunsSetupFailure(t *testing.T) {
	t.Parallel()
	_, err := analyze(t.Context(), worker(launcher(t, "failure")), []byte("SCOPE"))
	if classOf(err) != vocab.SetupNoProgram || !strings.Contains(err.Error(), "no program here") {
		t.Fatalf("Analyze = %v, want the relayed %s", err, vocab.SetupNoProgram)
	}
}

// TestACancelledRunInterruptsTheWorker cancels a run whose worker answers
// the interrupt, and one whose worker ignores it and is killed after the
// grace.
func TestACancelledRunInterruptsTheWorker(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"hang", "stubborn"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			started := time.Now()
			_, err := analyze(ctx, worker(launcher(t, mode)), []byte("SCOPE"))
			if classOf(err) != vocab.RunInterruptedRun || time.Since(started) > 20*time.Second {
				t.Fatalf("Analyze = %v after %s, want %s within the grace", err, time.Since(started), vocab.RunInterruptedRun)
			}
		})
	}
}

func TestARegistryRefusesTwoFrontEndsForOneLanguage(t *testing.T) {
	t.Parallel()
	if _, err := NewRegistry(worker("a"), worker("b")); err == nil {
		t.Fatal("NewRegistry(two ts front ends) = nil, want an error")
	}
	r, err := NewRegistry(worker("a"))
	if fe, ok := r.For(vocab.TS); err != nil || !ok || fe.(*Worker).Command != "a" {
		t.Fatalf("NewRegistry(one) = %v, %v", r, err)
	}
	if _, ok := r.For(vocab.Go); ok {
		t.Fatal("For(go) found a front end none registered")
	}
}

func TestTheRingKeepsTheLastMebibyte(t *testing.T) {
	t.Parallel()
	var r ring
	_, _ = r.Write([]byte(strings.Repeat("a", stderrKept-1)))
	_, _ = r.Write([]byte("bc"))
	if got := r.bytes(); len(got) != stderrKept || got[0] != 'a' || string(got[len(got)-2:]) != "bc" {
		t.Fatalf("ring holds %d bytes ending %q", len(got), got[len(got)-2:])
	}
	_, _ = r.Write([]byte(strings.Repeat("z", stderrKept+5)))
	if got := r.bytes(); len(got) != stderrKept || strings.Trim(string(got), "z") != "" {
		t.Fatalf("ring holds %d bytes after an oversized write", len(got))
	}
}
