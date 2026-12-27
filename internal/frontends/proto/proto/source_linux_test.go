package proto

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/cplieger/go/filesafe"
)

// A pipe under a schema file's name is refused at once: its open would wait
// for a writer.
func TestReadSourceRefusesAPipeWithoutWaiting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.proto"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if _, err := ReadSource(os.DirFS(dir), "pipe.proto"); !errors.Is(err, filesafe.ErrNotRegular) {
		t.Errorf("ReadSource(a pipe) = %v, want ErrNotRegular", err)
	}
}
