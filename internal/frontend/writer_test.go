package frontend

import "github.com/cplieger/deadset/v2/internal/graph"

// The Sink a fake worker writes its transfer through: each record one frame.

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
