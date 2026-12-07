// Package gomod reads the path a Go module publishes itself under from the
// go.mod file that governs a directory, the way the go command finds and reads
// that file.
package gomod

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"
)

// fileName is the name of the file that makes a directory a module root.
const fileName = "go.mod"

// Path is the module path of the Go module holding dir: the module directive
// of the go.mod file in dir, or else in the nearest directory above it, which
// is the file the go command takes as the main module's for a build in dir.
// found is false where no directory up to the filesystem root holds one.
//
// A go.mod file that cannot be read or parsed, or whose module directive is
// absent or empty, is an error naming the file.
func Path(dir string) (path string, found bool, err error) {
	file, found, err := governing(dir)
	if err != nil || !found {
		return "", found, err
	}
	path, err = read(file)
	if err != nil {
		return "", false, err
	}
	return path, true, nil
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
		case err == nil && !info.IsDir():
			return file, true, nil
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
// declares, read by the parser the go command uses, which names the file and
// line of any refusal.
func read(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("gomod: %w", err)
	}
	f, err := modfile.ParseLax(path, data, nil)
	switch {
	case err != nil:
		return "", fmt.Errorf("gomod: %w", err)
	case f.Module == nil:
		return "", fmt.Errorf("gomod: %s: the file holds no module directive", path)
	case f.Module.Mod.Path == "":
		return "", fmt.Errorf("gomod: %s: the module directive holds no module path", path)
	}
	return f.Module.Mod.Path, nil
}
