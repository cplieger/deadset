package exempt

import (
	"fmt"
	"os"
	"runtime"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport"
)

// TestMain runs the package's tests, most of which wait on the go command a load
// starts, [testsupport.WaitOnTheToolchain] many at once.
//
// On Windows, where deadset is not supported, it runs none of this package's tests.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		fmt.Println("skip: this package's tests run on Linux and macOS")
		os.Exit(0)
	}
	if err := testsupport.WaitOnTheToolchain(); err != nil {
		fmt.Fprintf(os.Stderr, "set the test parallelism: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
