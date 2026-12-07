package main

import (
	"github.com/cplieger/deadset/v2/internal/frontends/golang/run"
	"github.com/cplieger/deadset/v2/internal/report"
	"github.com/cplieger/deadset/v2/internal/vocab"
)

// selfOf is what this analyzer states about itself in every report it writes.
func selfOf() *run.Self {
	return &run.Self{Analyzer: report.Analyzer{
		Name:                   name,
		Version:                version(),
		Languages:              []vocab.Language{language},
		SchemaVersionsAccepted: vocab.SchemaVersions(),
	}}
}
