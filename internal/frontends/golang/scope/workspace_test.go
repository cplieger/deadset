package scope

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
)

// workspaceTree writes a workspace file listing the named module directories,
// creates each of them, and returns the workspace directory. The entries are
// written as the caller spells them, so a test can stage an absolute entry, a
// relative one, or one the workspace does not hold.
func workspaceTree(t *testing.T, entries ...string) string {
	t.Helper()
	return writeWorkspace(t, sandbox.Dir(t), entries...)
}

// writeWorkspace writes a workspace file in dir listing the named module
// directories, creates each relative one, and returns dir.
func writeWorkspace(t *testing.T, dir string, entries ...string) string {
	t.Helper()
	body := "go 1.27.1\n\nuse (\n"
	for _, entry := range entries {
		body += "\t" + entry + "\n"
		if unquoted, err := strconv.Unquote(entry); err == nil {
			entry = unquoted
		}
		if entry == "" || filepath.IsAbs(entry) {
			continue
		}
		if err := sandbox.MkdirAll(filepath.Join(dir, entry), 0o750); err != nil {
			t.Fatalf("Setup: create %s: %v", entry, err)
		}
	}
	body += ")\n"
	if err := sandbox.WriteFile(filepath.Join(dir, workspaceFileName), []byte(body), 0o600); err != nil {
		t.Fatalf("Setup: write the workspace file: %v", err)
	}
	return dir
}

func TestReadWorkspaceKeepsTheOrderTheFileLists(t *testing.T) {
	dir := workspaceTree(t, "./c", "./a", "./b")

	got, err := ReadWorkspace(RootOf(dir), filepath.Join(dir, workspaceFileName))
	if err != nil {
		t.Fatalf("ReadWorkspace(%s) = _, %v, want no error", dir, err)
	}

	want := []string{filepath.Join(dir, "c"), filepath.Join(dir, "a"), filepath.Join(dir, "b")}
	if !reflect.DeepEqual(got.Modules, want) {
		t.Errorf("ReadWorkspace(%s) = %v, want %v", dir, got.Modules, want)
	}
}

func TestWorkspaceFileFindsTheNearestFile(t *testing.T) {
	outer := sandbox.Dir(t)
	inner := filepath.Join(outer, "inner")
	deeper := filepath.Join(inner, "deeper")
	if err := sandbox.MkdirAll(deeper, 0o750); err != nil {
		t.Fatalf("Setup: create %s: %v", deeper, err)
	}
	for _, dir := range []string{outer, inner} {
		if err := sandbox.WriteFile(filepath.Join(dir, workspaceFileName), []byte("go 1.27.1\n"), 0o600); err != nil {
			t.Fatalf("Setup: write the workspace file in %s: %v", dir, err)
		}
	}

	got, found := workspaceFile(deeper)

	if !found || got != filepath.Join(inner, workspaceFileName) {
		t.Errorf("workspaceFile(%s) = %q, %t, want %q, true", deeper, got, found, filepath.Join(inner, workspaceFileName))
	}
}

func TestWorkspaceFileIgnoresADirectoryOfThatName(t *testing.T) {
	dir := sandbox.Dir(t)
	if err := sandbox.MkdirAll(filepath.Join(dir, workspaceFileName), 0o750); err != nil {
		t.Fatalf("Setup: create the directory: %v", err)
	}

	got, found := workspaceFile(dir)

	if found && got == filepath.Join(dir, workspaceFileName) {
		t.Errorf("workspaceFile(%s) = %q, true, want the directory passed over: a directory is not the file", dir, got)
	}
}

func TestWorkspaceListsOnlyTheModulesItNames(t *testing.T) {
	dir := workspaceTree(t, "./library")
	workspace, err := WorkspaceOf(t.Context(), RootOf(dir), filepath.Join(dir, "library", "sub"))
	if err != nil {
		t.Fatalf("WorkspaceOf = %v", err)
	}
	if workspace.File != filepath.Join(dir, workspaceFileName) {
		t.Errorf("WorkspaceOf(a directory below a member).File = %q, want the governing file", workspace.File)
	}
	if workspace.Lists(filepath.Join(dir, "library", "sub")) || !workspace.Lists(filepath.Join(dir, "library")) {
		t.Errorf("Lists = %v, want the member listed and the directory below it not", workspace.Modules)
	}
}

// The modules come from parsing the bytes read, with no toolchain run, so a
// rewrite of the file after the read cannot change them.
func TestWorkspaceOfReadsTheFileWithNoToolchain(t *testing.T) {
	dir := workspaceTree(t, "./library", "./consumer")
	library := filepath.Join(dir, "library")
	t.Setenv("PATH", "")
	got, err := WorkspaceOf(t.Context(), RootOf(library), library)
	if want := []string{library, filepath.Join(dir, "consumer")}; err != nil || !reflect.DeepEqual(got.Modules, want) {
		t.Errorf("WorkspaceOf(%s) with no toolchain on PATH = %+v, %v, want the modules %v", library, got, err, want)
	}
}

// An entry naming no path lists no module, as the toolchain reads it.
func TestReadWorkspaceListsNoModuleForAnEmptyEntry(t *testing.T) {
	dir := workspaceTree(t, "./library", `""`)
	got, err := ReadWorkspace(RootOf(dir), filepath.Join(dir, workspaceFileName))
	if want := []string{filepath.Join(dir, "library")}; err != nil || !reflect.DeepEqual(got.Modules, want) {
		t.Errorf("ReadWorkspace(a file listing an empty entry) = %v, %v, want %v", got.Modules, err, want)
	}
}

func TestWorkspaceOfStopsWhenTheRunIsCancelled(t *testing.T) {
	dir := workspaceTree(t, "./library")
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := WorkspaceOf(cancelled, RootOf(dir), filepath.Join(dir, "library")); !errors.Is(err, context.Canceled) {
		t.Errorf("WorkspaceOf(a cancelled run) = %v, want an error matching context.Canceled", err)
	}
}
