package frontend

import (
	"fmt"
	"io"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// Send sends one record [Decode] returned to sink and returns the fragment
// open after it: a hello record sends nothing, and a failure record ends the
// transfer with its class and lines.
func Send(sink graph.Sink, fb graph.FragmentBuilder, record any) (graph.FragmentBuilder, error) {
	switch r := record.(type) {
	case *helloRecord:
		return fb, nil
	case *failureRecord:
		return fb, fmt.Errorf("failure %s: %v", r.Class, r.Lines)
	case *fragmentRecord:
		return sink.Fragment(&r.Fragment)
	case *coverageRecord:
		return fb, sink.Coverage(r.Index, r.Total, r.Entries)
	case *reportRecord:
		return fb, sink.Report(&r.ReportItem)
	case *endRecord:
		return fb, sink.End()
	}
	if fb == nil {
		return nil, fmt.Errorf("a %s record before any fragment", recordType(record))
	}
	return fb, sendFragmentRecord(fb, record)
}

// sendFragmentRecord sends one record of an open fragment.
func sendFragmentRecord(fb graph.FragmentBuilder, record any) error {
	switch r := record.(type) {
	case *namesRecord:
		return fb.Names(r.First, r.Strings)
	case *inputsPartRecord:
		return fb.InputsPart(&r.InputsPart)
	case *nodeRecord:
		return fb.Node(&r.Node)
	case *edgeRecord:
		return fb.Edge(&r.Edge)
	case *rootRecord:
		return fb.Root(&r.Root)
	case *candidateRecord:
		return fb.Candidate(&r.Candidate)
	case *questionRecord:
		return fb.Question(&r.Question)
	case *unreadRecord:
		return fb.Unread(&r.Unread)
	case *markRecord:
		return fb.Mark(&r.Mark)
	case *noteRecord:
		return fb.Note(&r.Note)
	case *completeRecord:
		return fb.Complete(r.Counts)
	}
	return fmt.Errorf("no %s record in a fragment", recordType(record))
}

// frameWriter writes each record to its writer as one frame, as the host sends a
// request.
type frameWriter struct {
	w   io.Writer
	err error
}

// newFrameWriter is the Writer of w.
func newFrameWriter(w io.Writer) *frameWriter { return &frameWriter{w: w} }

func (w *frameWriter) write(record any) error {
	if w.err != nil {
		return w.err
	}
	payload, err := Encode(record)
	if err == nil {
		err = writeFrame(w.w, payload)
	}
	w.err = err
	return err
}
