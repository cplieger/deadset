// Package frontend holds what a front end shares with the host: the frame
// codec a worker process sends its graph records in.
package frontend

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/document"
	"github.com/cplieger/deadset/v2/internal/graph"
)

// MaxFrame is the largest payload a frame may carry; a record list longer than
// one frame holds is sent as several chunk records.
const MaxFrame = 16 << 20

var (
	// ErrOversize is a frame whose length prefix exceeds MaxFrame.
	ErrOversize = errors.New("frame larger than 16 MiB")
	// ErrTruncated is a stream that ends inside a frame.
	ErrTruncated = errors.New("stream ends inside a frame")
	// ErrRecord is a payload that is not one record graph.schema.json admits.
	ErrRecord = errors.New("frame is not a graph record")
)

// ReadFrame reads one frame's payload: a 4-byte big-endian length, then that
// many bytes. It returns io.EOF only at a frame boundary.
func ReadFrame(r io.Reader) ([]byte, error) {
	var prefix [4]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrTruncated
		}
		return nil, err
	}
	n := binary.BigEndian.Uint32(prefix[:])
	if n > MaxFrame {
		return nil, fmt.Errorf("%w: %d bytes", ErrOversize, n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrTruncated
		}
		return nil, err
	}
	return payload, nil
}

// WriteFrame writes payload as one frame.
func WriteFrame(w io.Writer, payload []byte) error {
	if len(payload) > MaxFrame {
		return fmt.Errorf("%w: %d bytes", ErrOversize, len(payload))
	}
	frame := binary.BigEndian.AppendUint32(make([]byte, 0, 4+len(payload)), uint32(len(payload))) //nolint:gosec // bounded by MaxFrame above
	_, err := w.Write(append(frame, payload...))
	return err
}

// Hello is a worker's first record: its build identity.
type Hello struct {
	Type  string `json:"type"`
	Build string `json:"build"`
}

// Failure is a setup failure inside a worker.
type Failure struct {
	Type  string   `json:"type"`
	Class string   `json:"class"`
	Lines []string `json:"lines"`
}

// Names is a chunk of a fragment's string table.
type Names struct {
	Type    string      `json:"type"`
	Strings []graph.Str `json:"strings"`
	First   uint32      `json:"first"`
}

// FragmentRecord opens a fragment.
type FragmentRecord struct {
	Type string `json:"type"`
	graph.Fragment
}

// InputsPart continues a fragment's input lists.
type InputsPart struct {
	Type string `json:"type"`
	graph.InputsPart
}

// NodeRecord is a node.
type NodeRecord struct {
	Type string `json:"type"`
	graph.Node
}

// EdgeRecord is an edge.
type EdgeRecord struct {
	Type string `json:"type"`
	graph.Edge
}

// RootRecord is a root.
type RootRecord struct {
	Type string `json:"type"`
	graph.Root
}

// CandidateRecord is a candidate.
type CandidateRecord struct {
	Type string `json:"type"`
	graph.Candidate
}

// QuestionRecord is a question.
type QuestionRecord struct {
	Type string `json:"type"`
	graph.Question
}

// UnreadRecord is an unread entry.
type UnreadRecord struct {
	Type string `json:"type"`
	graph.Unread
}

// MarkRecord is an inline suppression directive.
type MarkRecord struct {
	Type string `json:"type"`
	graph.Mark
}

// NoteRecord is a note.
type NoteRecord struct {
	Type string `json:"type"`
	graph.Note
}

// Complete closes a fragment.
type Complete struct {
	Type   string       `json:"type"`
	Counts graph.Counts `json:"counts"`
}

// Coverage is chunk Index of the Total chunks of the coverage table.
type Coverage struct {
	Type    string                `json:"type"`
	Entries []graph.CoverageEntry `json:"entries"`
	Index   uint32                `json:"index"`
	Total   uint32                `json:"total"`
}

// ReportRecord is one entry of a run section of the report.
type ReportRecord struct {
	graph.ReportItem
	Type string `json:"type"`
}

// End closes a transfer.
type End struct {
	Type string `json:"type"`
}

// Request is a chunk of one document of the request a worker reads on its
// standard input.
type Request struct {
	Type     string `json:"type"`
	Document string `json:"document"`
	Text     string `json:"text"`
	Index    uint32 `json:"index"`
	Total    uint32 `json:"total"`
}

// EndRequest closes the request.
type EndRequest struct {
	Type string `json:"type"`
}

// records maps each record type to a new value of its Go type.
var records = map[string]func() any{
	"hello":       func() any { return &Hello{} },
	"failure":     func() any { return &Failure{} },
	"names":       func() any { return &Names{} },
	"fragment":    func() any { return &FragmentRecord{} },
	"inputs-part": func() any { return &InputsPart{} },
	"node":        func() any { return &NodeRecord{} },
	"edge":        func() any { return &EdgeRecord{} },
	"root":        func() any { return &RootRecord{} },
	"candidate":   func() any { return &CandidateRecord{} },
	"question":    func() any { return &QuestionRecord{} },
	"unread":      func() any { return &UnreadRecord{} },
	"mark":        func() any { return &MarkRecord{} },
	"note":        func() any { return &NoteRecord{} },
	"complete":    func() any { return &Complete{} },
	"coverage":    func() any { return &Coverage{} },
	"report":      func() any { return &ReportRecord{} },
	"end":         func() any { return &End{} },
	"request":     func() any { return &Request{} },
	"end-request": func() any { return &EndRequest{} },
}

// recordSchemas compiles each record type's own schema, $defs/record-<type>,
// so a payload is checked against the one record its type names.
var recordSchemas = sync.OnceValues(func() (map[string]*document.Schema, error) {
	schemas := make(map[string]*document.Schema, len(records))
	for kind := range records {
		schema, err := document.Compile(contract.FS, "contract/graph.schema.json#/$defs/record-"+kind)
		if err != nil {
			return nil, err
		}
		schemas[kind] = schema
	}
	return schemas, nil
})

// Decode reads one payload as the record its type names, a pointer to one of
// this package's record types. A payload graph.schema.json refuses (an unknown
// type or member, a missing required member, a value out of range, a string
// in the wrong form) wraps ErrRecord.
func Decode(payload []byte) (any, error) {
	schemas, err := recordSchemas()
	if err != nil {
		return nil, err
	}
	if refused := checkShape(payload); refused != nil {
		return nil, fmt.Errorf("%w: %w", ErrRecord, refused)
	}
	value, err := document.Decode(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRecord, err)
	}
	object, _ := value.(map[string]any)
	kind, _ := object["type"].(string)
	schema, known := schemas[kind]
	if !known {
		return nil, fmt.Errorf("%w: no record type %q", ErrRecord, kind)
	}
	if refused := schema.FirstRefusal(value); refused != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrRecord, kind, refused)
	}
	record := records[kind]()
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(record); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrRecord, kind, err)
	}
	return record, nil
}

// maxDepth bounds how deeply a record nests; the deepest record type nests
// five levels, and decoding and checking walk a payload recursively.
const maxDepth = 8

// maxDigits bounds a number: every number of a record is an integer below 2^31.
const maxDigits = 10

// checkShape refuses a payload nested deeper than maxDepth or holding a number
// that is not an integer of at most maxDigits digits with no sign, fraction,
// exponent or leading zero, before any decoder spends work on it. The TS codec
// (src/graph/frame.ts checkShape) applies the same rule.
func checkShape(payload []byte) error {
	depth := 0
	for i := 0; i < len(payload); i++ {
		switch c := payload[i]; {
		case c == '"':
			i = stringEnd(payload, i)
		case c == '{' || c == '[':
			depth++
			if depth > maxDepth {
				return fmt.Errorf("nested deeper than %d", maxDepth)
			}
		case c == '}' || c == ']':
			depth--
		case c == '-' || (c >= '0' && c <= '9'):
			end := numberEnd(payload, i)
			if !integer(payload[i:end]) {
				return fmt.Errorf("number %.20q is not an integer of at most %d digits", payload[i:end], maxDigits)
			}
			i = end - 1
		}
	}
	return nil
}

// stringEnd is the index of the quote closing the string opened at open.
func stringEnd(payload []byte, open int) int {
	i := open + 1
	for ; i < len(payload) && payload[i] != '"'; i++ {
		if payload[i] == '\\' {
			i++
		}
	}
	return i
}

// numberEnd is the index after the number token starting at start.
func numberEnd(payload []byte, start int) int {
	i := start + 1
	for i < len(payload) && strings.IndexByte("0123456789+-.eE", payload[i]) >= 0 {
		i++
	}
	return i
}

func integer(token []byte) bool {
	if len(token) == 0 || len(token) > maxDigits || (token[0] == '0' && len(token) > 1) {
		return false
	}
	for _, c := range token {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Encode is the payload of one record: its JSON with object keys sorted, the
// form a worker writes.
func Encode(record any) ([]byte, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	value = emptyLists(value)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// emptyLists writes null as the empty list: the record types write null only
// for a nil slice, and no member of graph.schema.json is nullable.
func emptyLists(v any) any {
	switch v := v.(type) {
	case nil:
		return []any{}
	case []any:
		for i := range v {
			v[i] = emptyLists(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = emptyLists(v[k])
		}
	}
	return v
}
