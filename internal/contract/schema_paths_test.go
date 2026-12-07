package contract_test

import (
	"encoding/json"
	"io/fs"
	"maps"
	"slices"

	"github.com/cplieger/deadset/v2/internal/contract"
)

// requiredAt returns the required list of the object schema at a
// slash-separated path into schema, or nil.
func requiredAt(schema map[string]any, p string) []string {
	values, ok := objectAt(schema, p)["required"].([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, v := range values {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// propertyNames returns the sorted property names of the object schema at a
// slash-separated path into schema, the root for an empty path, or nil.
func propertyNames(schema map[string]any, p string) []string {
	node := schema
	if p != "" {
		node = objectAt(schema, p)
	}
	props, ok := node["properties"].(map[string]any)
	if !ok {
		return nil
	}
	return slices.Sorted(maps.Keys(props))
}

// contractLanguages is the language vocabulary in the order contract/languages.json lists it,
// which is the order report.schema.json lists the members of language_kinds in.
func contractLanguages() []string {
	var doc struct {
		Languages []struct {
			Language string `json:"language"`
		} `json:"languages"`
	}
	data, err := fs.ReadFile(contract.FS, languagesPath)
	if err != nil || json.Unmarshal(data, &doc) != nil {
		return nil
	}
	ids := make([]string, 0, len(doc.Languages))
	for _, row := range doc.Languages {
		ids = append(ids, row.Language)
	}
	return ids
}
