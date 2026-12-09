//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Every descendant of the root counts, in its group or another, and no other
// process does.
func TestTreeRSSSumsEveryDescendant(t *testing.T) {
	proc := t.TempDir()
	write := func(pid, stat string) {
		t.Helper()
		dir := filepath.Join(proc, pid)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Fields after the name: state ppid pgrp, 18 more, then rss in pages.
	fields := func(ppid, pgrp, rss string) string {
		return "S " + ppid + " " + pgrp + " 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 " + rss + " 0 0\n"
	}
	write("10", "10 (deadset) "+fields("1", "10", "100"))
	write("11", "11 (node (worker) x) "+fields("10", "10", "50"))
	write("12", "12 (go) "+fields("11", "12", "7"))
	write("13", "13 (other) "+fields("1", "10", "1000"))
	write("14", "14 (short)")
	write("15", "15 (loop) "+fields("16", "15", "3"))
	write("16", "16 (loop) "+fields("15", "15", "3"))
	page := int64(os.Getpagesize()) / 1024
	if got, want := treeRSS(proc, 10), 157*page; got != want {
		t.Fatalf("treeRSS = %d KiB, want %d", got, want)
	}
}
