package golang_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestAHandSerializerCallHoldsTheSchemaFieldsItEncodes holds bindings.15
// across the boundary: proto.Marshal of an Envelope reads every field the
// message reaches, Item.text included, which no Go code names, so the schema
// reports no field of Envelope or Item unread.
func TestAHandSerializerCallHoldsTheSchemaFieldsItEncodes(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(archiveModule(t, "serializer-reads.txtar"), "target")
	writeDocument(t, dir, repositoryDocument, `{"target": {"kind": "application"}}`)
	for _, found := range reportOfDir(t, dir, "--languages=go,proto", "--min-confidence=possible").Findings {
		if found.Code == "DS1802" && (strings.HasPrefix(found.Symbol.Name, "Item.") || strings.HasPrefix(found.Symbol.Name, "Envelope.")) {
			t.Errorf("%s is %s %s (%s), want it held by the encoding call", found.Symbol.Ref, found.Code, found.Confidence, found.Message)
		}
	}
}
