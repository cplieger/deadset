package config

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

// readError reduces a cause that is itself a path error to its reason, so the
// file is named once, and keeps a wrapper's text around a path error it holds.
func TestReadError_reducesOnlyATopLevelPathError(t *testing.T) {
	t.Parallel()

	reason := fs.ErrPermission
	top := readError("deadset.json", &fs.PathError{Op: "open", Path: "deadset.json", Err: reason})
	if want := "read the configuration deadset.json: " + reason.Error(); !errors.Is(top, reason) || top.Error() != want {
		t.Errorf("readError(a path error) = %v, want %q, wrapping %v", top, want, reason)
	}

	sentinel := errors.New("a sentinel the wrapper holds")
	held := readError("deadset.json", fmt.Errorf("%w: the scope root: %w", sentinel, &fs.PathError{Op: "openat", Path: "/target", Err: reason}))
	want := "read the configuration deadset.json: " + sentinel.Error() + ": the scope root: openat /target: " + reason.Error()
	if !errors.Is(held, sentinel) || !errors.Is(held, reason) || held.Error() != want {
		t.Errorf("readError(a wrapped path error) = %v, want %q, wrapping the wrapper's sentinel and %v", held, want, reason)
	}
}
