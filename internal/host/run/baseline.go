package run

import (
	"bytes"
	"errors"
	"fmt"
	"os"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/host/suppress"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// writeBaseline writes the baseline as one transaction: the rows of the
// private fixpoint over the core, which reads the ignore records and never
// the report the run publishes, beside every row of the document the run
// does not read, re-read under the lock.
func (s *solved) writeBaseline() error {
	rounds := &suppress.Rounds{Core: s.base, Withhold: s.withhold, Allows: func(code vocab.Code) bool { return s.allows(string(code)) }, Rooted: s.dials.Gated, Ignore: s.ignore}
	rows, err := rounds.Rows()
	if err != nil {
		return failureOf(err)
	}
	dir, err := os.OpenRoot(s.req.Root)
	if err != nil {
		return failure.Wrap(vocab.RunUnwrittenOutput, fmt.Errorf("write %s: %w", suppress.BaselineFileName, err))
	}
	defer func() { _ = dir.Close() }()
	inScope := s.inScope()
	err = suppress.Replace(dir, suppress.BaselineFileName, s.baseline, func(read suppress.Read) ([]byte, error) {
		var others []suppress.Entry
		if read.Exists {
			entries, readErr := suppress.ReadBaseline(read.Data)
			if readErr != nil {
				return nil, readErr
			}
			others = suppress.OutOfScope(entries, inScope)
		}
		var out bytes.Buffer
		written := suppress.WriteBaseline(&out, rows, suppress.Provenance{Analyzer: Product, Version: s.req.Version}, others)
		return out.Bytes(), written
	})
	switch {
	case errors.Is(err, suppress.ErrConflict):
		return failure.Wrap(vocab.RunBaselineConflict, err)
	case errors.Is(err, suppress.ErrMalformed):
		return err
	case err != nil:
		return failure.Wrap(vocab.RunUnwrittenOutput, fmt.Errorf("write %s: %w", suppress.BaselineFileName, err))
	}
	return nil
}
