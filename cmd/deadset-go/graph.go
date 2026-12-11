package main

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/run"
)

// writeGraph writes the run's graph transfer to path as frames, and the
// readings the plan expects to path.plan, one JSON array.
func writeGraph(path string, found *run.Findings) (err error) {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	expected, err := found.Emit(frontend.NewWriter(out))
	if err != nil {
		return err
	}
	plan, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	return os.WriteFile(path+".plan", plan, 0o600)
}
