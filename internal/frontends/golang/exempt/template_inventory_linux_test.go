package exempt

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/exhaust"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/deadline"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// TestTemplateFilesOpensNoPipeOrDevice pins that a template file a parse names is
// read only where it is a regular file: a named pipe or a link to a device leaves
// the inventory incomplete, and the read returns at once.
func TestTemplateFilesOpensNoPipeOrDevice(t *testing.T) {
	t.Parallel()
	deadline.Row(t, time.Minute, "it opened what is no regular file", func(t *testing.T) {
		dir := sandbox.Dir(t)
		pipe := filepath.Join(dir, "page.tmpl")
		sandbox.Fifo(t, pipe)
		device := filepath.Join(dir, "zero.tmpl")
		if err := sandbox.Symlink("/dev/zero", device); err != nil {
			t.Fatalf("Setup: link %s to /dev/zero: %v", device, err)
		}
		for _, path := range []string{pipe, device} {
			inv := &templateSet{complete: true}
			inv.files("text/template", []string{path}, "", false)
			if inv.complete {
				t.Errorf("files(%s) left the inventory complete, want it incomplete", filepath.Base(path))
			}
		}
	})
}

// A file beside the templates that is larger than a source may be leaves the
// inventory incomplete and ends no run: an asset a pattern names is no template.
func TestTemplateFilesReadsNoFilePastTheLimit(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "data.wasm")
	if err := errors.Join(os.WriteFile(path, nil, 0o600), os.Truncate(path, vocab.SourceMaxBytes+1)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	mark := exhaust.Mark()
	inv := &templateSet{complete: true}
	inv.files("text/template", []string{path}, "", false)
	if inv.complete {
		t.Error("files(a file past the limit) left the inventory complete, want it incomplete")
	}
	if err := exhaust.Since(mark); err != nil {
		t.Errorf("Since(the read) = %v, want nothing recorded", err)
	}
}
