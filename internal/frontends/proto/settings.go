package schema

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/cplieger/deadset/v2/internal/vocab"
)

// Settings are the configuration keys the reader reads, the ones
// settings.json lists as read by proto.
type Settings struct {
	Disabled      []vocab.Exemption
	Plugins       []string
	ImportPaths   []string
	VendoredPaths []string
	Closed        bool
}

// ParseSettings reads the reader's keys from a configuration document, an
// absent key taking its default. Every other member is ignored, so the
// document may hold keys other readers read.
func ParseSettings(data []byte) (Settings, error) {
	var doc struct {
		Exemptions struct {
			Disabled []vocab.Exemption `json:"disabled"`
		} `json:"exemptions"`
		Proto struct {
			Plugins       []string `json:"plugins"`
			ImportPaths   []string `json:"import_paths"`
			VendoredPaths []string `json:"vendored_paths"`
			Closed        bool     `json:"closed"`
		} `json:"proto"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return Settings{}, fmt.Errorf("schema: the configuration document: %w", err)
	}
	s := Settings{
		Disabled: doc.Exemptions.Disabled, Plugins: doc.Proto.Plugins, ImportPaths: doc.Proto.ImportPaths,
		VendoredPaths: doc.Proto.VendoredPaths, Closed: doc.Proto.Closed,
	}
	return s, nil
}

func (s *Settings) disabled(class vocab.Exemption) bool { return slices.Contains(s.Disabled, class) }
