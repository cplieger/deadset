package schema

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/cplieger/deadset/v2/internal/failure"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

// FrontEnd is the Protocol Buffers front end as the host runs it, in process.
type FrontEnd struct{}

// New is the Protocol Buffers front end.
func New() *FrontEnd { return &FrontEnd{} }

// Language is proto.
func (*FrontEnd) Language() vocab.Language { return vocab.Proto }

// Analyze reads every schema file of in's target under its configuration
// document's proto settings, defaults with no document, and writes the graph
// to out, ending with the coverage and End; a plugin's output is read for
// the languages the run analyzes. A reading [readTarget] refuses fails with its
// error.
func (*FrontEnd) Analyze(ctx context.Context, in *frontend.Input, out graph.Sink) error {
	document := in.Config
	if len(document) == 0 {
		document = []byte("{}")
	}
	settings, err := parseSettings(document)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(in.Root)
	if err != nil {
		return err
	}
	result, err := readTarget(ctx, &readInput{Target: root, Settings: settings, Analyzed: in.Languages})
	if errors.Is(err, filesafe.ErrFileTooLarge) {
		return failure.New(vocab.RunUnreadableSource, "a source is larger than a run reads, so the run ends rather than answer without it: "+err.Error())
	}
	if err != nil {
		return err
	}
	return result.Emit(out)
}
