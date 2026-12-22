package config_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/config"
)

// isRefusal reports whether err is a configuration the product refuses.
func isRefusal(err error) bool {
	_, refused := errors.AsType[*config.Error](err)
	return refused
}

// writeFile writes one file below dir.
func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("Setup: write %s: %v", path, err)
	}
	return path
}

// The repository configuration is read from the target root where it exists and is
// absent otherwise; a central configuration is read from where the invocation names
// it and must exist there.
func TestReadDocuments(t *testing.T) {
	t.Parallel()

	target, elsewhere := t.TempDir(), t.TempDir()
	repository := []byte(`{"target": {"kind": "library"}}`)
	writeFile(t, target, config.RepositoryFile, repository)
	central := writeFile(t, elsewhere, "central.json", []byte(`{}`))

	repo, centralDocument, err := config.ReadDocuments(t.Context(), target, central)
	if err != nil {
		t.Fatalf("ReadDocuments(%s, %s) = error %v", target, central, err)
	}
	if want := filepath.Join(target, config.RepositoryFile); repo.Path != want || !bytes.Equal(repo.Data, repository) {
		t.Errorf("ReadDocuments(%s) repository = %s holding %q, want %s holding %q", target, repo.Path, repo.Data, want, repository)
	}
	if centralDocument.Path != central || string(centralDocument.Data) != "{}" {
		t.Errorf("ReadDocuments(%s) central = %s holding %q, want %s holding {}", central, centralDocument.Path, centralDocument.Data, central)
	}

	repo, centralDocument, err = config.ReadDocuments(t.Context(), elsewhere, "")
	if err != nil {
		t.Fatalf("ReadDocuments(a root with no repository configuration) = error %v", err)
	}
	if repo.Data != nil || repo.Path != filepath.Join(elsewhere, config.RepositoryFile) ||
		centralDocument.Path != "" || centralDocument.Data != nil {
		t.Errorf("ReadDocuments(a root with no repository configuration) = %+v and %+v, want an absent repository configuration and no central one",
			repo, centralDocument)
	}

	if _, _, err := config.ReadDocuments(t.Context(), target, filepath.Join(elsewhere, "missing.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadDocuments(a central configuration that does not exist) = error %v, want one wrapping fs.ErrNotExist", err)
	}
}

// An unreadable configuration's error names its file exactly once, as the
// invocation spelled it, and still wraps the reason.
func TestReadDocuments_namesTheUnreadableFileOnce(t *testing.T) {
	t.Parallel()

	const central = "./missing-central.json"
	_, _, err := config.ReadDocuments(t.Context(), t.TempDir(), central)
	if !errors.Is(err, fs.ErrNotExist) || strings.Count(err.Error(), "missing-central.json") != 1 || !strings.Contains(err.Error(), central) {
		t.Errorf("ReadDocuments(central %s, absent) = error %v, want one that wraps fs.ErrNotExist and names %s once", central, err, central)
	}

	target := t.TempDir()
	if err := os.Mkdir(filepath.Join(target, config.RepositoryFile), 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_, _, err = config.ReadDocuments(t.Context(), target, "")
	if err == nil || strings.Count(err.Error(), config.RepositoryFile) != 1 || !strings.Contains(err.Error(), filepath.Join(target, config.RepositoryFile)) {
		t.Errorf("ReadDocuments(a repository configuration that is a directory) = error %v, want one that names %s once", err, filepath.Join(target, config.RepositoryFile))
	}
}

// The repository and the central configuration are each read at the
// Contract's bound of 16 MiB and refused one byte above it, naming the bound.
func TestReadDocuments_holdsEachConfigurationToTheContractsBound(t *testing.T) {
	t.Parallel()

	const documentCap = 16 << 20
	padded := func(size int) []byte { return append(append([]byte("{"), bytes.Repeat([]byte(" "), size-2)...), '}') }
	for _, size := range []int{documentCap, documentCap + 1} {
		for _, central := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d bytes, central %t", size, central), func(t *testing.T) {
				t.Parallel()

				target, named := t.TempDir(), ""
				if central {
					named = writeFile(t, t.TempDir(), "central.json", padded(size))
				} else {
					writeFile(t, target, config.RepositoryFile, padded(size))
				}
				repo, centralDocument, err := config.ReadDocuments(t.Context(), target, named)
				read := len(repo.Data) + len(centralDocument.Data)
				switch {
				case size == documentCap && (err != nil || read != size):
					t.Errorf("ReadDocuments = %d bytes, error %v, want %d bytes", read, err, size)
				case size > documentCap && (!isRefusal(err) || !strings.Contains(err.Error(), "16777216 bytes")):
					t.Errorf("ReadDocuments = error %v, want a *config.Error naming the bound of 16777216 bytes", err)
				}
			})
		}
	}
}

// The repository configuration is read inside the target root alone: a
// symbolic link leading out of it and a file that is not a regular one are not
// read, and a link inside it is.
func TestReadDocuments_readsTheRepositoryConfigurationInsideTheTarget(t *testing.T) {
	t.Parallel()

	repository := []byte(`{"target": {"kind": "library"}}`)
	cases := []struct {
		setup func(t *testing.T, target string)
		name  string
		reads bool
	}{
		{name: "link-out-of-the-target", setup: func(t *testing.T, target string) {
			outside := writeFile(t, t.TempDir(), "deadset.json", repository)
			link(t, outside, filepath.Join(target, config.RepositoryFile))
		}},
		{name: "link-to-an-endless-device", setup: func(t *testing.T, target string) {
			link(t, "/dev/zero", filepath.Join(target, config.RepositoryFile))
		}},
		{name: "named-pipe", setup: func(t *testing.T, target string) {
			mkfifo(t, filepath.Join(target, config.RepositoryFile))
		}},
		{name: "link-inside-the-target", reads: true, setup: func(t *testing.T, target string) {
			writeFile(t, target, "shared.json", repository)
			link(t, "shared.json", filepath.Join(target, config.RepositoryFile))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			target := t.TempDir()
			c.setup(t, target)
			repo, _, err := config.ReadDocuments(t.Context(), target, "")
			switch {
			case c.reads && (err != nil || !bytes.Equal(repo.Data, repository)):
				t.Errorf("ReadDocuments(%s) = %q, error %v, want %q", c.name, repo.Data, err, repository)
			case !c.reads && (err == nil || repo.Data != nil):
				t.Errorf("ReadDocuments(%s) = %q, error %v, want an error and nothing read", c.name, repo.Data, err)
			}
		})
	}
}

// link makes name a symbolic link to target.
func link(t *testing.T, target, name string) {
	t.Helper()

	if err := os.Symlink(target, name); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// makeFifo makes a named pipe where the file system holds one, Unix's.
var makeFifo func(path string, mode uint32) error

// mkfifo makes a named pipe at path, and skips the case where no file system
// the test runs on holds one.
func mkfifo(t *testing.T, path string) {
	t.Helper()
	if makeFifo == nil {
		t.Skip("a named pipe needs a Unix file system")
	}
	if err := makeFifo(path, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}
