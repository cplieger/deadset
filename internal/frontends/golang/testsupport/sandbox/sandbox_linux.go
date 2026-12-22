package sandbox

import (
	"fmt"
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

// ProcElsewhere is nil where /proc is a directory on another device than dir, as
// the procfs mount of a Linux host is, so that a link from dir into /proc leaves
// dir's device. A test of such a link checks it first: where /proc is absent, the
// link names nothing, and a test that expects the link to be ignored passes for
// that reason alone.
func ProcElsewhere(dir string) error {
	var proc, tree syscall.Stat_t
	if err := syscall.Stat(dir, &tree); err != nil {
		return fmt.Errorf("stat %s: %w", dir, err)
	}
	if err := syscall.Stat("/proc", &proc); err != nil {
		return fmt.Errorf("stat /proc: %w", err)
	}
	if tree.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return fmt.Errorf("%s (mode %#o) is no directory", dir, tree.Mode)
	}
	if proc.Mode&syscall.S_IFMT != syscall.S_IFDIR || proc.Dev == tree.Dev {
		return fmt.Errorf("/proc (mode %#o, device %d) is no directory on another device than %s (device %d), as a procfs mount is",
			proc.Mode, proc.Dev, dir, tree.Dev)
	}
	return nil
}

// Unblock opens the named pipe at path for writing without waiting and closes it
// again, which lets every reader blocked opening it go on and read nothing. A pipe
// no reader holds open refuses the writer, and then nothing waits on it.
func Unblock(path string) {
	if fd, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0); err == nil {
		_ = syscall.Close(fd)
	}
}
