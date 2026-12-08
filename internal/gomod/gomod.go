// Package gomod reads the path a Go module publishes itself under from the
// go.mod file that governs a directory, the way the go command finds and reads
// that file.
package gomod

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"
)

// fileName is the name of the file that makes a directory a module root.
const fileName = "go.mod"

// maxSize bounds the bytes read of a go.mod file, far above any real one.
const maxSize = 16 << 20

// Path is the module path of the Go module holding dir: the module directive
// of the go.mod file in dir, or else in the nearest directory above it, which
// is the file the go command takes as the main module's for a build in dir.
// found is false where no directory up to the filesystem root holds one, and
// where the go command's parser refuses the file, a defect the Go loader
// reports.
//
// A go.mod file that is not a regular file, cannot be read, is larger than
// 16 MiB, or whose module directive is absent or empty, is an error naming
// the file.
func Path(dir string) (path string, found bool, err error) {
	file, found, err := governing(dir)
	if err != nil || !found {
		return "", found, err
	}
	return read(file)
}

// governing is the go.mod file in dir or the nearest directory above it.
func governing(dir string) (file string, found bool, err error) {
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", false, fmt.Errorf("gomod: %w", err)
	}
	for {
		file = filepath.Join(dir, fileName)
		info, err := os.Stat(file)
		switch {
		case err == nil && info.Mode().IsRegular():
			return file, true, nil
		case err == nil && !info.IsDir():
			return "", false, fmt.Errorf("gomod: %s is not a regular file", file)
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return "", false, fmt.Errorf("gomod: %w", err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false, nil
		}
		dir = parent
	}
}

// read is the module path the module directive of the go.mod file at path
// declares, read by the parser the go command uses. found is false where that
// parser refuses the file.
func read(path string) (module string, found bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, fmt.Errorf("gomod: %w", err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	switch {
	case err != nil:
		return "", false, fmt.Errorf("gomod: %w", err)
	case len(data) > maxSize:
		return "", false, fmt.Errorf("gomod: %s is larger than %d bytes", path, maxSize)
	}
	parsed, err := modfile.ParseLax(path, data, nil)
	switch {
	case err != nil:
		return "", false, nil
	case parsed.Module == nil:
		return "", false, fmt.Errorf("gomod: %s: the file holds no module directive", path)
	case parsed.Module.Mod.Path == "":
		return "", false, fmt.Errorf("gomod: %s: the module directive holds no module path", path)
	}
	return parsed.Module.Mod.Path, true, nil
}
