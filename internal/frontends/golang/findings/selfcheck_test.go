package findings

import (
	"errors"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

func TestCheckMessageRefusesANameATextLineCannotCarry(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"a\nb", "a\r\nb", "a: b", "1 of 1 ([len(`a\n\tb`)]int)"} {
		found := &Finding{Code: vocab.UnusedResult, Symbol: Subject{Name: name}, Message: "result " + name + " of function f is discarded"}
		if err := checkMessage(found); !errors.Is(err, errEmitter) {
			t.Errorf("checkMessage(name %q) = %v, want an errEmitter refusal", name, err)
		}
	}
}

// position is one rendered site, spelled the way a reader returns it.
