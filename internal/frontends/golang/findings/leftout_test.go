package findings

import (
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// leftOutAnswer is how one kind answers for a package the run leaves out that may
// name any export of the target ([pass.leftOutReaches]).
type leftOutAnswer int

const (
	// withheld: the kind decides from the call sites it sees, so it reports no
	// such export ([intrafunc.callersUnknown]).
	withheld leftOutAnswer = iota + 1

	// required: every module such a package imports stays required, which the
	// deps package and the command's left-out rows answer.
	required

	// unrelated: the kind decides from a function body, a declaration's own text,
	// the build matrix or a configuration document, which no caller changes.
	unrelated
)

// leftOutAnswers is every Go kind with an emitter and how it answers for a
// left-out package. A kind added to [emitters] has to say which; the core
// answers for every other kind from the classes the graph states.
var leftOutAnswers = map[vocab.Code]leftOutAnswer{
	vocab.UnusedResult:          withheld,
	vocab.UnusedDependency:      required,
	vocab.UnusedModuleDirective: required,
	vocab.UnusedParameter:       unrelated, // the body: no caller makes it read a parameter
	vocab.UnusedReceiver:        unrelated, // the body
	vocab.UnreachableStatement:  unrelated, // the body
	vocab.DeadStore:             unrelated, // the body
	vocab.UnreachableCase:       unrelated, // the body
	vocab.FileNeverBuilt:        unrelated, // the build matrix
}

func TestEveryKindSaysHowItAnswersForALeftOutPackage(t *testing.T) {
	t.Parallel()
	for code := range emitters {
		if leftOutAnswers[code] == 0 {
			t.Errorf("%s has an emitter and does not say how it answers for a package the run leaves out", code)
		}
	}
	for code := range leftOutAnswers {
		if _, wired := emitters[code]; !wired {
			t.Errorf("%s says how it answers for a left-out package and has no emitter", code)
		}
	}
}
