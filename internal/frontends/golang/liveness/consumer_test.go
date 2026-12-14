package liveness

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/deadset/v2/internal/frontends/golang/facts"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/inventory"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/load"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/roots"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/scope"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport"
	"github.com/cplieger/deadset/v2/internal/frontends/golang/testsupport/sandbox"
	"golang.org/x/tools/txtar"
)

// consumerFixture is the corpus fixture whose two modules are a target and a
// consumer of it, and the path its Go rendering lives at.
const (
	corpusFixture  = "unused-exported-consumer"
	corpusArchive  = "corpus/fixtures/" + corpusFixture + "/go.txtar"
	fixtureTarget  = "target"
	fixtureConsume = "consumer"
)

// extractArchive writes one txtar archive's files into a temporary directory and
// returns that directory. The archive comes from the caller rather than from
// testdata, so the published corpus and this package's own fixtures extract
// through one function.
func extractArchive(t *testing.T, name string, body []byte) string {
	t.Helper()
	parsed := txtar.Parse(body)
	dir := sandbox.Dir(t)
	for _, f := range parsed.Files {
		at := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := sandbox.MkdirAll(filepath.Dir(at), 0o750); err != nil {
			t.Fatalf("Setup: create %s of %s: %v", filepath.Dir(at), name, err)
		}
		if err := sandbox.WriteFile(at, f.Data, 0o600); err != nil {
			t.Fatalf("Setup: write %s of %s: %v", at, name, err)
		}
	}
	return dir
}

// loadTwoModules loads the target and the named consumer directories of an
// extracted archive under one configuration, and returns the result with the
// target root.
func loadTwoModules(t *testing.T, dir string, consumers ...string) (*load.Result, string) {
	t.Helper()
	doc := scope.Document{Target: scope.Module{Path: filepath.Join(dir, fixtureTarget)}}
	for _, name := range consumers {
		doc.Consumers = append(doc.Consumers,
			scope.Module{Path: filepath.Join(dir, name)})
	}
	result, err := load.NewMatrix(testsupport.Topology(t.Context(), t, doc)).Load(t.Context(), &load.Configuration{ID: "linux-amd64", OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatalf("Setup: load %s with consumers %v: %v", dir, consumers, err)
	}
	return &result, doc.Target.Path
}

// passes runs the enumeration, the reference pass and the root detection over one
// loaded configuration, which is the order the analysis runs them in.
func passes(t *testing.T, result *load.Result, root string) ([]inventory.Symbol, []facts.Reference, []roots.Root) {
	t.Helper()
	symbols, rs, err := inventoryOf(result, root, os.ReadFile)
	if err != nil {
		t.Fatalf("Symbols() error: %v", err)
	}
	refs, _, err := facts.References(result, rs, symbols, roots.TestClasses{})
	if err != nil {
		t.Fatalf("References() error: %v", err)
	}
	roots, _ := roots.Roots(result, rs, symbols, roots.RootOptions{})
	return symbols, refs, roots
}

// named maps each symbol's identifier to the name a test reads it by.
func named(symbols []inventory.Symbol) map[inventory.SymbolID]string {
	names := make(map[inventory.SymbolID]string, len(symbols))
	for _, s := range symbols {
		names[s.ID] = s.Name
	}
	return names
}

func TestReferencesRecordsWhatALoadedConsumerReferences(t *testing.T) {
	t.Parallel()
	dir := extractArchive(t, "consumer.txtar", mustReadTestdata(t, "consumer.txtar"))
	result, root := loadTwoModules(t, dir, fixtureConsume)
	symbols, refs, _ := passes(t, result, root)
	names := named(symbols)

	type made struct {
		consumer string
		from     string
		to       string
		file     string
		build    load.Build
		test     bool
	}
	var fromConsumer []made
	for _, r := range refs {
		if r.Consumer == "" {
			continue
		}
		fromConsumer = append(fromConsumer, made{
			consumer: r.Consumer,
			from:     names[r.From],
			to:       names[r.To],
			file:     r.Pos.Filename,
			build:    r.Build,
			test:     r.Test,
		})
	}

	// A consumer's reference carries the consumer's module path, no referencing
	// declaration, because the consumer's declarations are not the inventory's, and
	// a position relative to the consumer's own module root. Its Test flag is the
	// language's own rule applied to the consumer's file, as it is for the target,
	// and its imports of the target's package are references too.
	want := []made{
		{consumer: "example.com/consumer", to: "example.com/target", file: "main.go", build: load.ConsumerBuild},
		{consumer: "example.com/consumer", to: "UsedByConsumer", file: "main.go", build: load.ConsumerBuild},
		{consumer: "example.com/consumer", to: "example.com/target", file: "main_test.go", build: load.ConsumerBuild, test: true},
		{consumer: "example.com/consumer", to: "UsedByConsumerTest", file: "main_test.go", build: load.ConsumerBuild, test: true},
	}
	if !slices.Equal(fromConsumer, want) {
		t.Errorf("References() recorded %+v from the consumer, want %+v", fromConsumer, want)
	}

	// The target's own references carry no consumer and stay relative to the
	// target root, so nothing of the target's rendering moved.
	for _, r := range refs {
		if r.Consumer != "" {
			continue
		}
		if r.From == "" {
			t.Errorf("References() recorded a reference to %s with no consumer and no referencing declaration", names[r.To])
		}
		if strings.HasPrefix(r.Pos.Filename, "..") {
			t.Errorf("References() rendered the target's own reference at %s, want a path inside the target", r.Pos.Filename)
		}
	}
}

func TestReferencesRendersAUnitsOwnConsumerAgainstItsModuleRoot(t *testing.T) {
	t.Parallel()
	dir := extractArchive(t, "unit-own-consumers.txtar", mustReadTestdata(t, "unit-own-consumers.txtar"))

	// A reference from the module's own packages outside its loaded ones names its
	// file relative to the module root, as any consumer's does, wherever the target
	// root lies against that module.
	cases := map[string]struct {
		target, module string
		want           []string
	}{
		"module at the target root": {
			target: "rooted", module: "example.com/app",
			want: []string{
				"Back node_modules/helper/helper.go", "Shown _examples/demo/main.go",
				"example.com/app/lib _examples/demo/main.go", "example.com/app/lib node_modules/helper/helper.go",
			},
		},
		"module below a walked target": {
			target: "walked", module: "example.com/app",
			want: []string{
				"Back node_modules/helper/helper.go", "Shown _examples/demo/main.go",
				"example.com/app/lib _examples/demo/main.go", "example.com/app/lib node_modules/helper/helper.go",
			},
		},
		"module above the target": {
			target: "governed/pkg", module: "example.com/m",
			want: []string{"Shown pkg/_examples/demo/main.go", "example.com/m/pkg/lib pkg/_examples/demo/main.go"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := scope.Document{Target: scope.Module{Path: filepath.Join(dir, filepath.FromSlash(tc.target))}}
			result, err := load.NewMatrix(testsupport.Topology(t.Context(), t, doc)).Load(t.Context(), &load.Configuration{ID: "linux-amd64", OS: "linux", Arch: "amd64"})
			if err != nil {
				t.Fatalf("Setup: load %s: %v", tc.target, err)
			}
			symbols, refs, _ := passes(t, &result, doc.Target.Path)
			names := named(symbols)
			var got []string
			for _, r := range refs {
				if r.Consumer == tc.module {
					got = append(got, names[r.To]+" "+r.Pos.Filename)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("References(%s) recorded %q from the module's own consumer, want %q", tc.target, got, tc.want)
			}
		})
	}
}

// mustReadTestdata returns the bytes of one archive under testdata.
func mustReadTestdata(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("Setup: read testdata/%s: %v", name, err)
	}
	return body
}
