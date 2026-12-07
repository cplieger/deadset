// Package contract embeds the contract documents: the versioned JSON documents,
// JSON Schemas and grammar pages every front end implements. Only
// internal/contract reads it.
package contract

import "embed"

// FS holds the files under contract/, named by their paths below it.
//
//go:embed *.json grammar
var FS embed.FS
