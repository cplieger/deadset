// Package exhaust records the machine refusing the analysis a resource it needs
// to read the target or start the toolchain: an open file, a process or memory.
// Such a refusal depends on how loaded the machine is, not on the target, so a run
// that met one ends rather than answer from what it could read, and one target
// gives one report however loaded the machine is. Every read of the target goes
// through this package's functions, which record a refusal they meet, and a run
// asks [Since] whether one was recorded while it ran.
package exhaust

import (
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
)

// refusals are the errors of a machine out of a resource, open files for the
// process or the system, processes or threads, and memory, and of a read the
// device failed.
var refusals = [...]syscall.Errno{syscall.EMFILE, syscall.ENFILE, syscall.EAGAIN, syscall.ENOMEM, syscall.EIO}

// refusalText is a line ending in a refusal as the go command prints an OS error,
// "<op> <path>: <errno text>". Text elsewhere in a line can quote the target (an
// import path, a directory name), which must not decide the failure class.
var refusalText = func() *regexp.Regexp {
	texts := make([]string, len(refusals))
	for i, refusal := range refusals {
		texts[i] = regexp.QuoteMeta(refusal.Error())
	}
	return regexp.MustCompile(`(?m)(?:^|\s)(?:open|read|l?stat|fork/exec|pipe2?)(?: [^:\n]*)?: (?:` + strings.Join(texts, "|") + `)$`)
}()

// Is reports whether err is a refusal, in its chain or in its text: the go
// command and go/packages report the failure of a command they start, or one
// the command itself met, as text alone.
func Is(err error) bool {
	if err == nil {
		return false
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
	return fmt.Errorf("the machine refused the run a resource it needs, so the run ends rather than answer from what it could read: %w", recorded.last)
}

// refused is the paths [Refuse] makes every read refuse.
var refused sync.Map

// Refuse makes [ReadFile], [ReadDir], [Stat] and [Open] of path fail with EMFILE,
// recorded as a refusal of the machine, until restore is called.
//
//deadset:ignore DS1102 -- the load package's tests refuse a target's file through it
func Refuse(path string) (restore func()) {
	path = filepath.Clean(path)
	refused.Store(path, true)
	return func() { refused.Delete(path) }
}

// refusedRead is the recorded error of a read by op of name where [Refuse] set it,
// and nil otherwise.
func refusedRead(op, name string) error {
	if _, ok := refused.Load(filepath.Clean(name)); !ok {
		return nil
	}
	return Record(&fs.PathError{Op: op, Path: name, Err: syscall.EMFILE})
}

// ReadFile is [os.ReadFile], recording a refusal.
func ReadFile(name string) ([]byte, error) {
	if err := refusedRead("open", name); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(name)
	return data, Record(err)
}

// ReadDir is [os.ReadDir], recording a refusal.
func ReadDir(name string) ([]fs.DirEntry, error) {
	if err := refusedRead("open", name); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(name)
	return entries, Record(err)
}

// Stat is [os.Stat], recording a refusal.
func Stat(name string) (fs.FileInfo, error) {
	if err := refusedRead("stat", name); err != nil {
		return nil, err
	}
	info, err := os.Stat(name)
	return info, Record(err)
}

// Open is [os.Open], recording a refusal.
func Open(name string) (*os.File, error) {
	if err := refusedRead("open", name); err != nil {
		return nil, err
	}
	f, err := os.Open(name)
	return f, Record(err)
}

// OpenFile is [Open] in the shape of go/build's Context.OpenFile, whose reads
// record a refusal too. A failed open returns a nil interface: go/build reads a
// nil *os.File boxed in one as an opened file.
func OpenFile(name string) (io.ReadCloser, error) {
	f, err := Open(name)
	if err != nil {
		return nil, err
	}
	return recordingFile{f}, nil
}

// recordingFile is an open file whose reads record a refusal.
type recordingFile struct{ *os.File }

func (f recordingFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	return n, Record(err)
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
