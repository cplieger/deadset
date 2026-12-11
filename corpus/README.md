# Conformance corpus

Each directory under `fixtures/` is one fixture: an `expect.json` file and one rendering per language it lists. A Go rendering is one `go.txtar` archive, a Protocol Buffers rendering is one `proto.txtar` archive, and a TypeScript rendering is a `ts/` directory. A fixture may also carry `graph.json`: per language, the edges, roots, candidates and coverage its front end must emit, by public ref and reason, and the refs the core must decide live and dead; `TestGraphConformance` holds each front end to it. The expectation file names, in language-neutral terms, what an analyzer must and must not report for each logical name, and each rendering's `fixture.json` binds those names to a file and a line.

## Where the rules are

- [`corpus.json`](corpus.json) states the layout, the closed vocabularies an expectation draws from, the subject shapes and the runner: how a rendering is loaded and configured, how a logical name resolves, how a report answers each row, the closed world, the setup failures, the suppression phase and the results.
- [`expect.schema.json`](expect.schema.json) and [`fixture.schema.json`](fixture.schema.json) shape the two files of a fixture.
- A fixture may cite the analysis rules it pins in `rules`, each by its id on [the analysis pages](../contract/grammar/analysis.md).
- A fixture marked `pending` states a rule no analyzer implements yet. It is answered as any other and reported as pending until the rule lands.

## Running it

The `internal/corpus` Go package is the one runner and checker. `TestCorpus` in that package answers every fixture in every language it lists, and `tools/corpus` puts the runner and the checker on the command line:

- `go run ./tools/corpus run --language=LANG -- ANALYZER` answers every fixture rendered in the language through the analyzer's `analyze` and `print-retained` verbs, and the facts document `analyze --facts` writes where the fixture names `facts`, and writes the results. A product linked into its caller, as deadset's schema reader is, is answered through `corpus.Run` with an in-process `Analyzer` instead.
- `go run ./tools/corpus check` holds every fixture to the format, the vocabularies and the rule-coverage rule above.

`TestGraphConformance` holds each front end's emitted graph to the fixture's `graph.json`. `TestWitness` holds the shared analysis core to each fixture's `witnesses`, which name a subject the analysis must hold live, a dead neighbour and the reason the live one is held (a root class, an exemption class or a boundary role): the runner emits the fixture's graph, solves it in process and reads the reason from the core's explanation, so no analyzer supplies the hold it is checked against. A fixture that carries `graph.json`, analyzes an application and has rows naming such a pair names a witness for each language it lists. `TestInputRecord` varies one input of a fixture at a time and holds each fragment's `inputs` record to it.
