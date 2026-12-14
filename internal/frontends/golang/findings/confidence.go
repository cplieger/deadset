package findings

import (
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// classify gives one finding its reachability class and its own confidence: the
// class capped by the kind's max_class, then lowered to possible where production
// code only tests use is its subject ([pass.capTestUsed]). The component cap is
// [pass.cohere]'s, once every finding of the pass is classified.
func (in *pass) classify(found *Finding, d *draft, row *vocab.Kind) {
	found.Class = vocab.Certain
	if !found.local && shapeOf(found.Symbol.Kind) == shapeDeclaration {
		found.Class = in.classOf(found.id)
		if d.unseen {
			found.Class = lower(found.Class, vocab.Possible)
		}
	}
	in.capNameLiteral(found)
	in.capFilled(found)
	found.Confidence = lower(found.Class, row.MaxClass)
	found.shared = found.Confidence
	in.capTestUsed(found, row, d.testRead)
}

// capTestUsed lowers a finding about production code only tests use to possible: a
// declaration of [liveness.Result.TestUsed], and a declaration of a package only
// tests reach that a write-only finding finds read only by test files, which the
// sweep holds live. Its class is lowered too unless it is a test of dead code, whose
// class is its own. The lowering is the finding's own: shared keeps the confidence
// without it.
func (in *pass) capTestUsed(found *Finding, row *vocab.Kind, testRead bool) {
	if found.id == "" || found.local {
		return
	}
	symbol := in.symbol(found.id)
	if !testRead || symbol == nil || !in.testReached(symbol) {
		return
	}
	if row.Code != vocab.TestOfDeadCode {
		found.Class = lower(found.Class, vocab.Possible)
	}
	found.Confidence = lower(found.Confidence, vocab.Possible)
}
