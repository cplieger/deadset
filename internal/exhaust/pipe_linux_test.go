package exhaust

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/cplieger/go/filesafe"
)

// A pipe under a source's name is refused at once: its open would wait for a
// writer.
func TestAPipeIsRefusedWithoutWaiting(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pipe.go")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if _, err := ReadFile(path); !errors.Is(err, filesafe.ErrNotRegular) {
		t.Errorf("ReadFile(a pipe) = %v, want ErrNotRegular", err)
	}
	if _, err := OpenFile(path); !errors.Is(err, filesafe.ErrNotRegular) {
		t.Errorf("OpenFile(a pipe) = %v, want ErrNotRegular", err)
	}
}
