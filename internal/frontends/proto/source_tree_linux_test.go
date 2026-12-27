package schema

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

const plainSchema = "syntax = \"proto3\";\npackage v1;\n\nmessage Kept {}\n"

// A pipe under a schema file's name ends the reading at once, and one a schema
// imports is an import that cannot be read: an open of either would wait for a
// writer.
func TestAPipeInTheTreeIsRefusedWithoutWaiting(t *testing.T) {
	pipe := func(t *testing.T, name string, files map[string]string) *readInput {
		t.Helper()
		dir := writeTree(t, files)
		if err := syscall.Mkfifo(filepath.Join(dir, name), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		return &readInput{Target: dir, Analyzed: []vocab.Language{vocab.Go}}
	}
	if _, err := readTarget(t.Context(), pipe(t, "pipe.proto", map[string]string{"plain.proto": plainSchema})); !errors.Is(err, filesafe.ErrNotRegular) {
		t.Errorf("readTarget(a tree holding pipe.proto, a pipe) = %v, want ErrNotRegular", err)
	}
	r, err := readTarget(t.Context(), pipe(t, "pipe", map[string]string{"plain.proto": "syntax = \"proto3\";\npackage v1;\n\nimport \"pipe\";\n\nmessage Kept {}\n"}))
	if err != nil {
		t.Fatalf("readTarget(a schema importing a pipe) = %v", err)
	}
	if len(r.reading.notes) == 0 {
		t.Error("readTarget(a schema importing a pipe) holds no note, want the schema unparsed")
	}
}

// A schema file another shadows is not read, so its size ends no run, and one
// that is not shadowed ends it.
func TestAShadowedSchemaFilePastTheLimitIsNotRead(t *testing.T) {
	dir := writeTree(t, map[string]string{"first/a.proto": plainSchema, "second/a.proto": ""})
	if err := os.Truncate(filepath.Join(dir, "second", "a.proto"), vocab.SourceMaxBytes+1); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	read := func(roots ...string) error {
		_, err := readTarget(t.Context(), &readInput{Target: dir, Settings: settings{ImportPaths: roots}, Analyzed: []vocab.Language{vocab.Go}})
		return err
	}
	if err := read("first", "second"); err != nil {
		t.Errorf("readTarget(second/a.proto shadowed) = %v, want no error", err)
	}
	if err := read("second", "first"); !errors.Is(err, filesafe.ErrFileTooLarge) {
		t.Errorf("readTarget(second/a.proto first) = %v, want ErrFileTooLarge", err)
	}
}
