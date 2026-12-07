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
// KiB that the processes of group pgid held at one sampling, read from /proc
// every 250 milliseconds. The command runs as its own group (killGroup), so
// the group is its process tree; a child that leaves the group is not counted.
func sampleTree(pgid int, done <-chan struct{}, peak chan<- int64) {
	var most int64
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		most = max(most, groupRSS("/proc", pgid))
		select {
		case <-done:
			peak <- most
			return
		case <-tick.C:
		}
	}
}

// groupRSS sums the resident memory in KiB of every process under proc whose
// stat names process group pgid.
func groupRSS(proc string, pgid int) int64 {
	stats, err := filepath.Glob(filepath.Join(proc, "[0-9]*", "stat"))
	if err != nil {
		return 0
	}
	var sum int64
	for _, path := range stats {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// The fields after the command name, which can hold spaces and
		// parentheses: state is the first, pgrp the third, rss (pages) the 22nd.
		fields := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
		if len(fields) < 22 || fields[2] != strconv.Itoa(pgid) {
			continue
		}
		pages, err := strconv.ParseInt(fields[21], 10, 64)
		if err == nil {
			sum += pages * int64(os.Getpagesize()) / 1024
		}
	}
	return sum
}
