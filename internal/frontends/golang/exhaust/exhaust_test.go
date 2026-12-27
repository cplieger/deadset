package exhaust

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

// A refusal is one in the error chain or, as the go command reports one it met,
// in the text alone, a line ending in an OS error; an error the target itself
// causes is none, an import path or a directory named after one included.
func TestIsNamesTheMachinesRefusalsAlone(t *testing.T) {
	t.Parallel()
	for _, err := range []error{
		&fs.PathError{Op: "open", Path: "a.go", Err: syscall.EMFILE},
		fmt.Errorf("load: %w", &os.SyscallError{Syscall: "pipe2", Err: syscall.ENFILE}),
		&exec.Error{Name: "go", Err: syscall.EAGAIN},
		errors.New("err: exit status 1: stderr: go: open go.mod: " + syscall.EMFILE.Error()),
		&fs.PathError{Op: "read", Path: "a.go", Err: syscall.EIO},
		errors.New("go: fork/exec /go/pkg/tool/compile: " + syscall.EAGAIN.Error() + "\nexit status 1"),
		errors.New("go: open /t/a:b/go.mod: " + syscall.EMFILE.Error()),
		errors.New("go: readdirent /t/p: " + syscall.EIO.Error()),
	} {
		if !Is(err) {
			t.Errorf("Is(%v) = false, want true", err)
		}
	}
	for _, err := range []error{
		nil,
		&fs.PathError{Op: "open", Path: "a.go", Err: syscall.EACCES},
		&fs.PathError{Op: "stat", Path: "a.go", Err: syscall.ENOENT},
		errors.New("a.go:3:1: expected declaration"),
		errors.New("-: main.go:3:8: invalid import path: " + syscall.EMFILE.Error()),
		errors.New(`malformed import path "example.com/fx/` + syscall.EAGAIN.Error() + `": invalid char ' '`),
		errors.New(`malformed import path "example.com/fx/a open b: ` + syscall.EMFILE.Error() + `": invalid char ' '`),
	} {
		if Is(err) {
			t.Errorf("Is(%v) = true, want false", err)
		}
	}
}

// A run started before a refusal is recorded ends with it, and one started after
// it does not.
func TestSinceNamesARefusalRecordedAfterTheMark(t *testing.T) {
	mark := Mark()
	if err := Since(mark); err != nil {
		t.Fatalf("Since(the mark) with nothing recorded = %v, want nil", err)
	}
	Record(&fs.PathError{Op: "open", Path: "a.go", Err: syscall.EACCES})
	if err := Since(mark); err != nil {
		t.Errorf("Since(the mark) after a permission error = %v, want nil", err)
	}
	refusal := &fs.PathError{Op: "open", Path: "a.go", Err: syscall.EMFILE}
	if got := Record(refusal); got != error(refusal) {
		t.Errorf("Record(err) = %v, want err itself", got)
	}
	if err := Since(mark); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("Since(the mark) after a refusal = %v, want it to wrap the refusal", err)
	}
	if err := Since(Mark()); err != nil {
		t.Errorf("Since(a mark after the refusal) = %v, want nil", err)
	}
}

// A read through a root records the refusal it meets, of the file or of one
// file of a tree, and reads the file once the refusal is lifted.
func TestReadsInARootRecordARefusal(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	for _, name := range []string{"a.txt", "sub/b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	readTree := func() ([]string, error) {
		var read []string
		err := ReadTreeInRoot(dir, func(name string, body []byte) error {
			read = append(read, name+"="+string(body))
			return nil
		})
		return read, err
	}

	mark := Mark()
	restore := Refuse(filepath.Join(dir, "a.txt"))
	if _, err := ReadBoundedInRoot(t.Context(), dir, "a.txt", 64); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("ReadBoundedInRoot(a refused file) = _, %v, want EMFILE", err)
	}
	restore()
	restore = Refuse(filepath.Join(dir, "sub", "b.txt"))
	if _, err := readTree(); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("ReadTreeInRoot(a tree holding a refused file) = %v, want EMFILE", err)
	}
	restore()
	if err := Since(mark); !errors.Is(err, syscall.EMFILE) {
		t.Errorf("Since(the mark) after refused reads = %v, want it to wrap the refusal", err)
	}

	mark = Mark()
	if body, err := ReadBoundedInRoot(t.Context(), dir, "a.txt", 64); err != nil || string(body) != "a.txt" {
		t.Errorf("ReadBoundedInRoot(a.txt) = %q, %v, want its bytes", body, err)
	}
	if _, err := ReadBoundedInRoot(t.Context(), filepath.Join(dir, "absent"), "a.txt", 64); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadBoundedInRoot(an absent directory) = _, %v, want fs.ErrNotExist", err)
	}
	if read, err := readTree(); err != nil || !slices.Equal(read, []string{"a.txt=a.txt", "sub/b.txt=sub/b.txt"}) {
		t.Errorf("ReadTreeInRoot = %v, %v, want both files by their slash names", read, err)
	}
	if err := Since(mark); err != nil {
		t.Errorf("Since(a mark after the refusals were lifted) = %v, want nil", err)
	}
}

// Glob matches as filepath.Glob does, a link to nothing included, for an
// absolute and a relative pattern.
func TestGlobMatchesAsFilepathGlob(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.tmpl", "b.tmpl", "c.txt", "sub/d.tmpl"} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "absent"), filepath.Join(dir, "e.tmpl")); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	for _, pattern := range []string{filepath.Join(dir, "*.tmpl"), filepath.Join(dir, "*", "*.tmpl")} {
		want, _ := filepath.Glob(pattern)
		got, err := Glob(pattern)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Glob(%s) = %v, %v, want %v", pattern, got, err, want)
		}
	}
	t.Chdir(dir)
	want, _ := filepath.Glob("*.tmpl")
	if got, err := Glob("*.tmpl"); err != nil || !slices.Equal(got, want) {
		t.Errorf("Glob(*.tmpl) from the directory = %v, %v, want %v", got, err, want)
	}
}

// Glob refuses a pattern of more directories holding a pattern than
// filepath.Glob recurses into, CVE-2022-30632, before it reads any.
func TestGlobRefusesAPatternPastTheSeparatorLimit(t *testing.T) {
	t.Parallel()
	pattern := filepath.Join(slices.Repeat([]string{"*"}, pathSeparatorsLimit+1)...)
	if _, err := Glob(pattern); !errors.Is(err, filepath.ErrBadPattern) {
		t.Errorf("Glob(%d directories of *) = _, %v, want %v", pathSeparatorsLimit+1, err, filepath.ErrBadPattern)
	}
}

// A file past the limit is refused by its name and recorded, so the run that
// met it ends rather than answer without it.
func TestReadFileRefusesAndRecordsAFilePastTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.go")
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err = errors.Join(file.Truncate(vocab.SourceMaxBytes+1), file.Close()); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	for name, read := range map[string]func(string) error{
		"ReadFile": func(name string) error { _, err := ReadFile(name); return err },
		"OpenFile": func(name string) error {
			f, err := OpenFile(name)
			if err != nil {
				return err
			}
			_, err = io.Copy(io.Discard, f)
			return errors.Join(err, f.Close())
		},
	} {
		mark := Mark()
		if err = read(path); !errors.Is(err, filesafe.ErrFileTooLarge) || !strings.Contains(err.Error(), path) {
			t.Errorf("%s(a file past the limit) = %v, want ErrFileTooLarge naming %s", name, err, path)
		}
		if Since(mark) == nil {
			t.Errorf("Since(the read of %s) = nil, want the refusal recorded", name)
		}
	}
}
