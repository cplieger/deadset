// Package contract reads the contract documents, and finds the corpus, vector
// and example trees of the repository checkout the program was built from.
package contract

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	data "github.com/cplieger/deadset/v2/contract"
)

// FS holds the files under contract/, named by their paths below it.
var FS = data.FS

// Tree is a directory of the checkout, read the way an embedded tree is.
type Tree interface {
	fs.ReadFileFS
	fs.ReadDirFS
	fs.StatFS
}

// Corpus is the repository root, which holds corpus/ with its documents and fixtures.
func Corpus() Tree { return os.DirFS(root()).(Tree) }

// Vectors holds vectors/: the merge, configuration, template, SARIF and baseline
// vectors an implementation is tested against.
func Vectors() Tree { return testdata() }

// Examples holds examples/: the documents that illustrate the schemas, and the
// negative documents a conforming validator refuses.
func Examples() Tree { return testdata() }

func testdata() Tree {
	return os.DirFS(filepath.Join(root(), "internal", "contract", "testdata")).(Tree)
}

// root is the checkout this file was compiled from; a -trimpath build has none,
// so these trees are for tests and the repository's own tools only.
func root() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(file) {
		panic("contract: the source path of this build is unknown, so the repository's trees cannot be found")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}
