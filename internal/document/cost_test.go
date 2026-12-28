package document

import (
	"runtime"
	"strings"
	"testing"
)

// wideUnderALongName is one member of a 64 KiB name over 50,000 items, the
// shape whose every item a walk naming each value by its JSON Pointer spends
// a copy of the name on.
func wideUnderALongName(item string) []byte {
	return []byte(`{"` + strings.Repeat("k", 64<<10) + `":[` + strings.Repeat(item+",", 49_999) + item + `]}`)
}

// allocated is the bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestTheCostOfAValueDoesNotGrowWithTheNameItSitsUnder decodes and checks
// the wide array under a long name, its items passing and then each one
// refused, and bounds what each walk allocates, CheckValue's with every
// refusal's place compared to a pointer. It runs alone, so the
// allocation it reads is its own.
func TestTheCostOfAValueDoesNotGrowWithTheNameItSitsUnder(t *testing.T) {
	schema, err := CompileBytes("open", []byte(`{"type": "object", "additionalProperties": {"type": "array", "items": {"type": "integer"}}}`))
	if err != nil {
		t.Fatalf("Setup: CompileBytes = %v", err)
	}
	for _, c := range []struct {
		item    string
		refused bool
	}{{"0", false}, {`"a"`, true}} {
		payload := wideUnderALongName(c.item)
		var value any
		spent := allocated(func() { value, err = Decode(payload) })
		if err != nil {
			t.Fatalf("Decode(items %s) = %v", c.item, err)
		}
		if spent > 16<<20 {
			t.Errorf("Decode(items %s) allocated %d MiB for a %d KiB document", c.item, spent>>20, len(payload)>>10)
		}
		var refused *Error
		spent = allocated(func() { refused = schema.FirstRefusal(value) })
		if (refused != nil) != c.refused || refused != nil && refused.Pointer != "/"+strings.Repeat("k", 64<<10)+"/0" {
			t.Fatalf("FirstRefusal(items %s) = %.80v, want a refusal %v at the first item", c.item, refused, c.refused)
		}
		if spent > 64<<20 {
			t.Errorf("FirstRefusal(items %s) allocated %d MiB for a %d KiB document", c.item, spent>>20, len(payload)>>10)
		}
		var found Refusals
		var atVersion int
		spent = allocated(func() {
			found = schema.CheckValue(value)
			for i := range found.Len() {
				if found.IsAt(i, "/schema_version") {
					atVersion++
				}
			}
		})
		if want := map[bool]int{false: 0, true: 50_000}[c.refused]; found.Len() != want || atVersion != 0 {
			t.Fatalf("CheckValue(items %s) = %d refusals, %d at /schema_version, want %d and none", c.item, found.Len(), atVersion, want)
		}
		if spent > 64<<20 {
			t.Errorf("CheckValue(items %s) allocated %d MiB for a %d KiB document", c.item, spent>>20, len(payload)>>10)
		}
	}
}
