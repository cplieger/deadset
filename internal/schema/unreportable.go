package schema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/cplieger/deadset-spec/v8/vocab"
)

// RunError is a reading that ends with the failure code, of one run-failure
// class, which a process prints under the run-failure prefix.
type RunError struct {
	Class  string
	Detail string
}

func (e *RunError) Error() string { return e.Class + ": " + e.Detail }

// unreportable reports whether the report's path form refuses the character:
// U+0000 to U+001F and U+007F, the set contract/finding.schema.json's
// relative_path refuses.
func unreportable(c rune) bool { return c <= 0x1f || c == 0x7f }

// escapePath spells each character the report's path form refuses as \u{H},
// with uppercase hexadecimal digits and no leading zero, and leaves every
// other character as it is.
func escapePath(name string) string {
	var b strings.Builder
	for _, c := range name {
		if unreportable(c) {
			fmt.Fprintf(&b, `\u{%X}`, c)
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

// unreportablePaths is the run failure unreportable-path over every path the
// report or the facts could name, each schema file the reading keeps and each
// note's path, that holds a character the path form refuses, or nil where none
// does. It runs once every path is known and before any declaration is read,
// so no finding list is written beside it.
func (r *reading) unreportablePaths() *RunError {
	paths := make([]string, 0, len(r.files)+len(r.notes))
	for _, f := range r.files {
		paths = append(paths, f.rel)
	}
	for _, n := range r.notes {
		paths = append(paths, n.Path)
	}
	return unreportablePathsOf(paths)
}

// unreportableFindings is the run failure unreportable-path over the position of
// every finding of the configuration family, which names the configuration
// document that declared its key: a central configuration below the target may
// hold a character the path form refuses. It runs once every such finding is
// made and before the report is built.
func (r *reading) unreportableFindings() *RunError {
	paths := make([]string, 0, len(r.checks))
	for i := range r.checks {
		paths = append(paths, r.checks[i].Position.Path)
	}
	return unreportablePathsOf(paths)
}

// unreportablePathsOf is the run failure unreportable-path naming every path of
// paths that holds a character the path form refuses, each escaped, sorted and
// named once, or nil where none does.
func unreportablePathsOf(paths []string) *RunError {
	var named []string
	for _, p := range paths {
		if strings.ContainsFunc(p, unreportable) {
			named = append(named, escapePath(p))
		}
	}
	if len(named) == 0 {
		return nil
	}
	slices.Sort(named)
	named = slices.Compact(named)
	return &RunError{Class: vocab.RunUnreportablePath, Detail: fmt.Sprintf(
		"a report of the target cannot name %s, since each holds a character in U+0000 to U+001F or U+007F, written here as \\u{H}; rename each such file or directory",
		strings.Join(named, ", "),
	)}
}
