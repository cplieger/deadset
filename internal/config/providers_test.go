package config_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/config"
)

// testDigest is a digest of the spelling the provider list accepts.
const testDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

// An installed entry reads as one with no artifact, and an acquirable entry
// carries every member of its artifact.
func TestResolve_readsEachProviderEntry(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		document string
		want     []config.Provider
	}{
		{
			name:     "default",
			document: `{"target": {"kind": "library"}}`,
			want: []config.Provider{
				{Name: "deadset-go", Languages: []string{"go"}, Command: "deadset-go"},
				{Name: "deadset-ts", Languages: []string{"ts"}, Command: "deadset-ts"},
			},
		},
		{
			name: "default-deleted",
			document: `{"target": {"kind": "library"}, "providers": {"analyzers": [
				{"name": "deadset-ts", "languages": ["ts"], "command": "deadset-ts"}]}}`,
			want: []config.Provider{{Name: "deadset-ts", Languages: []string{"ts"}, Command: "deadset-ts"}},
		},
		{
			name:     "every-entry-deleted",
			document: `{"target": {"kind": "library"}, "providers": {"analyzers": []}}`,
			want:     []config.Provider{},
		},
		{
			name: "default-edited-and-one-added",
			document: `{"target": {"kind": "library"}, "providers": {"analyzers": [
				{"name": "deadset-go", "languages": ["go"], "command": "/opt/deadset/bin/deadset-go"},
				{"name": "deadset-ts", "languages": ["ts"], "command": "deadset-ts"},
				{"name": "other-go", "languages": ["go", "ts"], "command": "other-go",
				 "source": "go:example.com/other/cmd/other-go", "version": "2.1.0-rc.1", "digest": "` + testDigest + `"}]}}`,
			want: []config.Provider{
				{Name: "deadset-go", Languages: []string{"go"}, Command: "/opt/deadset/bin/deadset-go"},
				{Name: "deadset-ts", Languages: []string{"ts"}, Command: "deadset-ts"},
				{Name: "other-go", Languages: []string{"go", "ts"}, Command: "other-go"},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			r, err := config.Resolve(&config.Inputs{Central: config.Document{Path: "central.json", Data: []byte(c.document)}})
			if err != nil {
				t.Fatalf("Resolve(%s) = error %v", c.document, err)
			}
			if got := r.Config.Providers; !reflect.DeepEqual(got, c.want) {
				t.Errorf("Resolve(%s).Config.Providers = %s, want %s", c.document, spellProviders(got), spellProviders(c.want))
			}
		})
	}
}

// A repository configuration's provider list may name the default entries'
// commands under any name, and every other command it names is refused,
// whatever its spelling and its place in the list, naming the entry and the
// document. The same list in the central configuration is read.
func TestResolve_refusesACommandTheRepositoryNames(t *testing.T) {
	t.Parallel()

	list := func(command string) string {
		return `{"target": {"kind": "library"}, "providers": {"analyzers": [
			{"name": "deadset-ts", "languages": ["ts"], "command": "deadset-ts"},
			{"name": "other", "languages": ["go"], "command": ` + command + `}]}}`
	}
	if _, err := config.Resolve(fromRepository(list(`"deadset-go"`))); err != nil {
		t.Errorf("Resolve(a default command under another name) = error %v, want it read", err)
	}
	for _, command := range []string{`"sh"`, `"/bin/sh"`, `"/opt/bin/deadset-go"`, `"./deadset-go"`, `"deadset-go "`, `"Deadset-go"`, `"s\u0068"`} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()

			_, err := config.Resolve(fromRepository(list(command)))
			refusal, isRefusal := errors.AsType[*config.Error](err)
			if !isRefusal {
				t.Fatalf("Resolve(command %s in the repository configuration) = error %v, want a *config.Error", command, err)
			}
			if want := "deadset.json: providers.analyzers[1].command: "; !strings.HasPrefix(refusal.Message, want) {
				t.Errorf("Resolve(command %s in the repository configuration) = %q, want it to open with %q", command, refusal, want)
			}
			if _, err := config.Resolve(&config.Inputs{Central: config.Document{Path: "central.json", Data: []byte(list(command))}}); err != nil {
				t.Errorf("Resolve(command %s in the central configuration) = error %v, want it read", command, err)
			}
		})
	}
}

// A printed configuration naming a command of the caller's own reads back as
// the central configuration, where such a command is named.
func TestPrint_readsBackItsOwnCommandFromTheCentralConfiguration(t *testing.T) {
	t.Parallel()

	central := func(document []byte) *config.Inputs {
		return &config.Inputs{Central: config.Document{Path: "central.json", Data: document}}
	}
	r, err := config.Resolve(central([]byte(`{"target": {"kind": "library"}, "providers": {"analyzers": [
		{"name": "other-go", "languages": ["go"], "command": "/opt/other/bin/other-go"}]}}`)))
	if err != nil {
		t.Fatalf("Setup: resolve: %v", err)
	}
	var printed bytes.Buffer
	if err = r.Print(&printed); err != nil {
		t.Fatalf("Print = error %v", err)
	}
	back, err := config.Resolve(central(printed.Bytes()))
	if err != nil {
		t.Fatalf("Resolve(the printed configuration as the central one) = error %v, want it read back", err)
	}
	if got, want := back.Config.Providers, r.Config.Providers; !reflect.DeepEqual(got, want) {
		t.Errorf("the provider list read back = %s, want %s", spellProviders(got), spellProviders(want))
	}
}

func spellProviders(list []config.Provider) string {
	spelled := make([]string, len(list))
	for i, p := range list {
		spelled[i] = fmt.Sprintf("{%s %q %v}", p.Name, p.Command, p.Languages)
	}
	return "[" + strings.Join(spelled, " ") + "]"
}
