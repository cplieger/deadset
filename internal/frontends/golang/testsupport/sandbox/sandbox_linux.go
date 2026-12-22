package sandbox

import (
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

// Socket makes a Unix socket inode no listener holds at path inside a root,
// failing t where it cannot, an existing entry at path included.
func Socket(t *testing.T, path string) {
	t.Helper()
	if err := Mknod(path, syscall.S_IFSOCK|0o600); err != nil {
		t.Fatalf("Setup: make a Unix socket at %s: %v", path, err)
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
