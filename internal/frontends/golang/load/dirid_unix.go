//go:build unix

package load

import (
	"io/fs"
	"syscall"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/exhaust"
)

// deviceOf is the device holding the entry at path, links followed, nil where Stat
// fails.
func deviceOf(path string) any {
	info, err := exhaust.Stat(path)
	if err != nil {
		return nil
	}
	return info.Sys().(*syscall.Stat_t).Dev //nolint:errcheck // a unix Stat always carries *syscall.Stat_t
}

// idOf is the dirID of the directory whose Stat, following links, gave info.
func idOf(info fs.FileInfo) dirID {
	st := info.Sys().(*syscall.Stat_t) //nolint:errcheck // a unix Stat always carries *syscall.Stat_t
	return dirID{dev: st.Dev, ino: st.Ino}
}
