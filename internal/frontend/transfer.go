package frontend

import (
	"errors"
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

// ReadTransfer reads every frame of r up to its end.
func ReadTransfer(r io.Reader) ([][]byte, error) {
	var payloads [][]byte
	for {
		payload, err := ReadFrame(r)
		if errors.Is(err, io.EOF) {
			return payloads, nil
		}
		if err != nil {
			return nil, err
		}
		payloads = append(payloads, payload)
	}
}

// Writer is the Sink that writes each record to its writer as one frame, as
// a worker sends its transfer.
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

// Fragment writes a fragment record and returns the writer of its records.
func (w *Writer) Fragment(f *graph.Fragment) (graph.FragmentBuilder, error) {
	return fragmentWriter{w}, w.write(&FragmentRecord{Type: "fragment", Fragment: *f})
}

// Coverage writes one coverage chunk.
func (w *Writer) Coverage(index, total uint32, entries []graph.CoverageEntry) error {
	return w.write(&Coverage{Type: "coverage", Index: index, Total: total, Entries: entries})
}

// Report writes one report record.
func (w *Writer) Report(item *graph.ReportItem) error {
	return w.write(&ReportRecord{Type: "report", ReportItem: *item})
}

// End writes the end record.
func (w *Writer) End() error { return w.write(&End{Type: "end"}) }

type fragmentWriter struct{ w *Writer }

func (f fragmentWriter) InputsPart(in *graph.InputsPart) error {
	return f.w.write(&InputsPart{Type: "inputs-part", InputsPart: *in})
}

func (f fragmentWriter) Names(first uint32, table []graph.Str) error {
	return f.w.write(&Names{Type: "names", First: first, Strings: table})
}

func (f fragmentWriter) Node(n *graph.Node) error {
	return f.w.write(&NodeRecord{Type: "node", Node: *n})
}

func (f fragmentWriter) Edge(e *graph.Edge) error {
	return f.w.write(&EdgeRecord{Type: "edge", Edge: *e})
}

func (f fragmentWriter) Root(r *graph.Root) error {
	return f.w.write(&RootRecord{Type: "root", Root: *r})
}

func (f fragmentWriter) Candidate(c *graph.Candidate) error {
	return f.w.write(&CandidateRecord{Type: "candidate", Candidate: *c})
}

func (f fragmentWriter) Question(q *graph.Question) error {
	return f.w.write(&QuestionRecord{Type: "question", Question: *q})
}

func (f fragmentWriter) Unread(u *graph.Unread) error {
	return f.w.write(&UnreadRecord{Type: "unread", Unread: *u})
}

func (f fragmentWriter) Mark(m *graph.Mark) error {
	return f.w.write(&MarkRecord{Type: "mark", Mark: *m})
}

func (f fragmentWriter) Note(n *graph.Note) error {
	return f.w.write(&NoteRecord{Type: "note", Note: *n})
}

func (f fragmentWriter) Complete(c graph.Counts) error {
	return f.w.write(&Complete{Type: "complete", Counts: c})
}
