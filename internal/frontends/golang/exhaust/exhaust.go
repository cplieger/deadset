// Package exhaust records the machine refusing the analysis a resource it needs
// to read the target or start the toolchain: an open file, a process or memory.
// Such a refusal depends on how loaded the machine is, not on the target, so a run
// that met one ends rather than answer from what it could read, and one target
// gives one report however loaded the machine is. Every read of the target goes
// through this package's functions, which record a refusal they meet, and a run
// asks [Since] whether one was recorded while it ran.
package exhaust

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

// refusals are the errors of a machine out of a resource, open files for the
// process or the system, processes or threads, and memory, and of a read the
// device failed.
var refusals = [...]syscall.Errno{syscall.EMFILE, syscall.ENFILE, syscall.EAGAIN, syscall.ENOMEM, syscall.EIO}

// refusalText is a line ending in a refusal as the go command prints an OS error,
// "<op> <path>: <errno text>", where the path can hold a colon. Text elsewhere in
// a line can quote the target (an import path, a directory name), which must not
// decide the failure class.
var refusalText = func() *regexp.Regexp {
	texts := make([]string, len(refusals))
	for i, refusal := range refusals {
		texts[i] = regexp.QuoteMeta(refusal.Error())
	}
	return regexp.MustCompile(`(?m)(?:^|\s)(?:open|read|readdirent|l?stat|fork/exec|pipe2?)(?: [^\n]*)?: (?:` + strings.Join(texts, "|") + `)$`)
}()

// Is reports whether err is a refusal or a file past its limit, which no run
// reads either, in its chain or in its text: the go
// command and go/packages report the failure of a command they start, or one
// the command itself met, as text alone.
func Is(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, filesafe.ErrFileTooLarge) {
		return true
	}
	for _, refusal := range refusals {
		if errors.Is(err, refusal) {
			return true
		}
	}
	return refusalText.MatchString(err.Error())
}

// recorded is the process's count of refusals and the latest one. It is the
// process's, not a run's: in a process running several analyses at once, a
// refusal ends every analysis running then, each with no report.
var recorded struct {
	last  error
	count uint64
	mu    sync.Mutex
}

// Record records err where it is a refusal ([Is]) and returns it.
func Record(err error) error {
	if Is(err) {
		recorded.mu.Lock()
		recorded.count++
		recorded.last = err
		recorded.mu.Unlock()
	}
	return err
}

// Mark is the point a run starts from, which it hands [Since].
func Mark() uint64 {
	recorded.mu.Lock()
	defer recorded.mu.Unlock()
	return recorded.count
}

// Since is the error that ends a run started at mark where a refusal was recorded
// after it, naming the latest, and nil otherwise.
func Since(mark uint64) error {
	recorded.mu.Lock()
	defer recorded.mu.Unlock()
	if recorded.count == mark {
		return nil
	}
	if errors.Is(recorded.last, filesafe.ErrFileTooLarge) {
		return fmt.Errorf("a source is larger than a run reads, so the run ends rather than answer without it: %w", recorded.last)
	}
	return fmt.Errorf("the machine refused the run a resource it needs, so the run ends rather than answer from what it could read: %w", recorded.last)
}

// refused is the paths [Refuse] makes every read refuse.
var refused sync.Map

// Refuse makes every read of path through this package fail with EMFILE,
// recorded as a refusal of the machine, until restore is called. [Stat] of path
// still succeeds, as stat(2) takes no descriptor and never fails with EMFILE.
//
//deadset:ignore DS1102 -- the load package's tests refuse a target's file through it
func Refuse(path string) (restore func()) {
	path = filepath.Clean(path)
	refused.Store(path, true)
	return func() { refused.Delete(path) }
}

// refusedRead is the recorded error of an open of name where [Refuse] set it,
// and nil otherwise.
func refusedRead(name string) error {
	if _, ok := refused.Load(filepath.Clean(name)); !ok {
		return nil
	}
	return Record(&fs.PathError{Op: "open", Path: name, Err: syscall.EMFILE})
}

// ReadFile is a regular file of at most [vocab.SourceMaxBytes], recording a
// refusal.
func ReadFile(name string) ([]byte, error) {
	f, err := openRegular(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return ReadBoundedFile(context.Background(), f, vocab.SourceMaxBytes)
}

// openRegular is [Open] of a regular file. It never waits, as the open of a
// pipe waits for its writer.
func openRegular(name string) (*os.File, error) {
	if err := refusedRead(name); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, Record(err)
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%w: %s", filesafe.ErrNotRegular, name)
	}
	if err != nil {
		_ = f.Close()
		return nil, Record(err)
	}
	return f, nil
}

// ReadDir is [os.ReadDir], recording a refusal.
func ReadDir(name string) ([]fs.DirEntry, error) {
	if err := refusedRead(name); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(name)
	return entries, Record(err)
}

// Stat is [os.Stat], recording a refusal.
func Stat(name string) (fs.FileInfo, error) {
	info, err := os.Stat(name)
	return info, Record(err)
}

// Open is [os.Open], recording a refusal.
func Open(name string) (*os.File, error) {
	if err := refusedRead(name); err != nil {
		return nil, err
	}
	f, err := os.Open(name)
	return f, Record(err)
}

// OpenFile opens a regular file in the shape of go/build's Context.OpenFile,
// whose reads record a refusal and end past [vocab.SourceMaxBytes] with one. A
// failed open returns a nil interface: go/build reads a nil *os.File boxed in
// one as an opened file.
func OpenFile(name string) (io.ReadCloser, error) {
	f, err := openRegular(name)
	if err != nil {
		return nil, err
	}
	return &recordingFile{file: f, left: vocab.SourceMaxBytes}, nil
}

// recordingFile is an open file whose reads record a refusal, and which holds
// left more bytes at most. It embeds no file, whose WriteTo would pass Read by.
type recordingFile struct {
	file *os.File
	left int64
}

func (f *recordingFile) Close() error { return f.file.Close() }

func (f *recordingFile) Read(p []byte) (int, error) {
	n, err := f.file.Read(p)
	if f.left -= int64(n); f.left < 0 {
		return 0, Record(fmt.Errorf("read %s: %w", f.file.Name(), filesafe.ErrFileTooLarge))
	}
	return n, Record(err)
}

// ReadBoundedFile is [filesafe.ReadBoundedFile], recording a refusal.
func ReadBoundedFile(ctx context.Context, f *os.File, limit int64) ([]byte, error) {
	if err := refusedRead(f.Name()); err != nil {
		return nil, err
	}
	body, err := filesafe.ReadBoundedFile(ctx, f, limit)
	if errors.Is(err, filesafe.ErrFileTooLarge) {
		err = fmt.Errorf("read %s: %w", f.Name(), err)
	}
	return body, Record(err)
}

// ReadBoundedInRoot is [filesafe.ReadBoundedInRoot] of name in a root opened at
// dir, recording a refusal of the open or the read. An absent dir is an error
// satisfying errors.Is(err, fs.ErrNotExist), as an absent name is.
func ReadBoundedInRoot(ctx context.Context, dir, name string, limit int64) ([]byte, error) {
	if err := refusedRead(filepath.Join(dir, name)); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, Record(err)
	}
	defer func() { _ = root.Close() }()
	body, err := filesafe.ReadBoundedInRoot(ctx, root, name, limit)
	return body, Record(err)
}

// ReadTreeInRoot hands fn every regular file under dir, by its slash path below
// dir, and its bytes, at most [vocab.SourceMaxBytes] of each, in lexical order. It reads through a root opened at dir, so a
// symbolic link is never followed out of it, and records a refusal it meets.
func ReadTreeInRoot(dir string, fn func(name string, body []byte) error) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return Record(err)
	}
	defer func() { _ = root.Close() }()
	files := root.FS()
	return fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return Record(err)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if refusal := refusedRead(filepath.Join(dir, filepath.FromSlash(name))); refusal != nil {
			return refusal
		}
		body, err := filesafe.ReadBoundedInRoot(context.Background(), root, name, vocab.SourceMaxBytes)
		if err != nil {
			return Record(err)
		}
		return fn(name, body)
	})
}

// EvalSymlinks is [filepath.EvalSymlinks], recording a refusal.
func EvalSymlinks(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	return resolved, Record(err)
}

// WalkDir is [filepath.WalkDir], recording a refusal it hands fn.
func WalkDir(root string, fn fs.WalkDirFunc) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		return fn(path, d, Record(err))
	})
}

// Glob is [filepath.Glob], recording a refusal it meets reading a directory,
// which filepath.Glob drops. It matches as filepath.Glob does on Unix.
func Glob(pattern string) ([]string, error) { return glob(pattern, 0) }

// pathSeparatorsLimit bounds the recursion of a pattern's directories as
// filepath.Glob does against stack exhaustion, CVE-2022-30632.
const pathSeparatorsLimit = 10000

// glob is [Glob] at depth directories into the pattern.
func glob(pattern string, depth int) ([]string, error) {
	if depth == pathSeparatorsLimit {
		return nil, filepath.ErrBadPattern
	}
	if _, err := filepath.Match(pattern, ""); err != nil {
		return nil, err
	}
	if !hasMeta(pattern) {
		_, err := os.Lstat(pattern)
		if Record(err) != nil {
			return nil, nil //nolint:nilerr // filepath.Glob matches nothing where the path is absent
		}
		return []string{pattern}, nil
	}
	dir, file := filepath.Split(pattern)
	dir = cleanGlobPath(dir)
	if !hasMeta(dir) {
		return globDir(dir, file, nil)
	}
	if dir == pattern {
		return nil, filepath.ErrBadPattern
	}
	dirs, err := glob(dir, depth+1)
	if err != nil {
		return nil, err
	}
	var matched []string
	for _, d := range dirs {
		if matched, err = globDir(d, file, matched); err != nil {
			return nil, err
		}
	}
	return matched, nil
}

// globDir appends to matched each name in dir that matches pattern.
func globDir(dir, pattern string, matched []string) ([]string, error) {
	if _, err := filepath.Match(pattern, ""); err != nil {
		return nil, err
	}
	entries, err := ReadDir(dir)
	if err != nil {
		return matched, nil //nolint:nilerr // filepath.Glob ignores a directory it cannot read
	}
	for _, entry := range entries {
		if ok, _ := filepath.Match(pattern, entry.Name()); ok {
			matched = append(matched, filepath.Join(dir, entry.Name()))
		}
	}
	return matched, nil
}

// cleanGlobPath is the directory filepath.Split gave, as filepath.Glob reads it.
func cleanGlobPath(dir string) string {
	switch dir {
	case "":
		return "."
	case string(filepath.Separator):
		return dir
	}
	return dir[:len(dir)-1]
}

// hasMeta reports whether path holds a character filepath.Match reads as a pattern.
func hasMeta(path string) bool { return strings.ContainsAny(path, `*?[\`) }
