package load

import (
	"errors"
	"go/token"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/exhaust"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
	"golang.org/x/tools/go/packages"
)

// A program file the machine refuses, where its build constraint is read and
// where it is parsed, is a recorded refusal that ends the run: dropped as no
// program, it would leave dead the library function only it calls. Not
// parallel, since a refusal ends every analysis running in the process.
func TestARefusedProgramFileIsARecordedRefusal(t *testing.T) {
	root, err := filepath.EvalSymlinks(sandbox.Dir(t))
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	program := filepath.Join(root, "tool.go")
	if err := sandbox.WriteFile(program, []byte("//go:build ignore\n\npackage main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	c := &Configuration{OS: runtime.GOOS, Arch: runtime.GOARCH}
	t.Cleanup(exhaust.Refuse(program))
	refusedHere := func(read string, mark uint64) {
		t.Helper()
		if err := exhaust.Since(mark); !errors.Is(err, syscall.EMFILE) || !strings.Contains(err.Error(), program) {
			t.Errorf("%s of a refused program file recorded %v, want the refusal of %s", read, err, program)
		}
	}

	mark := exhaust.Mark()
	main := &packages.Package{Module: &packages.Module{Main: true}, IgnoredFiles: []string{program}}
	programPaths([]*packages.Package{main}, c)
	refusedHere("reading the build constraint", mark)

	mark = exhaust.Mark()
	checkProgramFiles(t.Context(), token.NewFileSet(), scope.RootOf(root), unitDir{dir: root}, nil, c, []string{program})
	refusedHere("parsing", mark)
}
