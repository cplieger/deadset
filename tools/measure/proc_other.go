//go:build !unix

package main

import (
	"os"
	"os/exec"
)

// killGroup leaves cmd's default cancellation in place: process groups are a
// Unix facility, and the measurement host is Linux.
func killGroup(*exec.Cmd) {}

// peakRSS reports no memory figure where the platform gives no rusage.
func peakRSS(*os.ProcessState) (int64, bool) { return 0, false }

// sampleTree reports no tree figure where there is no process group to read.
func sampleTree(_ int, done <-chan struct{}, peak chan<- int64) {
	<-done
	peak <- 0
}
