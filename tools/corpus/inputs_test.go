package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The npm package's inputs that are not packages this runner imports: the
// package itself, the corpus it answers, the module files, and the harness
// that packs and runs it.
var npmInputsBesideImports = []string{
	"internal/frontends/js/**",
	"corpus/**",
	"go.mod",
	"go.sum",
	"tools/measure/**",
}

// TestNPMInputsNameTheImports holds .github/cplieger-ci.json's npm_dir_inputs,
// which js.yaml reads to decide whether the npm package's checks run, to this
// runner's import graph: the TS conformance test runs this runner from the
// tree, so a change to any package it imports must run them.
func TestNPMInputsNameTheImports(t *testing.T) {
	root := goList(t, "-m", "-f", "{{.Dir}}")[0]
	var dirs []string
	for _, dir := range goList(t, "-deps", "-f", "{{if .Module}}{{if .Module.Main}}{{.Dir}}{{end}}{{end}}", ".") {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, filepath.ToSlash(rel))
	}
	want := slices.Clone(npmInputsBesideImports)
	for _, dir := range dirs {
		if !slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(dir, d+"/") }) {
			want = append(want, dir+"/**")
		}
	}

	raw, err := os.ReadFile(filepath.Join(root, ".github", "cplieger-ci.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Inputs []string `json:"npm_dir_inputs"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	slices.Sort(want)
	got := slices.Sorted(slices.Values(file.Inputs))
	if !slices.Equal(got, want) {
		t.Errorf(".github/cplieger-ci.json npm_dir_inputs =\n%s\nwant (the runner's imports and the inputs beside them)\n%s",
			strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func goList(t *testing.T, args ...string) []string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "go", append([]string{"list"}, args...)...).Output()
	if err != nil {
		t.Fatalf("go list %s: %v", strings.Join(args, " "), err)
	}
	return strings.Fields(string(out))
}
