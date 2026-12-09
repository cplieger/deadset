package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
)

// createdMode is the mode os.Create gives a new file in dir: the mode a document
// written with no mode option carries.
func createdMode(t *testing.T, dir string) fs.FileMode {
	t.Helper()
	probe, err := sandbox.OpenFile(filepath.Join(dir, "mode-probe"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		t.Fatalf("create a probe file in %s: %v", dir, err)
	}
	if err := probe.Close(); err != nil {
		t.Fatalf("close the probe file: %v", err)
	}
	info, err := os.Stat(probe.Name())
	if err != nil {
		t.Fatalf("stat the probe file: %v", err)
	}
	if err := os.Remove(probe.Name()); err != nil {
		t.Fatalf("remove the probe file: %v", err)
	}
	return info.Mode().Perm()
}
