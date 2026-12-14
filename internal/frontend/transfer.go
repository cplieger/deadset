package frontend

import (
	"fmt"
	"io"

	"github.com/cplieger/deadset/v2/internal/graph"
)

// Feed sends each payload's record to sink in order, as a worker's frames
// arrive. A hello record is skipped; a failure record ends the feed with its
// class and lines.
func Feed(sink graph.Sink, payloads [][]byte) error {
	var fb graph.FragmentBuilder
	for i, payload := range payloads {
		record, err := Decode(payload)
		if err == nil {
			fb, err = feedOne(sink, fb, record)
		}
		if err != nil {
			return fmt.Errorf("record %d: %w", i+1, err)
		}
	}
	return nil
}

// feedOne sends one record and returns the fragment open after it.
func feedOne(sink graph.Sink, fb graph.FragmentBuilder, record any) (graph.FragmentBuilder, error) {
	switch r := record.(type) {
	case *Hello:
		return fb, nil
	case *Failure:
		return fb, fmt.Errorf("failure %s: %v", r.Class, r.Lines)
	case *FragmentRecord:
		return sink.Fragment(&r.Fragment)
	case *Coverage:
		return fb, sink.Coverage(r.Index, r.Total, r.Entries)
	case *ReportRecord:
		return fb, sink.Report(&r.ReportItem)
	case *End:
		return fb, sink.End()
	}
	if fb == nil {
		return nil, fmt.Errorf("a %T before any fragment", record)
	}
	return fb, fragmentRecord(fb, record)
}

// fragmentRecord sends one record of an open fragment.
func fragmentRecord(fb graph.FragmentBuilder, record any) error {
	switch r := record.(type) {
	case *Names:
		return fb.Names(r.First, r.Strings)
	case *InputsPart:
		return fb.InputsPart(&r.InputsPart)
	case *NodeRecord:
		return fb.Node(&r.Node)
	case *EdgeRecord:
		return fb.Edge(&r.Edge)
	case *RootRecord:
		return fb.Root(&r.Root)
	case *CandidateRecord:
		return fb.Candidate(&r.Candidate)
	case *QuestionRecord:
		return fb.Question(&r.Question)
	case *UnreadRecord:
		return fb.Unread(&r.Unread)
	case *MarkRecord:
		return fb.Mark(&r.Mark)
	case *NoteRecord:
		return fb.Note(&r.Note)
	case *Complete:
		return fb.Complete(r.Counts)
	}
	return fmt.Errorf("no record %T", record)
}

// Writer writes each record to its writer as one frame, as the host sends a
// request.
type Writer struct {
	w   io.Writer
	err error
}

// NewWriter is the Writer of w.
func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

func (w *Writer) write(record any) error {
	if w.err != nil {
		return w.err
	}
	payload, err := Encode(record)
	if err == nil {
		err = WriteFrame(w.w, payload)
	}
	w.err = err
	return err
}
