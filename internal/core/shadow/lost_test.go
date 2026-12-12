package shadow

import "testing"

// Every ledger row a gap row names has the checkpoint that owes it.
func TestEveryGapLedgerRowHasItsOwner(t *testing.T) {
	t.Parallel()
	for language, rows := range gaps {
		for ledger := range rows {
			if owners[ledger] == "" {
				t.Errorf("%s gap %s names no owner", language, ledger)
			}
		}
	}
	for language, rows := range shapes {
		for ledger := range rows {
			if owners[ledger] == "" {
				t.Errorf("%s shape %s names no owner", language, ledger)
			}
		}
	}
}

// A local declaration is told by its name; an ambient one by its file or
// its block.
func TestShapesTellLocalAndAmbientDeclarations(t *testing.T) {
	t.Parallel()
	if !local("go://example.com/target#constants", "main.go", "unused") || local("go://example.com/target#busy.Pause", "busy.go", "busy.Pause") || local("go://example.com/target#x", "x.go", "") {
		t.Error("local misreads a Go declaration")
	}
	for _, c := range []struct{ ref, site string }{
		{"ts://@example/target/views.d.mts#spare", "views.d.mts"},
		{"ts://@example/target/main.ts#global.Window.chrome", "main.ts"},
		{"ts://@example/target/shims.d.ts#'*.vue'.meta", "shims.d.ts"},
		{"ts://@example/target/main.ts#'./registry.js'.Registry.unused", "main.ts"},
	} {
		if !ambient(c.ref, c.site, "") {
			t.Errorf("%s is not ambient", c.ref)
		}
	}
	if ambient("ts://@example/target/main.ts#spare", "main.ts", "spare") {
		t.Error("a module declaration reads as ambient")
	}
}
