//go:build unix

package source_test

import (
	"os"
	"strings"
	"testing"

	"github.com/cplieger/deadset-spec/v8/vocab"
	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/rundir"
)

// A schema file whose path holds a C0 control ends the in-process reader as a
// process would end: exit 3 and one class line of the run failure
// unreportable-path naming the escaped path, with the bytes already at the
// report and facts paths left as they were.
func TestInProcessEndsAnUnreportablePathAsARunFailure(t *testing.T) {
	out, entry := inProcessRunOver(t, `{}`, map[string]string{"v1/ping.proto": pingProto, "v1/a\x01.proto": pingProto}, func(entry rundir.Entry) {
		writeFile(t, entry.Report(), []byte("left"))
		writeFile(t, entry.Facts(), []byte("left"))
	})
	failures := failure.Of(out.Err)
	if out.Exit != vocab.ExitFailure || len(failures) != 1 || failures[0].Class != vocab.RunUnreportablePath || !strings.Contains(failures[0].Detail, `v1/a\u{1}.proto`) {
		t.Fatalf("Produce = exit %d, %v; want exit %d and the run failure %s naming v1/a\\u{1}.proto", out.Exit, out.Err, vocab.ExitFailure, vocab.RunUnreportablePath)
	}
	for _, path := range []string{entry.Report(), entry.Facts()} {
		if held, _ := os.ReadFile(path); string(held) != "left" {
			t.Errorf("%s holds %q, want the bytes as they were", path, held)
		}
	}
}
