package schema

import "testing"

// escapePath spells each character the report's path form refuses as \u{H},
// NUL included, and leaves C1 and bidirectional controls as they are.
func TestEscapePathSpellsEachC0AndDELCharacter(t *testing.T) {
	for in, want := range map[string]string{
		"a\x00b":          `a\u{0}b`,
		"\x01/main.proto": `\u{1}/main.proto`,
		"tab\there":       `tab\u{9}here`,
		"a\x7f.proto":     `a\u{7F}.proto`,
		"c1\u0085.proto":  "c1\u0085.proto",
		"bidi\u202e":      "bidi\u202e",
		"plain/a.proto":   "plain/a.proto",
	} {
		if got := escapePath(in); got != want {
			t.Errorf("escapePath(%q) = %q, want %q", in, got, want)
		}
	}
}
