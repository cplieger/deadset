//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// killGroup runs cmd in its own process group and makes cancelling it kill
// the whole group, so a timed-out analyzer takes its child processes with it.
func killGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// peakRSS reports the finished process's peak resident memory as the kernel
// records it (KiB on Linux).
func peakRSS(state *os.ProcessState) (int64, bool) {
	if state == nil {
		return 0, false
	}
	usage, ok := state.SysUsage().(*syscall.Rusage)
	if !ok {
		return 0, false
	}
	return int64(usage.Maxrss), true //nolint:unconvert // int32 on linux/386
}

// sampleTree sends, once done closes, the largest sum of resident memory in
// KiB that the process pid and its descendants held at one sampling, read
// from /proc every 250 milliseconds. A descendant whose parent exited before
// a sampling is reparented away from the tree and not counted.
func sampleTree(pid int, done <-chan struct{}, peak chan<- int64) {
	var most int64
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		most = max(most, treeRSS("/proc", pid))
		select {
		case <-done:
			peak <- most
			return
		case <-tick.C:
		}
	}
}

// treeRSS sums the resident memory in KiB of the process root under proc and
// of every process whose chain of parents reaches it.
func treeRSS(proc string, root int) int64 {
	stats, err := filepath.Glob(filepath.Join(proc, "[0-9]*", "stat"))
	if err != nil {
		return 0
	}
	parent, rss := map[int]int{}, map[int]int64{}
	for _, path := range stats {
		if pid, ppid, kib, ok := readStat(path); ok {
			parent[pid], rss[pid] = ppid, kib
		}
	}
	var sum int64
	for pid, held := range rss {
		if descends(pid, root, parent) {
			sum += held
		}
	}
	return sum
}

// readStat reads one /proc/<pid>/stat: the pid, its parent's and its resident
// memory in KiB.
func readStat(path string) (pid, ppid int, kib int64, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, 0, false
	}
	pid, err = strconv.Atoi(filepath.Base(filepath.Dir(path)))
	// The fields after the command name, which can hold spaces and
	// parentheses: state is the first, ppid the second, rss (pages) the 22nd.
	fields := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
	if err != nil || len(fields) < 22 {
		return 0, 0, 0, false
	}
	ppid, err = strconv.Atoi(fields[1])
	if err != nil {
		return 0, 0, 0, false
	}
	pages, err := strconv.ParseInt(fields[21], 10, 64)
	if err != nil {
		return 0, 0, 0, false
	}
	return pid, ppid, pages * int64(os.Getpagesize()) / 1024, true
}

// descends reports whether root is pid or one of its ancestors in parent,
// stopping at a pid parent does not hold or after as many steps as it holds.
func descends(pid, root int, parent map[int]int) bool {
	for at, seen := pid, 0; seen <= len(parent); at, seen = parent[at], seen+1 {
		if at == root {
			return true
		}
		if _, known := parent[at]; !known {
			return false
		}
	}
	return false
}
