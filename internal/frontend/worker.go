package frontend

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// interruptGrace is how long a worker has to exit after a cancelled run
// interrupts it, before it is killed.
const interruptGrace = 10 * time.Second

// stderrKept is how much of the end of a worker's standard error the host
// keeps, to relay when the run fails.
const stderrKept = 1 << 20

// requestChunk is the most text one request record carries.
const requestChunk = 1 << 20

// passedEnv is every variable of the host's environment a worker is given.
var passedEnv = []string{"PATH", "HOME", nodeOptions, "TMPDIR", "LANG"}

const nodeOptions = "NODE_OPTIONS"

// Worker is a front end that runs as a worker process: the host writes the
// request on its standard input and decodes the frames of its standard
// output into the sink.
type Worker struct {
	// Printed takes what a worker that succeeded printed on standard error,
	// each line opened by its name; nil drops it.
	Printed io.Writer

	// Lang is the language the worker reads.
	Lang vocab.Language

	// Command is the worker's executable: a name looked up on PATH, or an
	// absolute path.
	Command string

	// Identity is the host's build identity, which the worker's hello must
	// name.
	Identity string

	// Install says how to install the worker that matches the host.
	Install string

	// Grace is how long a cancelled worker has before it is killed; zero is
	// interruptGrace.
	Grace time.Duration
}

var _ FrontEnd = (*Worker)(nil)

// Language is the language the worker reads.
func (w *Worker) Language() vocab.Language { return w.Lang }

// Error is a worker's failure with what it printed on standard error, each
// line opened by the worker's name, for the run to print below its class
// lines.
type Error struct {
	Err     *failure.Error
	Printed []byte
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// Analyze runs the worker in the target root under a clean environment,
// writes in's request, and sends every record of its transfer to out. The
// run succeeds only on hello naming the host's identity, a transfer the sink
// accepts through End, nothing after it, and exit code 0.
func (w *Worker) Analyze(ctx context.Context, in *Input, out graph.Sink) error {
	name := filepath.Base(w.Command)
	executable, err := exec.LookPath(w.Command)
	if err != nil {
		return w.missing(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(runCtx, executable)
	cmd.Dir = in.Root
	cmd.Env = cleanEnv()
	cmd.Cancel = func() error {
		if ctx.Err() != nil {
			return cmd.Process.Signal(os.Interrupt)
		}
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = cmp.Or(w.Grace, interruptGrace)
	stderr := &ring{}
	cmd.Stderr = stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return w.failed(name, "", nil, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return w.failed(name, "", nil, err)
	}
	if err := cmd.Start(); err != nil {
		return w.missing(err)
	}
	written := make(chan error, 1)
	go func() { written <- writeRequest(stdin, in) }()
	t := &transfer{w: w, sink: out}
	readErr := t.read(stdout)
	if readErr != nil {
		stop()
	}
	waitErr := cmd.Wait()
	writeErr := <-written
	if err := w.ended(ctx, name, t, cmd.ProcessState, stderr.bytes(), readErr, waitErr, writeErr); err != nil {
		return err
	}
	return w.copyPrinted(name, stderr.bytes())
}

// heapExhausted is what V8 prints before it aborts a process whose heap is full.
const heapExhausted = "JavaScript heap out of memory"

// ended is how a worker's run ended: nil for a transfer through its end
// record and exit code 0, else the first failure in this order: a cancelled
// run, another build, a full heap, which may cut a frame short, an unreadable
// transfer, a relayed failure, a non-zero exit, a transfer cut short, an
// unwritten request.
func (w *Worker) ended(ctx context.Context, name string, t *transfer, state *os.ProcessState, printed []byte, readErr, waitErr, writeErr error) error {
	switch {
	case ctx.Err() != nil:
		return failure.Wrap(vocab.RunInterruptedRun, fmt.Errorf("front end %s: %w", name, context.Cause(ctx)))
	case t.version != nil:
		return t.version
	case waitErr != nil && bytes.Contains(printed, []byte(heapExhausted)):
		return failure.New(vocab.RunMemoryExhausted, fmt.Sprintf("front end %s (%s) filled the memory its heap may take; run on a machine with more memory, "+
			"narrow the scope, or set a larger share with NODE_OPTIONS=--max-old-space-size-percentage=75", name, w.Lang))
	case readErr != nil && state != nil && !state.Exited():
		return w.failed(name, t.last, printed, fmt.Errorf("%w; %w", readErr, exitOf(state, waitErr)))
	case readErr != nil:
		return w.failed(name, t.last, printed, readErr)
	case t.relayed != nil:
		return t.relay(name, state, printed)
	case waitErr != nil:
		return w.failed(name, t.last, printed, exitOf(state, waitErr))
	case !t.ended:
		return w.failed(name, t.last, printed, errors.New("its output closed before the end record"))
	case writeErr != nil:
		return w.failed(name, t.last, printed, fmt.Errorf("write the request: %w", writeErr))
	}
	return nil
}

// copyPrinted writes what a worker that succeeded printed to Printed, each
// line opened by its name.
func (w *Worker) copyPrinted(name string, printed []byte) error {
	if w.Printed == nil || len(printed) == 0 {
		return nil
	}
	if _, err := w.Printed.Write(failure.Quoted(name, printed)); err != nil {
		return failure.Wrap(vocab.RunUnwrittenOutput, fmt.Errorf("front end %s: copy what it printed: %w", name, err))
	}
	return nil
}

// heapOption is the share of the machine's or the container's memory Node.js may
// fill with the worker's heap, which it stops at 4 GB at most without one. The
// compiler's own process and the host take the rest.
const heapOption = "--max-old-space-size-percentage=50"

// quoted is a part of a NODE_OPTIONS value whose blanks end no option.
var quoted = regexp.MustCompile(`"[^"]*"`)

// setsHeap reports whether a NODE_OPTIONS value sets the size of the heap, by
// either option and with the underscores Node.js reads as dashes.
func setsHeap(value string) bool {
	value = quoted.ReplaceAllStringFunc(value, func(part string) string { return strings.ReplaceAll(strings.Trim(part, `"`), " ", "") })
	return slices.ContainsFunc(strings.Fields(strings.ReplaceAll(value, "_", "-")), func(option string) bool {
		return strings.HasPrefix(option, "--max-old-space-size")
	})
}

// cleanEnv is the worker's environment: each passed variable the host has, and
// [heapOption] where NODE_OPTIONS sets no size of its own.
func cleanEnv() []string {
	var env []string
	for _, key := range passedEnv {
		value, ok := os.LookupEnv(key)
		if key == nodeOptions && !setsHeap(value) {
			value, ok = strings.TrimSpace(value+" "+heapOption), true
		}
		if ok {
			env = append(env, key+"="+value)
		}
	}
	return env
}

func (w *Worker) missing(err error) error {
	return failure.Wrap(vocab.RunMissingFrontend, fmt.Errorf("language %s, worker %s on the search path %q: %w; %s",
		w.Lang, w.Command, os.Getenv("PATH"), err, w.Install))
}

func (w *Worker) failed(name, last string, printed []byte, err error) error {
	after := "before any complete fragment"
	if last != "" {
		after = "after the fragment " + last
	}
	return &Error{
		Err:     failure.Wrap(vocab.RunFrontendFailed, fmt.Errorf("front end %s (%s), %s: %w", name, w.Lang, after, err)),
		Printed: failure.Quoted(name, printed),
	}
}

func exitOf(state *os.ProcessState, err error) error {
	if state != nil && state.Exited() {
		return fmt.Errorf("it exited with code %d", state.ExitCode())
	}
	if state != nil {
		return fmt.Errorf("it ended without exiting: %s; a machine that runs out of memory ends a program so", state)
	}
	return err
}

// writeRequest writes in's request on stdin and closes it.
func writeRequest(stdin io.WriteCloser, in *Input) error {
	enc := newFrameWriter(stdin)
	for _, doc := range []struct {
		name string
		text []byte
	}{{"scope", in.Scope}, {"config", in.Config}} {
		chunks := chunked(string(doc.text))
		for i, text := range chunks {
			if err := enc.write(&requestRecord{Type: "request", Document: doc.name, Text: text, Index: uint32(i), Total: uint32(len(chunks))}); err != nil { //nolint:gosec // a request is far below 2^31 chunks
				_ = stdin.Close()
				return err
			}
		}
	}
	err := enc.write(&endRequestRecord{Type: "end-request", Evidence: in.Evidence})
	return errors.Join(err, stdin.Close())
}

// chunked is text cut between characters into pieces of at most
// requestChunk bytes; an empty text is one empty piece.
func chunked(text string) []string {
	var out []string
	for len(text) > requestChunk {
		at := requestChunk
		for at > 0 && !utf8.RuneStart(text[at]) {
			at--
		}
		out = append(out, text[:at])
		text = text[at:]
	}
	return append(out, text)
}

// transfer is what the host has read of a worker's output.
type transfer struct {
	w       *Worker
	sink    graph.Sink
	fb      graph.FragmentBuilder
	version error
	relayed *failureRecord
	open    string
	last    string
	hello   bool
	ended   bool
}

// read decodes every frame of r into the sink, up to the end of r.
func (t *transfer) read(r io.Reader) error {
	for {
		payload, err := readFrame(r)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if t.ended || t.relayed != nil {
			return errors.New("a frame after its last record")
		}
		record, err := Decode(payload)
		if err != nil {
			return err
		}
		if err := t.record(record); err != nil {
			return err
		}
	}
}

func (t *transfer) record(record any) error {
	if h, ok := record.(*helloRecord); ok && !t.hello {
		t.hello = true
		if h.Build != t.w.Identity {
			t.version = failure.Wrap(vocab.RunFrontendVersion, fmt.Errorf("the worker %s of language %s is the build %q and deadset is %q; %s",
				t.w.Command, t.w.Lang, h.Build, t.w.Identity, t.w.Install))
			return t.version
		}
		return nil
	}
	if !t.hello {
		return fmt.Errorf("a %s record before hello", recordType(record))
	}
	var err error
	switch r := record.(type) {
	case *helloRecord, *requestRecord, *endRequestRecord:
		return fmt.Errorf("a %s record in a transfer", recordType(record))
	case *failureRecord:
		t.relayed = r
		return nil
	case *fragmentRecord:
		t.open = r.Key.Package.Value + " (" + r.Key.Reading.Value + ")"
	case *endRecord:
		t.ended = true
	}
	t.fb, err = Send(t.sink, t.fb, record)
	if _, closed := record.(*completeRecord); closed && err == nil {
		t.last = t.open
	}
	return err
}

// recordType is the type member of a record [Decode] returned.
func recordType(record any) string {
	return reflect.ValueOf(record).Elem().FieldByName("Type").String()
}

// relay is the run's failure from the worker's failure record: its lines in
// the failure-line grammar, the first opened by its class. Anything else, or
// an exit code other than the failure code, is a failed front end.
func (t *transfer) relay(name string, state *os.ProcessState, printed []byte) error {
	if state == nil || !state.Exited() || state.ExitCode() != vocab.ExitFailure {
		return t.w.failed(name, t.last, printed, fmt.Errorf("a failure record, then %w", exitOf(state, errors.New("no exit"))))
	}
	relayed, _ := failure.Relayed(name, []byte(strings.Join(t.relayed.Lines, "\n")))
	if relayed.Failures[0].Class != t.relayed.Class {
		return t.w.failed(name, t.last, printed, fmt.Errorf("a failure record of class %s whose lines name %s", t.relayed.Class, relayed.Failures[0].Class))
	}
	return &Error{Err: relayed, Printed: failure.Quoted(name, printed)}
}

// ring keeps the last stderrKept bytes written to it.
type ring struct{ buf []byte }

func (r *ring) Write(p []byte) (int, error) {
	n := len(p)
	if len(p) >= stderrKept {
		r.buf = append(r.buf[:0], p[len(p)-stderrKept:]...)
		return n, nil
	}
	if over := len(r.buf) + len(p) - stderrKept; over > 0 {
		r.buf = r.buf[over:]
	}
	r.buf = append(r.buf, p...)
	return n, nil
}

func (r *ring) bytes() []byte { return r.buf }
