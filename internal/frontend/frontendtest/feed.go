// Package frontendtest sends a graph a test holds as records, one per
// payload, into a sink, as a worker's frames arrive.
package frontendtest

import (
	"fmt"

	"github.com/cplieger/deadset/v2/internal/frontend"
	"github.com/cplieger/deadset/v2/internal/graph"
)

// Feed sends each payload's record to sink in order: a hello record is
// skipped, and a failure record ends the feed with its class and lines.
func Feed(sink graph.Sink, payloads [][]byte) error {
	var fb graph.FragmentBuilder
	for i, payload := range payloads {
		record, err := frontend.Decode(payload)
		if err == nil {
			fb, err = frontend.Send(sink, fb, record)
		}
		if err != nil {
			return fmt.Errorf("record %d: %w", i+1, err)
		}
	}
	return nil
}
