// Package schema is deadset's schema reader, the analysis of the schema
// languages of languages.json, as grammar/analysis/schemas.md states it:
// [readTarget] reads every Protocol Buffers file of a target, and [readResult.Emit]
// writes its graph, one node per declaration, for the core to decide against
// the bindings of the code front ends.
package schema

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Name is the reader's name, the front end the proto row of languages.json
// names.
const Name = "deadset-proto"

// readInput is one reading of a target.
type readInput struct {
	// Target is the target root, absolute; every file is read inside it.
	Target string

	// Analyzed is every language the run's front ends read, which decides
	// whether the run reads a plugin's output.
	Analyzed []vocab.Language

	Settings settings
}

// readResult is what one reading read.
type readResult struct {
	// reading is the reading [Result.Emit] writes the graph of.
	reading *reading
}

// readTarget reads every schema file of the target. A target holding no schema file
// and a directory proto.import_paths names that does not exist are each a
// setup failure of the host's failure vocabulary, a malformed directive a
// [*suppress.MalformedError], and any other error a failure to read the tree.
func readTarget(ctx context.Context, in *readInput) (*readResult, error) {
	root, openErr := os.OpenRoot(in.Target)
	if openErr != nil {
		return nil, fmt.Errorf("schema: %w", openErr)
	}
	defer func() { _ = root.Close() }()
	r := &reading{
		in: in, tree: sourceTree{FS: root.FS(), root: root}, byFull: map[string]*decl{}, byRef: map[string]*decl{}, bufDocs: map[string]bufDoc{}, unclean: map[string]uncleanFile{}, notes: []report.Note{},
		rooted: map[*decl]string{},
	}
	if err := r.load(); err != nil {
		return nil, err
	}
	r.generation()
	r.declare()
	r.exempt()
	r.classify()
	for _, d := range r.decls {
		if d.held != "" {
			r.rooted[d] = d.held
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := r.directives(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(r.notes, func(a, b report.Note) int { return strings.Compare(a.Path, b.Path) })
	return &readResult{reading: r}, nil
}
