package config

import "encoding/json"

// Provider is one entry of the provider list: an analyzer the orchestrator may run.
type Provider struct {
	// Name is the analyzer's name. No two entries of one list share it, because
	// it keys every file a run writes for the analyzer.
	Name string

	// Languages are the languages the analyzer claims.
	Languages []string
}

// readProviders reads the resolved provider list, in the list's order, which the
// list's check has accepted.
func readProviders(value json.RawMessage) ([]Provider, error) {
	var entries []struct {
		Name      string   `json:"name"`
		Languages []string `json:"languages"`
	}
	if err := json.Unmarshal(value, &entries); err != nil {
		return nil, err
	}
	list := make([]Provider, len(entries))
	for i := range entries {
		e := &entries[i]
		list[i] = Provider{Name: e.Name, Languages: e.Languages}
	}
	return list, nil
}
