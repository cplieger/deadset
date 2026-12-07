// Package contract reads the contract documents, and finds the corpus, vector
// and example trees of the repository checkout the program was built from.
package contract

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	data "github.com/cplieger/deadset/v2/contract"
)

// Tree is one directory of the repository, named by its path from the
// repository root: the tree's root "." holds that directory alone.
type Tree interface {
	fs.ReadFileFS
	fs.ReadDirFS
	fs.StatFS
}

// FS holds the contract documents as contract/<name>.
var FS Tree = subtree{name: "contract", fsys: data.FS}

// Corpus holds corpus/: the corpus documents and fixtures.
func Corpus() Tree { return checkout("corpus", "corpus") }

// Vectors holds vectors/: the merge, configuration, template, SARIF and baseline
// vectors an implementation is tested against.
func Vectors() Tree { return checkout("vectors", "internal", "contract", "testdata", "vectors") }

// Examples holds examples/: the documents that illustrate the schemas, and the
// negative documents a conforming validator refuses.
func Examples() Tree { return checkout("examples", "internal", "contract", "testdata", "examples") }

// checkout is the directory at dir below the checkout this file was compiled
// from, which a -trimpath build has none of: these trees are for tests and the
// repository's own tools only.
func checkout(name string, dir ...string) Tree {
	root, err := Root()
	if err != nil {
		panic(err)
	}
	return subtree{name: name, fsys: os.DirFS(filepath.Join(append([]string{root}, dir...)...))}
}

// Root is the checkout this file was compiled from; a tool calls it first to
// report a -trimpath build, where the trees panic.
func Root() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(file) {
		return "", errors.New("contract: the source path of this build is unknown, so the repository's trees cannot be found; build without -trimpath")
	}
	return filepath.Join(filepath.Dir(file), "..", ".."), nil
}

// subtree shows fsys as the directory name of an otherwise empty tree.
type subtree struct {
	fsys fs.FS
	name string
}

func (s subtree) Open(name string) (fs.File, error) {
	if name == "." {
		return &top{entry: s}, nil
	}
	inner, err := s.below(name)
	if err != nil {
		return nil, err
	}
	f, err := s.fsys.Open(inner)
	return f, renamed(err, name)
}

func (s subtree) ReadFile(name string) ([]byte, error) {
	inner, err := s.below(name)
	if err != nil {
		return nil, err
	}
	b, err := fs.ReadFile(s.fsys, inner)
	return b, renamed(err, name)
}

func (s subtree) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == "." {
		return []fs.DirEntry{s}, nil
	}
	inner, err := s.below(name)
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(s.fsys, inner)
	return entries, renamed(err, name)
}

func (s subtree) Stat(name string) (fs.FileInfo, error) {
	if name == "." {
		return dot{}, nil
	}
	inner, err := s.below(name)
	if err != nil {
		return nil, err
	}
	info, err := fs.Stat(s.fsys, inner)
	if err != nil {
		return nil, renamed(err, name)
	}
	if inner == "." {
		return named{FileInfo: info, name: s.name}, nil
	}
	return info, nil
}

// below is name's path in fsys; a name outside the subtree does not exist.
func (s subtree) below(name string) (string, error) {
	if name == s.name {
		return ".", nil
	}
	if rest, ok := strings.CutPrefix(name, s.name+"/"); ok && fs.ValidPath(rest) {
		return rest, nil
	}
	return "", &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// The subtree is the one entry of its tree's root.
func (s subtree) Name() string    { return s.name }
func (subtree) IsDir() bool       { return true }
func (subtree) Type() fs.FileMode { return fs.ModeDir }
func (s subtree) Info() (fs.FileInfo, error) {
	return s.Stat(s.name)
}

// renamed names name in an error fsys gave for its own path.
func renamed(err error, name string) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return &fs.PathError{Op: pe.Op, Path: name, Err: pe.Err}
	}
	return err
}

// top is the root directory of a subtree's tree.
type top struct {
	entry fs.DirEntry
	read  bool
}

func (*top) Stat() (fs.FileInfo, error) { return dot{}, nil }
func (*top) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: ".", Err: fs.ErrInvalid}
}
func (*top) Close() error { return nil }

func (t *top) ReadDir(n int) ([]fs.DirEntry, error) {
	if t.read {
		if n > 0 {
			return nil, io.EOF
		}
		return nil, nil
	}
	t.read = true
	return []fs.DirEntry{t.entry}, nil
}

// dot is the file information of a tree's root.
type dot struct{}

func (dot) Name() string       { return "." }
func (dot) Size() int64        { return 0 }
func (dot) Mode() fs.FileMode  { return fs.ModeDir | 0o555 }
func (dot) ModTime() time.Time { return time.Time{} }
func (dot) IsDir() bool        { return true }
func (dot) Sys() any           { return nil }

// named is a directory's file information under the name its tree gives it.
type named struct {
	fs.FileInfo
	name string
}

func (n named) Name() string { return n.name }
