package failure

import (
	"errors"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

func TestSetupNamesAWrappedSetupFailure(t *testing.T) {
	wrapped := errors.Join(errors.New("context"), Wrap(vocab.SetupUnreadableDocument, errors.New("deadset-ignore.json cannot be read")))
	if !Setup(wrapped) {
		t.Error("Setup(a wrapped setup failure) = false, want true")
	}
	if Setup(New(vocab.RunUnwrittenOutput, "x")) {
		t.Error("Setup(a run failure) = true, want false")
	}
}
