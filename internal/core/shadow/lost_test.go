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

// An ambient declaration is told by its file or its block.
func TestShapesTellAmbientDeclarations(t *testing.T) {
	t.Parallel()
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
