package load

import (
	"errors"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/failure"
)

// failuresOf is the failures err holds, or one zero failure where it holds
// none, so a row reads its first class whatever err is.
func failuresOf(err error) []failure.Failure {
	if e, ok := errors.AsType[*failure.Error](err); ok && len(e.Failures) > 0 {
		return e.Failures
	}
	return []failure.Failure{{}}
}
