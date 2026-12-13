package main

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/run"
)

// writeGraph writes the run's graph transfer to path as frames, and how
// today's sweep holds each declaration to path.decl, one JSON array.
func writeGraph(path string, found *run.Findings) (err error) {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	if err := found.Emit(frontend.NewWriter(out)); err != nil {
		return err
	}
	return writeJSON(path+".decl", found.Declarations())
}

// writeJSON writes v to path as one JSON document.
func writeJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
