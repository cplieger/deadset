package frontend

import "github.com/cplieger/deadset/v2/internal/graph"

// The Sink a fake worker writes its transfer through: each record one frame.

// Fragment writes a fragment record and returns the writer of its records.
func (w *frameWriter) Fragment(f *graph.Fragment) (graph.FragmentBuilder, error) {
	return fragmentWriter{w}, w.write(&fragmentRecord{Type: "fragment", Fragment: *f})
}

// Coverage writes one coverage chunk.
func (w *frameWriter) Coverage(index, total uint32, entries []graph.CoverageEntry) error {
	return w.write(&coverageRecord{Type: "coverage", Index: index, Total: total, Entries: entries})
}

// Report writes one report record.
func (w *frameWriter) Report(item *graph.ReportItem) error {
	return w.write(&reportRecord{Type: "report", ReportItem: *item})
}

// End writes the end record.
func (w *frameWriter) End() error { return w.write(&endRecord{Type: "end"}) }

type fragmentWriter struct{ w *frameWriter }

func (f fragmentWriter) InputsPart(in *graph.InputsPart) error {
	return f.w.write(&inputsPartRecord{Type: "inputs-part", InputsPart: *in})
}

func (f fragmentWriter) Names(first uint32, table []graph.Str) error {
	return f.w.write(&namesRecord{Type: "names", First: first, Strings: table})
}

func (f fragmentWriter) Node(n *graph.Node) error {
	return f.w.write(&nodeRecord{Type: "node", Node: *n})
}

func (f fragmentWriter) Edge(e *graph.Edge) error {
	return f.w.write(&edgeRecord{Type: "edge", Edge: *e})
}

func (f fragmentWriter) Root(r *graph.Root) error {
	return f.w.write(&rootRecord{Type: "root", Root: *r})
}

func (f fragmentWriter) Candidate(c *graph.Candidate) error {
	return f.w.write(&candidateRecord{Type: "candidate", Candidate: *c})
}

func (f fragmentWriter) Question(q *graph.Question) error {
	return f.w.write(&questionRecord{Type: "question", Question: *q})
}

func (f fragmentWriter) Unread(u *graph.Unread) error {
	return f.w.write(&unreadRecord{Type: "unread", Unread: *u})
}

func (f fragmentWriter) Mark(m *graph.Mark) error {
	return f.w.write(&markRecord{Type: "mark", Mark: *m})
}

func (f fragmentWriter) Note(n *graph.Note) error {
	return f.w.write(&noteRecord{Type: "note", Note: *n})
}

func (f fragmentWriter) Complete(c graph.Counts) error {
	return f.w.write(&completeRecord{Type: "complete", Counts: c})
}
