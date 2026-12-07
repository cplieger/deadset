//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGroupRSSSumsOnlyTheGroupsProcesses(t *testing.T) {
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
	fields := func(pgrp, rss string) string {
		return "S 1 " + pgrp + " 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 " + rss + " 0 0\n"
	}
	write("10", "10 (deadset) "+fields("10", "100"))
	write("11", "11 (node (worker) x) "+fields("10", "50"))
	write("12", "12 (other) "+fields("12", "1000"))
	write("13", "13 (short)")
	page := int64(os.Getpagesize()) / 1024
	if got, want := groupRSS(proc, 10), 150*page; got != want {
		t.Fatalf("groupRSS = %d KiB, want %d", got, want)
	}
}
