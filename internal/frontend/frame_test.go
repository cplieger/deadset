package frontend

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/contract"
	"github.com/cplieger/deadset/v2/internal/graph"
)

func goldens(t *testing.T) map[string][]byte {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "frames", "*.frame"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("Setup: no golden frames: %v", err)
	}
	out := map[string][]byte{}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		out[strings.TrimSuffix(filepath.Base(p), ".frame")] = data
	}
	return out
}

// TestEveryGoldenFrameDecodesAndEncodesBackByteForByte reads each shared golden
// frame, the same files the TypeScript codec is tested against, and writes it
// back: one record type per frame and every string form.
func TestEveryGoldenFrameDecodesAndEncodesBackByteForByte(t *testing.T) {
	t.Parallel()
	seen := map[reflect.Type]bool{}
	for name, frame := range goldens(t) {
		payload, err := readFrame(bytes.NewReader(frame))
		if err != nil {
			t.Errorf("%s: ReadFrame: %v", name, err)
			continue
		}
		record, err := Decode(payload)
		if err != nil {
			t.Errorf("%s: Decode: %v", name, err)
			continue
		}
		var out bytes.Buffer
		encoded, err := Encode(record)
		if err == nil {
			err = writeFrame(&out, encoded)
		}
		if err != nil {
			t.Errorf("%s: Encode: %v", name, err)
			continue
		}
		if !bytes.Equal(out.Bytes(), frame) {
			t.Errorf("%s: written back as\n%s\nwant\n%s", name, out.Bytes()[4:], frame[4:])
		}
		seen[reflect.TypeOf(record)] = true
	}
	for kind, construct := range records {
		if !seen[reflect.TypeOf(construct())] {
			t.Errorf("no golden frame holds a %s record", kind)
		}
	}
}

func TestTheGoldenStringsKeepTheirForms(t *testing.T) {
	t.Parallel()
	frames := goldens(t)
	strs := func(name string) []graph.Str {
		payload, err := readFrame(bytes.NewReader(frames[name]))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		record, err := Decode(payload)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return record.(*namesRecord).Strings
	}
	utf16 := strs("names-utf16")
	if want := (graph.Str{Value: "\x00a\xd8\x00", Form: graph.FormUTF16}); utf16[0] != want {
		t.Errorf("names-utf16[0] = %+v, want %+v", utf16[0], want)
	}
	if utf16[2] != graph.Text("pair \U0001F600 kept") {
		t.Errorf("names-utf16[2] = %+v, want a surrogate pair as text", utf16[2])
	}
	raw := strs("names-bytes")
	if raw[0] != graph.Bytes("\xff") || raw[0].Form != graph.FormBytes {
		t.Errorf("names-bytes[0] = %+v, want the byte 0xff", raw[0])
	}
}

func TestDecodeRefusesWhatTheSchemaRefuses(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"an unknown type":                  `{"type":"cache"}`,
		"no type":                          `{}`,
		"a type that is not a string":      `{"type":1}`,
		"a payload that is not an object":  `["end"]`,
		"a payload nested past the bound":  `{"type":"names","first":0,"strings":[[[[[[[["a"]]]]]]]]}`,
		"a number with a fraction":         `{"type":"names","first":0.0,"strings":[]}`,
		"a number with an exponent":        `{"type":"names","first":0e0,"strings":[]}`,
		"a number with a leading zero":     `{"type":"names","first":01,"strings":[]}`,
		"a number of 11 digits":            `{"type":"names","first":10000000000,"strings":[]}`,
		"a local id at 2^31 - 1":           `{"type":"root","node":2147483647,"tier":"caller","caller":"observed","reason":0,"gives":["reached"]}`,
		"an unknown member":                `{"type":"end","extra":1}`,
		"a missing member":                 `{"type":"hello"}`,
		"a lone surrogate as text":         `{"type":"names","first":0,"strings":["a\ud800"]}`,
		"a well-formed utf16 form":         `{"type":"names","first":0,"strings":[{"utf16":"AGE="}]}`,
		"a bytes form that is UTF-8":       `{"type":"names","first":0,"strings":[{"bytes":"YQ=="}]}`,
		"a form that is not base64":        `{"type":"names","first":0,"strings":[{"bytes":"!!"}]}`,
		"an id at 2^31":                    `{"type":"root","node":2147483648,"tier":"caller","caller":"observed","reason":0,"gives":["reached"]}`,
		"an unknown fact":                  `{"type":"root","node":0,"tier":"caller","caller":"observed","reason":0,"gives":["seen"]}`,
		"two endpoint forms":               `{"type":"edge","from":{"node":0,"remote":{"language":0,"package":0,"reading":0,"ref":0}},"to":{"node":1},"kind":"requires","tier":"caller","reason":0,"test":false}`,
		"a value of the wrong type":        `{"type":"complete","counts":"all"}`,
		"a member named twice":             `{"type":"end","type":"end"}`,
		"data after the record":            `{"type":"end"} {}`,
		"an empty candidate condition":     `{"type":"candidate","id":0,"subject":{"node":0},"code":0,"site":{"path":0,"line":1,"column":1},"condition":[]}`,
		"a coverage state outside the set": `{"type":"coverage","entries":[{"subject":"a","configuration":"b","state":"partial"}]}`,
	}
	for name, payload := range cases {
		if _, err := Decode([]byte(payload)); !errors.Is(err, errRecord) {
			t.Errorf("%s: Decode gives %v, want ErrRecord", name, err)
		}
	}
}

// TestDecodeRefusesDeepNestingBeforeDecoding sends a frame of 400 nested
// objects under long keys, which a decoder that names each value by its JSON
// Pointer allocates gigabytes for, and requires a refusal within a few frames
// of allocation. It runs alone, so the allocation it reads is its own.
func TestDecodeRefusesDeepNestingBeforeDecoding(t *testing.T) {
	const depth = 400
	open := `{"` + strings.Repeat("k", (MaxFrame-100)/depth-6) + `":`
	payload := []byte(`{"type":"names","first":0,"strings":` + strings.Repeat(open, depth) + "1" + strings.Repeat("}", depth) + "}")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := Decode(payload)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, errRecord) {
		t.Fatalf("Decode gives %v, want ErrRecord", err)
	}
	if spent := after.TotalAlloc - before.TotalAlloc; spent > 4*MaxFrame {
		t.Errorf("Decode allocated %d MiB for one %d MiB frame", spent>>20, len(payload)>>20)
	}
}

// TestDecodeSpendsNoCopyOfANamePerItem sends a frame of one 64 KiB member
// name over 50,000 items, which a decoder that names each value by its JSON
// Pointer allocates gigabytes for, and bounds what Decode allocates. It runs
// alone, so the allocation it reads is its own.
func TestDecodeSpendsNoCopyOfANamePerItem(t *testing.T) {
	payload := []byte(`{"type":"end","` + strings.Repeat("k", 64<<10) + `":[` + strings.Repeat("0,", 49_999) + `0]}`)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err := Decode(payload)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, errRecord) {
		t.Fatalf("Decode gives %v, want ErrRecord", err)
	}
	if spent := after.TotalAlloc - before.TotalAlloc; spent > 16<<20 {
		t.Errorf("Decode allocated %d MiB for one %d KiB frame", spent>>20, len(payload)>>10)
	}
}

// TestEncodeWritesANilListAsEmpty encodes records whose required lists are
// nil, as a builder of records leaves them, and requires Decode to accept each.
func TestEncodeWritesANilListAsEmpty(t *testing.T) {
	t.Parallel()
	for _, record := range []any{
		&failureRecord{Type: "failure", Class: "setup"},
		&namesRecord{Type: "names"},
		&fragmentRecord{Type: "fragment", Configurations: []graph.Str{graph.Text("c")}},
		&inputsPartRecord{Type: "inputs-part"},
		&nodeRecord{Type: "node"},
		&coverageRecord{Type: "coverage", Total: 1},
	} {
		payload, err := Encode(record)
		if err != nil {
			t.Fatalf("Encode(%T): %v", record, err)
		}
		if _, err := Decode(payload); err != nil {
			t.Errorf("Decode(Encode(%T)) = %v; payload %s", record, err, payload)
		}
	}
}

// TestEverySchemaRecordTypeHasAGoType ties the schema's oneOf to the records
// map, so a record type added to one is decoded by the other.
func TestEverySchemaRecordTypeHasAGoType(t *testing.T) {
	t.Parallel()
	data, err := fs.ReadFile(contract.FS, "contract/graph.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		OneOf []struct {
			Ref string `json:"$ref"`
		} `json:"oneOf"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, alt := range schema.OneOf {
		got = append(got, strings.TrimPrefix(alt.Ref, "#/$defs/record-"))
	}
	slices.Sort(got)
	if want := slices.Sorted(maps.Keys(records)); !slices.Equal(got, want) {
		t.Errorf("graph.schema.json oneOf names %v, the records map %v", got, want)
	}
}

func TestReadFrameRefusesAnOversizeOrTruncatedFrame(t *testing.T) {
	t.Parallel()
	if _, err := readFrame(bytes.NewReader([]byte{0x01, 0x00, 0x00, 0x01})); !errors.Is(err, errOversize) {
		t.Errorf("a 16 MiB + 1 prefix gives %v, want ErrOversize", err)
	}
	if _, err := readFrame(bytes.NewReader([]byte{0x00, 0x00})); !errors.Is(err, errTruncated) {
		t.Errorf("half a prefix gives %v, want ErrTruncated", err)
	}
	if _, err := readFrame(bytes.NewReader([]byte{0x00, 0x00, 0x00, 0x05, '{'})); !errors.Is(err, errTruncated) {
		t.Errorf("a short payload gives %v, want ErrTruncated", err)
	}
	if _, err := readFrame(bytes.NewReader(nil)); !errors.Is(err, io.EOF) {
		t.Errorf("an empty stream gives %v, want io.EOF at a frame boundary", err)
	}
	if err := writeFrame(io.Discard, make([]byte, MaxFrame+1)); !errors.Is(err, errOversize) {
		t.Errorf("writing 16 MiB + 1 gives %v, want ErrOversize", err)
	}
	var buf bytes.Buffer
	if err := writeFrame(&buf, make([]byte, MaxFrame)); err != nil {
		t.Fatalf("writing exactly 16 MiB: %v", err)
	}
	if payload, err := readFrame(&buf); err != nil || len(payload) != MaxFrame {
		t.Errorf("reading exactly 16 MiB gives %d bytes, %v", len(payload), err)
	}
}

// TestAStringTableLargerThanOneFrameTravelsInChunks sends a table that no single
// frame holds as several names records and rebuilds it in a builder.
func TestAStringTableLargerThanOneFrameTravelsInChunks(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 1<<20)
	table := make([]graph.Str, 20)
	for i := range table {
		table[i] = graph.Text(long + string(rune('a'+i)))
	}
	if whole, _ := Encode(&namesRecord{Type: "names", Strings: table}); len(whole) <= MaxFrame {
		t.Fatalf("Setup: the table encodes to %d bytes, want more than one frame", len(whole))
	}
	var stream bytes.Buffer
	for first := 0; first < len(table); first += 8 {
		end := min(first+8, len(table))
		payload, err := Encode(&namesRecord{Type: "names", First: uint32(first), Strings: table[first:end]})
		if err != nil {
			t.Fatal(err)
		}
		if err := writeFrame(&stream, payload); err != nil {
			t.Fatal(err)
		}
	}
	b := graph.NewBuilder("test", func(*graph.Built) error { return nil })
	fb, err := b.Fragment(&graph.Fragment{
		Key:            graph.FragmentKey{Language: graph.Text("go"), Package: graph.Text("p"), Reading: graph.Text("r")},
		Configurations: []graph.Str{graph.Text("r")},
	})
	if err != nil {
		t.Fatal(err)
	}
	chunks := uint32(0)
	for {
		payload, err := readFrame(&stream)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		record, err := Decode(payload)
		if err != nil {
			t.Fatal(err)
		}
		n := record.(*namesRecord)
		if err := fb.Names(n.First, n.Strings); err != nil {
			t.Fatal(err)
		}
		chunks++
	}
	if err := fb.Complete(graph.Counts{Names: chunks}); err != nil {
		t.Fatalf("Complete after %d chunks: %v", chunks, err)
	}
}
