//go:build !unix

// This file builds the package on non-unix GOOS for ci's cross-platform vet; deadset runs on Linux only.

package load

import "io/fs"

// deviceOf is nil: this platform names no device, so every entry shares one.
func deviceOf(string) any { return nil }

// idOf is the dirID of the directory whose Stat gave info, by its name and
// modification time: the platform reports no device and inode.
func idOf(info fs.FileInfo) dirID { return dirID{dev: info.Name(), ino: info.ModTime().UnixNano()} }
