//go:build unix

package schema

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset-spec/v8/report"
	"github.com/cplieger/deadset-spec/v8/vocab"
)

// schemaFileClasses is one schema file name per class of character a reference
// spells apart: a C0 control, a C1 control, a bidirectional control, the line
// separator, a space, % and #. A report path holds each as the file name does,
// and the report's path form refuses only a C0 control or DEL. A file system on
// unix admits every one. A name the path form refuses ends the reading as the
// run failure unreportable-path naming it as escaped.
var schemaFileClasses = []struct {
	label   string
	name    string
	escaped string
}{
	{"c0-control", "a\x1bb.proto", `a\u{1B}b.proto`},
	{"delete", "a\x7fb.proto", `a\u{7F}b.proto`},
	{"c1-control", "a\u009bb.proto", ""},
	{"bidi-control", "safe\u202e.proto", ""},
	{"line-separator", "a\u2028b.proto", ""},
	{"space", "a b.proto", ""},
	{"percent", "a%b.proto", ""},
	{"number-sign", "a#b.proto", ""},
}

// schemaFileFindings is the report's findings over the tree of
// [TestASchemaFileNameOfEveryClassIsReportedAsTheFileNamesIt] and its stale
// suppressions, as code and position, with FILE standing for the file whose name
// holds the class's character.
var schemaFileFindings = []string{"DS9001 FILE:7", "stale DS1801 FILE:4"}

// A schema file whose name holds any class of character the reference grammar
// spells apart is read, and the report names it as the file system does, with the
// same findings whatever the class; a name holding a C0 control or DEL ends the
// reading as unreportable-path, with no report.
func TestASchemaFileNameOfEveryClassIsReportedAsTheFileNamesIt(t *testing.T) {
	for _, class := range schemaFileClasses {
		t.Run(class.label, func(t *testing.T) {
			r, err := readTreeOrError(t, map[string]string{
				"plain.proto": "syntax = \"proto3\";\npackage v1;\n\nmessage Kept {}\n",
				class.name: "syntax = \"proto3\";\npackage v1;\n\n// deadset:ignore DS1801 -- bound to nothing\n\n" +
					"message Hidden {\n  int32 n = 1; // deadset:ignore DS1802\n}\n",
			}, Settings{})
			if class.escaped != "" {
				wantUnreportable(t, r, err, class.escaped)
				return
			}
			if err != nil {
				t.Fatalf("Read = %v", err)
			}
			if err := report.Validate(r.Report); err != nil {
				t.Fatalf("the report is invalid: %v", err)
			}
			got := make([]string, len(r.Report.Findings))
			for i := range r.Report.Findings {
				f := &r.Report.Findings[i]
				got[i] = fmt.Sprintf("%s %s:%d", f.Code, f.Position.Path, f.Position.Line)
			}
			for i := range r.Report.StaleSuppressions {
				s := &r.Report.StaleSuppressions[i]
				got = append(got, fmt.Sprintf("stale %s %s:%d", s.Entry.Code, s.Position.Path, s.Position.Line))
			}
			want := make([]string, len(schemaFileFindings))
			for i, line := range schemaFileFindings {
				want[i] = strings.ReplaceAll(line, "FILE", class.name)
			}
			if !slices.Equal(got, want) {
				t.Errorf("the report holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// wantUnreportable holds a reading to the run failure unreportable-path naming
// exactly the escaped paths, and no result.
func wantUnreportable(t *testing.T, r *Result, err error, escaped ...string) {
	t.Helper()
	var run *RunError
	if !errors.As(err, &run) || run.Class != vocab.RunUnreportablePath || r != nil {
		t.Fatalf("Read = %v, %v; want the run failure %s and no result", r != nil, err, vocab.RunUnreportablePath)
	}
	for _, name := range escaped {
		if !strings.Contains(run.Detail, " "+name+" ") && !strings.Contains(run.Detail, " "+name+",") {
			t.Errorf("the failure %q does not name %s", run.Detail, name)
		}
	}
	if strings.ContainsFunc(run.Detail, func(c rune) bool { return c <= 0x1f || c == 0x7f }) {
		t.Errorf("the failure %q holds a raw C0 or DEL character", run.Detail)
	}
}

// A path the report would name ends the reading as unreportable-path whichever
// component holds the character and whether or not the file holds a finding,
// and the failure names every such path: a schema file under a directory whose
// name holds one, a schema file with no declaration, and a note's path, the
// out directory a generation configuration names.
func TestEveryPathTheReportWouldNameIsHeldToThePathForm(t *testing.T) {
	plain := "syntax = \"proto3\";\npackage v1;\n\nmessage Kept {}\n"
	for _, c := range []struct {
		label   string
		files   map[string]string
		escaped []string
	}{
		{"parent-directory", map[string]string{"v1/plain.proto": plain, "d\x01/x.proto": plain}, []string{`d\u{1}/x.proto`}},
		{"no-finding", map[string]string{"v1/plain.proto": plain, "e\x02.proto": "syntax = \"proto3\";\npackage v2;\n"}, []string{`e\u{2}.proto`}},
		{"every-path", map[string]string{"v1/plain.proto": plain, "a\x03.proto": plain, "b\x04.proto": plain}, []string{`a\u{3}.proto`, `b\u{4}.proto`}},
		{"note-path", map[string]string{
			"v1/plain.proto": plain,
			"buf.gen.yaml":   "version: v2\nplugins:\n  - local: protoc-gen-go\n    out: gen\x05\n",
		}, []string{`gen\u{5}`}},
	} {
		t.Run(c.label, func(t *testing.T) {
			r, err := readTreeOrError(t, c.files, Settings{})
			wantUnreportable(t, r, err, c.escaped...)
		})
	}
}

// A configuration document whose name holds a character the path form refuses
// ends the reading as unreportable-path where a configuration finding would name
// it at its position: a central configuration below the target that declares a
// root matching nothing. The same document with every root matched reads.
func TestAConfigurationDocumentAFindingWouldNameIsHeldToThePathForm(t *testing.T) {
	plain := "syntax = \"proto3\";\npackage v1;\n\nmessage Kept {}\n"
	target := writeTree(t, map[string]string{"v1/plain.proto": plain, "c\x01.json": "{}"})
	read := func(roots []string) (*Result, error) {
		return Read(t.Context(), &Input{
			Target: target, Version: "1.0.0", Analyzed: []vocab.Language{vocab.Go, vocab.TS},
			Settings:    Settings{MinConfidence: vocab.Possible, Roots: roots, RootsSource: "central: " + filepath.Join(target, "c\x01.json")},
			Conformance: report.Conformance{CorpusVersion: "6.0.0", Result: report.ResultPass, Digest: "sha256:" + strings.Repeat("0", 64)},
		})
	}
	r, err := read([]string{"proto://v1#Nothing"})
	wantUnreportable(t, r, err, `c\u{1}.json`)
	if _, err := read([]string{"proto://v1#Kept"}); err != nil {
		t.Errorf("Read with every root matched = %v, want the reading", err)
	}
}

// A schema file of the program the reading cannot open ends it with the setup
// failure unreadable-document naming the file (analysis.3, setup-failures.9),
// rather than a fault that tells the user to reinstall. A mode of 0 binds only a
// user other than root, so the case runs as one.
func TestASchemaFileTheReadingCannotOpenIsUnreadableDocument(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 0")
	}
	target := writeTree(t, map[string]string{
		"v1/a.proto": "syntax = \"proto3\";\npackage v1;\nimport \"v1/b.proto\";\n\nmessage Ping { Inner i = 1; }\n",
		"v1/b.proto": "syntax = \"proto3\";\npackage v1;\n\nmessage Inner {}\n",
	})
	unread := filepath.Join(target, "v1", "b.proto")
	if err := os.Chmod(unread, 0); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(unread, 0o600) })
	r, err := Read(t.Context(), &Input{
		Target: target, Version: "1.0.0", Analyzed: []vocab.Language{vocab.Go, vocab.TS},
		Settings:    Settings{MinConfidence: vocab.Possible},
		Conformance: report.Conformance{CorpusVersion: "6.0.0", Result: report.ResultPass, Digest: "sha256:" + strings.Repeat("0", 64)},
	})
	var setup *SetupError
	if !errors.As(err, &setup) || setup.Class != vocab.SetupUnreadableDocument || r != nil {
		t.Fatalf("Read = %v, %v; want the setup failure %s and no result", r != nil, err, vocab.SetupUnreadableDocument)
	}
	if !strings.HasPrefix(setup.Detail, "v1/b.proto: a source file of the program the run cannot read: ") {
		t.Errorf("the failure %q does not name v1/b.proto first", setup.Detail)
	}
}
