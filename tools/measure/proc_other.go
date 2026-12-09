//go:build !unix

// This file builds the package on non-unix GOOS for ci's cross-platform vet; deadset runs on Linux only.

package main

import (
	"os"
	"os/exec"
)

// killGroup leaves cmd's default cancellation in place: process groups are a
// Unix facility.
func killGroup(*exec.Cmd) {}

// peakRSS reports no memory figure where the platform gives no rusage.
func peakRSS(*os.ProcessState) (int64, bool) { return 0, false }

// sampleTree reports no process-tree figure: the platform has no /proc.
func sampleTree(_ int, done <-chan struct{}, peak chan<- int64) {
	<-done
	peak <- 0
}
