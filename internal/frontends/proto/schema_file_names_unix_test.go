//go:build unix

package schema

import (
	"slices"
	"strings"
	"testing"
)

// schemaFileClasses is one schema file name per class of character a reference
// spells apart: a C0 control, a C1 control, a bidirectional control, the line
// separator, a space, % and #. A file system on unix admits every one.
var schemaFileClasses = []struct {
	label string
	name  string
}{
	{"c0-control", "a\x1bb.proto"},
	{"c1-control", "a\u009bb.proto"},
	{"bidi-control", "safe\u202e.proto"},
	{"line-separator", "a\u2028b.proto"},
	{"space", "a b.proto"},
	{"percent", "a%b.proto"},
	{"number-sign", "a#b.proto"},
}

// schemaFileMarks is the marks the reading's graph writes over the tree of
// [TestASchemaFileNameOfEveryClassIsReadAsTheFileNamesIt], with FILE standing
// for the file whose name holds the class's character.
var schemaFileMarks = []string{
	`DS1801 FILE:4 "" "bound to nothing" [] false`,
	`DS1802 FILE:7 "" "" [] false`,
}

// A schema file whose name holds any class of character the reference grammar
// spells apart is read, and the graph names it as the file system does, with
// the same marks whatever the class. Whether a report may name a C0 control is
// the report's path form, which the host applies.
func TestASchemaFileNameOfEveryClassIsReadAsTheFileNamesIt(t *testing.T) {
	for _, class := range schemaFileClasses {
		t.Run(class.label, func(t *testing.T) {
			r := readTree(t, map[string]string{
				"plain.proto": "syntax = \"proto3\";\npackage v1;\n\nmessage Kept {}\n",
				class.name: "syntax = \"proto3\";\npackage v1;\n\n// deadset:ignore DS1801 -- bound to nothing\n\n" +
					"message Hidden {\n  int32 n = 1; // deadset:ignore DS1802\n}\n",
			}, settings{})
			want := make([]string, len(schemaFileMarks))
			for i, line := range schemaFileMarks {
				want[i] = strings.Replace(line, "FILE", class.name, 1)
			}
			if got := marks(t, r); !slices.Equal(got, want) {
				t.Errorf("the graph holds the marks\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}
