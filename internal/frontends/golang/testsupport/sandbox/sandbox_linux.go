package sandbox

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Mkfifo is [syscall.Mkfifo] inside a root.
func Mkfifo(path string, mode uint32) error {
	if err := inside(path, false); err != nil {
		return err
	}
	return syscall.Mkfifo(path, mode)
}

// Mknod is [syscall.Mknod] inside a root, of device number 0.
func Mknod(path string, mode uint32) error {
	if err := inside(path, false); err != nil {
		return err
	}
	return syscall.Mknod(path, mode, 0)
}

// ListenUnix is a Unix socket listener at path inside a root.
func ListenUnix(path string) (net.Listener, error) {
	if err := inside(path, false); err != nil {
		return nil, err
	}
	return (&net.ListenConfig{}).Listen(context.Background(), "unix", path)
}

// Fifo makes a named pipe at path inside a root, failing t where it cannot, and
// when t ends opens it for writing, so no reader stays blocked on it, and removes
// it.
func Fifo(t *testing.T, path string) {
	t.Helper()
	if err := inside(path, false); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatalf("Setup: make a named pipe at %s: %v", path, err)
	}
	t.Cleanup(func() {
		Unblock(path)
		_ = syscall.Unlink(path)
	})
}

// Socket makes a Unix socket at path inside a root, failing t where it cannot: an
// inode no listener holds, else one a listener holds until t ends. The listener
// binds at a short path and the socket is renamed to path, since a socket address
// holds at most 107 bytes and a test's own directories are longer.
func Socket(t *testing.T, path string) {
	t.Helper()
	err := Mknod(path, syscall.S_IFSOCK|0o600)
	if err == nil {
		return
	}
	short, shortErr := MkdirTemp("", "s")
	if shortErr != nil {
		t.Fatalf("Setup: make a Unix socket at %s: %v; make a directory to listen in: %v", path, err, shortErr)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	bound := filepath.Join(short, "s")
	listener, listenErr := ListenUnix(bound)
	if listenErr != nil {
		t.Fatalf("Setup: make a Unix socket at %s: %v; listen at %s: %v", path, err, bound, listenErr)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if renameErr := Rename(bound, path); renameErr != nil {
		t.Fatalf("Setup: make a Unix socket at %s: %v; move the one listening at %s there: %v", path, err, bound, renameErr)
	}
}

// Unblock opens the named pipe at path for writing without waiting and closes it
// again, which lets every reader blocked opening it go on and read nothing. A pipe
// no reader holds open refuses the writer, and then nothing waits on it.
func Unblock(path string) {
	if fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0); err == nil {
		_ = syscall.Close(fd)
	}
}
