package main

import (
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/corpus"
	"github.com/cplieger/deadset/v2/internal/frontends/js"
	"github.com/cplieger/deadset/v2/internal/host/run"
)

// workerPackage is the JavaScript worker's package, from this directory.
var workerPackage = filepath.Join("..", "..", "internal", "frontends", "js", "npm")

// TestCommandLineVectors runs every command-line vector naming this product
// through the built command, under a search path holding only the go
// command, node and the worker staged for that build; a pending case reports
// what it awaits, and a case that starts the worker is skipped where the
// worker's package has no installed dependencies.
func TestCommandLineVectors(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, run.Product)
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("Setup: build the command: %v\n%s", err, out)
	}
	bin := filepath.Join(dir, "bin")
	worker, err := stageTools(binary, bin)
	if err != nil {
		t.Fatalf("Setup: stage the search path: %v", err)
	}
	analyzer := corpus.Analyzer{
		Command: []string{binary},
		Env:     []string{"PATH=" + bin + string(filepath.ListSeparator) + "/usr/bin:/bin"},
		Worker:  worker,
	}
	results, err := corpus.RunCases(t.Context(), contract.Vectors(), run.Product, &analyzer)
	if err != nil {
		t.Fatalf("corpus.RunCases = %v", err)
	}
	if len(results) == 0 {
		t.Fatal("no command-line vector names this product")
	}
	for _, result := range results {
		t.Run(result.Case, func(t *testing.T) {
			switch result.Result {
			case corpus.Fail:
				t.Error(result.Message)
			case corpus.Skipped:
				t.Skip(result.Message)
			}
		})
	}
}

// stageTools links the go command and node into bin and, where the worker's
// package has its dependencies installed, stages the worker for the build
// at binary: a copy of the package's sources whose build identity is the
// build's, started by a deadset-ts script in bin. It reports whether it
// staged the worker.
func stageTools(binary, bin string) (bool, error) {
	if err := os.MkdirAll(bin, 0o750); err != nil {
		return false, err
	}
	for _, tool := range []string{"go", "node"} {
		found, err := exec.LookPath(tool)
		if err != nil {
			if tool == "node" {
				return false, nil
			}
			return false, err
		}
		if err := os.Symlink(found, filepath.Join(bin, tool)); err != nil {
			return false, err
		}
	}
	modules, err := filepath.Abs(filepath.Join(workerPackage, "node_modules"))
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(modules); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return false, err
	}
	staged := filepath.Join(filepath.Dir(bin), "worker")
	for _, part := range []string{"bin", "src"} {
		if err := os.CopyFS(filepath.Join(staged, part), os.DirFS(filepath.Join(workerPackage, part))); err != nil {
			return false, err
		}
	}
	manifest, err := os.ReadFile(filepath.Join(workerPackage, "package.json"))
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(staged, "package.json"), manifest, 0o600); err != nil {
		return false, err
	}
	if err := os.Symlink(modules, filepath.Join(staged, "node_modules")); err != nil {
		return false, err
	}
	identity, err := json.Marshal(map[string]string{"build": buildIdentity(info)})
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(staged, "src", "build-id.json"), identity, 0o600); err != nil {
		return false, err
	}
	script := "#!/bin/sh\nexec node " + shellQuote(filepath.Join(staged, "bin", "deadset-ts.ts")) + ` "$@"` + "\n"
	return true, os.WriteFile(filepath.Join(bin, js.Command), []byte(script), 0o700)
}

// shellQuote is s as one single-quoted word of a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
