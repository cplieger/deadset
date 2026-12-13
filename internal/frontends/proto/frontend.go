package schema

import (
	"context"
	"path/filepath"

	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// FrontEnd is the Protocol Buffers front end as the host runs it, in process.
type FrontEnd struct {
	version string
}

// New is the Protocol Buffers front end of deadset at version, which the
// reading's report and facts document name.
func New(version string) *FrontEnd { return &FrontEnd{version: version} }

// Language is proto.
func (*FrontEnd) Language() vocab.Language { return vocab.Proto }

// Analyze reads every schema file of in's target under its configuration
// document's proto settings, defaults with no document, and writes the graph
// to out, ending with the coverage and End; a plugin's output is read for
// the languages the run analyzes. A reading [Read] refuses fails with its
// error.
func (fe *FrontEnd) Analyze(ctx context.Context, in *frontend.Input, out graph.Sink) error {
	document := in.Config
	if len(document) == 0 {
		document = []byte("{}")
	}
	settings, err := ParseSettings(document)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(in.Root)
	if err != nil {
		return err
	}
	result, err := Read(ctx, &Input{Target: root, Root: ".", Version: fe.version, Settings: settings, Analyzed: in.Languages})
	if err != nil {
		return err
	}
	return result.Emit(out)
}
