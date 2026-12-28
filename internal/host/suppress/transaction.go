package suppress

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"

	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

// ErrConflict is a baseline write that found the document changed on disk
// since the run read it, recomputed once against the change, and found it
// changed again: run-group class baseline-conflict.
var ErrConflict = errors.New("suppress: the baseline changed while it was written")

// Read is a document as the run read it: its bytes, and whether it existed.
type Read struct {
	Data   []byte
	Exists bool
}

// ReadDocument reads name in dir, absent being no error.
func ReadDocument(dir *os.Root, name string) (Read, error) {
	data, err := filesafe.ReadBoundedInRoot(context.Background(), dir, name, vocab.DocumentMaxBytes)
	if errors.Is(err, fs.ErrNotExist) {
		return Read{}, nil
	}
	if err != nil {
		return Read{}, err
	}
	return Read{Data: data, Exists: true}, nil
}

// Replace writes the baseline as one transaction: compute gives the document
// from what the run read; under an advisory lock on dir, the file is read
// again and, when it equals what compute read, replaced by a temporary file in
// dir renamed over it. When it changed, compute runs once more against the
// change, and a second change is [ErrConflict], the document left as found.
func Replace(dir *os.Root, name string, read Read, compute func(read Read) ([]byte, error)) error {
	for range 2 {
		out, err := compute(read)
		if err != nil {
			return err
		}
		now, replaced, err := replaceIf(dir, name, read, out)
		if err != nil || replaced {
			return err
		}
		read = now
	}
	return fmt.Errorf("%w: %s", ErrConflict, name)
}

// replaceIf replaces name by out when it still reads as read, and returns
// what it read otherwise.
func replaceIf(dir *os.Root, name string, read Read, out []byte) (Read, bool, error) {
	unlock, err := lock(dir)
	if err != nil {
		return Read{}, false, err
	}
	defer unlock()
	now, err := ReadDocument(dir, name)
	if err != nil {
		return Read{}, false, err
	}
	if now.Exists != read.Exists || !bytes.Equal(now.Data, read.Data) {
		return now, false, nil
	}
	return now, true, writeAtomically(dir, name, out)
}

// lock takes an exclusive advisory lock on dir, held until unlock.
func lock(dir *os.Root) (unlock func(), err error) {
	d, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(d.Fd()), syscall.LOCK_EX); err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("suppress: lock %s: %w", dir.Name(), err)
	}
	return func() {
		_ = syscall.Flock(int(d.Fd()), syscall.LOCK_UN)
		_ = d.Close()
	}, nil
}

// writeAtomically writes out to a new temporary file in dir, syncs it and
// renames it over name, removing it on any failure.
func writeAtomically(dir *os.Root, name string, out []byte) error {
	var suffix [8]byte
	_, _ = rand.Read(suffix[:])
	tmp := "." + name + "." + hex.EncodeToString(suffix[:]) + ".tmp"
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(out)
	err = errors.Join(err, f.Sync(), f.Close())
	if err == nil {
		err = dir.Rename(tmp, name)
	}
	if err != nil {
		_ = dir.Remove(tmp)
		return fmt.Errorf("suppress: write %s: %w", name, err)
	}
	return nil
}
