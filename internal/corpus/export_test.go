package corpus

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/cplieger/deadset/v2/internal/core"
	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Solve writes the fixture's rendering for language into dir, analyzes it as
// InProcess answers an invocation, and returns the core the run solved, its
// edges file, configured roots and suppression records included.
func Solve(ctx context.Context, registry *frontend.Registry, fixture *Fixture, language, dir string) (*core.Result, error) {
	rendering, ok := fixture.Renderings[language]
	if !ok {
		return nil, fmt.Errorf("fixture %s has no %s rendering", fixture.Name, language)
	}
	at := &scratch{dir: dir, rendering: filepath.Join(dir, renderingDir), scope: len(fixture.Expect.Consumers) > 0}
	if _, err := at.prepare(&fixture.Expect, rendering, language); err != nil {
		return nil, err
	}
	in := &Invocation{Target: filepath.Join(at.rendering, TargetDir), Config: filepath.Join(at.dir, "deadset.json"), Language: vocab.Language(language)}
	if at.scope {
		in.Scope = filepath.Join(at.dir, "scope.json")
	}
	result, _, err := solveInProcess(ctx, registry, in)
	if err != nil {
		return nil, err
	}
	return result.Core, nil
}

// Render writes one fixture's rendering for the language into dir as a run
// answers it, with its configuration and scope documents, and returns the
// options a run passes every verb, whose relative paths are read from dir.
func Render(fixture *Fixture, language, dir string) ([]string, error) {
	rendering, ok := fixture.Renderings[language]
	if !ok {
		return nil, fmt.Errorf("fixture %s has no %s rendering", fixture.Name, language)
	}
	at := &scratch{dir: dir, rendering: filepath.Join(dir, renderingDir), scope: len(fixture.Expect.Consumers) > 0}
	if _, err := at.prepare(&fixture.Expect, rendering, language); err != nil {
		return nil, err
	}
	return at.options(), nil
}
