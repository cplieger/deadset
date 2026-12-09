package gomod_test

import (
	"fmt"
	"os"
	"runtime"
	"testing"
)

// TestMain runs none of this package's tests on Windows, where deadset is not
// supported: they read Unix paths, links and modes.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		fmt.Println("skip: this package's tests run on Linux and macOS")
		os.Exit(0)
	}
	os.Exit(m.Run())
}
