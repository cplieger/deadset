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
	// errOversize is a frame whose length prefix exceeds MaxFrame.
	errOversize = errors.New("frame larger than 16 MiB")
	// errTruncated is a stream that ends inside a frame.
	errTruncated = errors.New("stream ends inside a frame")
	// errRecord is a payload that is not one record graph.schema.json admits.
	errRecord = errors.New("frame is not a graph record")
)

// readFrame reads one frame's payload: a 4-byte big-endian length, then that
// many bytes. It returns io.EOF only at a frame boundary.
func readFrame(r io.Reader) ([]byte, error) {
	var prefix [4]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, errTruncated
		}
		return nil, err
	}
	n := binary.BigEndian.Uint32(prefix[:])
	if n > MaxFrame {
		return nil, fmt.Errorf("%w: %d bytes", errOversize, n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, errTruncated
		}
		return nil, err
	}
	return payload, nil
}

// writeFrame writes payload as one frame.
func writeFrame(w io.Writer, payload []byte) error {
	if len(payload) > MaxFrame {
		return fmt.Errorf("%w: %d bytes", errOversize, len(payload))
	}
	frame := binary.BigEndian.AppendUint32(make([]byte, 0, 4+len(payload)), uint32(len(payload))) //nolint:gosec // bounded by MaxFrame above
	_, err := w.Write(append(frame, payload...))
	return err
}

// helloRecord is a worker's first record: its build identity.
type helloRecord struct {
	Type  string `json:"type"`
	Build string `json:"build"`
}

// failureRecord is a setup failure inside a worker.
type failureRecord struct {
	Type  string   `json:"type"`
	Class string   `json:"class"`
	Lines []string `json:"lines"`
}

// namesRecord is a chunk of a fragment's string table.
type namesRecord struct {
	Type    string      `json:"type"`
	Strings []graph.Str `json:"strings"`
	First   uint32      `json:"first"`
}

// fragmentRecord opens a fragment.
type fragmentRecord struct {
	Type string `json:"type"`
	graph.Fragment
}

// inputsPartRecord continues a fragment's input lists.
type inputsPartRecord struct {
	Type string `json:"type"`
	graph.InputsPart
}

// nodeRecord is a node.
type nodeRecord struct {
	Type string `json:"type"`
	graph.Node
}

// edgeRecord is an edge.
type edgeRecord struct {
	Type string `json:"type"`
	graph.Edge
}

// rootRecord is a root.
type rootRecord struct {
	Type string `json:"type"`
	graph.Root
}

// candidateRecord is a candidate.
type candidateRecord struct {
	Type string `json:"type"`
	graph.Candidate
}

// questionRecord is a question.
type questionRecord struct {
	Type string `json:"type"`
	graph.Question
}

// unreadRecord is an unread entry.
type unreadRecord struct {
	Type string `json:"type"`
	graph.Unread
}

// markRecord is an inline suppression directive.
type markRecord struct {
	Type string `json:"type"`
	graph.Mark
}

// noteRecord is a note.
type noteRecord struct {
	Type string `json:"type"`
	graph.Note
}

// completeRecord closes a fragment.
type completeRecord struct {
	Type   string       `json:"type"`
	Counts graph.Counts `json:"counts"`
}

// coverageRecord is chunk Index of the Total chunks of the coverage table.
type coverageRecord struct {
	Type    string                `json:"type"`
	Entries []graph.CoverageEntry `json:"entries"`
	Index   uint32                `json:"index"`
	Total   uint32                `json:"total"`
}

// reportRecord is one entry of a run section of the report.
type reportRecord struct {
	graph.ReportItem
	Type string `json:"type"`
}

// endRecord closes a transfer.
type endRecord struct {
	Type string `json:"type"`
}

// requestRecord is a chunk of one document of the request a worker reads on its
// standard input.
type requestRecord struct {
	Type     string `json:"type"`
	Document string `json:"document"`
	Text     string `json:"text"`
	Index    uint32 `json:"index"`
	Total    uint32 `json:"total"`
}

// endRequestRecord closes the request.
type endRequestRecord struct {
	Type string `json:"type"`
}

// records maps each record type to a new value of its Go type.
var records = map[string]func() any{
	"hello":       func() any { return &helloRecord{} },
	"failure":     func() any { return &failureRecord{} },
	"names":       func() any { return &namesRecord{} },
	"fragment":    func() any { return &fragmentRecord{} },
	"inputs-part": func() any { return &inputsPartRecord{} },
	"node":        func() any { return &nodeRecord{} },
	"edge":        func() any { return &edgeRecord{} },
	"root":        func() any { return &rootRecord{} },
	"candidate":   func() any { return &candidateRecord{} },
	"question":    func() any { return &questionRecord{} },
	"unread":      func() any { return &unreadRecord{} },
	"mark":        func() any { return &markRecord{} },
	"note":        func() any { return &noteRecord{} },
	"complete":    func() any { return &completeRecord{} },
	"coverage":    func() any { return &coverageRecord{} },
	"report":      func() any { return &reportRecord{} },
	"end":         func() any { return &endRecord{} },
	"request":     func() any { return &requestRecord{} },
	"end-request": func() any { return &endRequestRecord{} },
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
		return nil, fmt.Errorf("%w: %w", errRecord, refused)
	}
	value, err := document.Decode(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errRecord, err)
	}
	object, _ := value.(map[string]any)
	kind, _ := object["type"].(string)
	schema, known := schemas[kind]
	if !known {
		return nil, fmt.Errorf("%w: no record type %q", errRecord, kind)
	}
	if refused := schema.FirstRefusal(value); refused != nil {
		return nil, fmt.Errorf("%w: %s: %w", errRecord, kind, refused)
	}
	record := records[kind]()
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(record); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", errRecord, kind, err)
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
