package run

import (
	"errors"
	"io/fs"
	"syscall"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/exhaust"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/failure"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// A stage that answered while the machine refused the run a resource ends with
// the run failure unreadable-source, naming the refusal, whatever it answered;
// one with no refusal since the run's mark keeps its own answer.
func TestAStageEndsWithUnreadableSourceAfterARefusal(t *testing.T) {
	own := errors.New("the stage's own failure")
	mark := exhaust.Mark()
	if err := refused(mark, own); err != own {
		t.Fatalf("refused(the mark, err) with no refusal = %v, want err", err)
	}
	exhaust.Record(&fs.PathError{Op: "open", Path: "main.go", Err: syscall.EMFILE})
	for _, answered := range []error{nil, own} {
		err := refused(mark, answered)
		classed, ok := errors.AsType[*failure.Error](err)
		if !ok || classed.Failures[0].Class != vocab.RunUnreadableSource || !errors.Is(err, syscall.EMFILE) {
			t.Errorf("refused(the mark, %v) after a refusal = %v, want the run failure %s wrapping it", answered, err, vocab.RunUnreadableSource)
		}
	}
	if err := refused(exhaust.Mark(), nil); err != nil {
		t.Errorf("refused(a later mark, nil) = %v, want nil", err)
	}
}
