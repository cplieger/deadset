// Package modproxy writes a module proxy of a test's own, so a fixture that needs
// a module from the module cache fills a cache of its own from it and never
// depends on what another build downloaded.
package modproxy

import (
	"archive/zip"
	"bytes"
	"maps"
	"path/filepath"
	"slices"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
	"golang.org/x/mod/module"
)

// Module is one module version the proxy serves.
type Module struct {
	// Files is the module's files by their slash-separated name in it, its
	// go.mod included.
	Files         map[string]string
	Path, Version string
}

// Write writes a proxy serving modules into a directory of the test's own and
// returns the GOPROXY value naming it.
func Write(t *testing.T, modules ...Module) string {
	t.Helper()
	proxy := sandbox.Dir(t)
	for _, m := range modules {
		write(t, proxy, m)
	}
	return "file://" + filepath.ToSlash(proxy)
}

// write writes the files the proxy at proxy serves for one module version.
func write(t *testing.T, proxy string, m Module) {
	t.Helper()
	escaped, err := module.EscapePath(m.Path)
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	at := filepath.Join(proxy, filepath.FromSlash(escaped), "@v")
	if err := sandbox.MkdirAll(at, 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	for name, body := range map[string]string{
		"list":              m.Version + "\n",
		m.Version + ".info": `{"Version":"` + m.Version + `"}`,
		m.Version + ".mod":  m.Files["go.mod"],
		m.Version + ".zip":  archive(t, m),
	} {
		if err := sandbox.WriteFile(filepath.Join(at, name), []byte(body), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
}

// archive is the module zip of one module version.
func archive(t *testing.T, m Module) string {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range slices.Sorted(maps.Keys(m.Files)) {
		f, err := w.Create(m.Path + "@" + m.Version + "/" + name)
		if err == nil {
			_, err = f.Write([]byte(m.Files[name]))
		}
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return b.String()
}
