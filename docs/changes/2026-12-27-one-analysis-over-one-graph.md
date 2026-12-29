# One analysis over one graph

## What changes

- deadset reads every language of a run into one graph and decides liveness, confidence and components in one pass over it. The Go front end runs in the `deadset` process. JavaScript and TypeScript are read by the `deadset-ts` worker, which deadset looks up on `PATH` and starts in the target root with a clean environment; the worker sends its graph back to the host and decides nothing itself. A declaration that one language uses and another declares, such as a generated Go type and its schema field, is decided once, in the same component.
- `deadset-go` is gone, and the `deadset-ts` command is no longer run by hand: it takes no arguments and speaks only to the host. `@cplieger/deadset-ts` has no library API (no `exports` map, no `jsr.json`). The run classes `missing-analyzer` and `unadmitted-analyzer` are replaced by `missing-frontend` (the worker is not found or does not start) and `frontend-version` (the worker is of another build than the host; the line names both builds and the install command). A worker that fails for a cause deadset has no class for ends the run with `run failure: frontend-failed`.
- `--run-dir` is removed. `deadset analyze` writes the report on standard output in the formats `--formats` names, writes SARIF to the path `--sarif` names, and writes the baseline with `--baseline-write=on`. A workflow that read `$RUN/report.json` and `$RUN/report.json.sarif` reads standard output and the `--sarif` path instead.
- Exit code 4 (pending) is retired, and so is the `unresolved-edge` failure class: one pass decides both sides of every edge, so no finding waits on another report. An edges-file side whose package was not read holds the other side live and reports nothing about the edge.
- Contract 8.2.0, report schema 11.0.0: the report loses `merged_from`, `edge_evaluations`, `declared_gaps`, `analyzer.schema_versions_accepted` and `totals.pending`, and a finding or stale-suppression record no longer carries `analyzer`. A reader of 10.0.0 reports drops those members; per-language counts come from each finding's `language`.
- SARIF: one run per log, the product's (`tool.driver.name` `deadset`, `automationDetails.id` `deadset/<languages joined by +>/`); the log carries no `properties` of its own. Code-scanning categories change from `deadset/go/` and `deadset/ts/` to the run's language set, and the tool GitHub shows from `deadset-go` and `deadset-ts` to `deadset`, so the first upload after upgrading opens its alerts anew. GitHub closes an alert only when the same tool uploads to the same category again, so an alert still open under an old category stays open until you [remove its configuration](https://docs.github.com/en/code-security/code-scanning/managing-code-scanning-alerts/resolving-code-scanning-alerts).
- The summary line drops its analyzer lines, the `pending` count and the `across <languages>` tail. The configurations deadset could not build are listed only in the report's `configurations_not_built`, no longer on standard error.
- The contract describes the graph every front end writes: [`contract/graph.schema.json`](../../contract/graph.schema.json) and [`contract/grammar/graph.md`](../../contract/grammar/graph.md). The merge page is gone: the report order lives in graph.md, the unmatched-root rule in symbol-ref.md's pattern rule.
- A language a `roots.patterns` entry declares retained publishes no DS1501 or DS1502 about the declarations the entry roots, and an ignore entry naming one of those findings reads dormant, not stale.

## explain

- `deadset explain <ref>` replaces `deadset-go explain` and `deadset-ts explain`. It runs the analysis `analyze` would run (`--target`, `--scope`, `--central`, `--languages`, `--min-confidence`) and prints, for the declarations one public ref names, whether the ref is live, the facts each declaration holds and the path that gives it its strongest fact, back to its root, exemption or record, across languages. It lists the findings about the ref, and each one a dial or a record withholds with what withholds it. The analyzers' `--why`, `--why-live` and `--why-not` spellings are gone: the ref is the one argument, and a ref no declaration carries exits 2 with the refs that contain it.

## Installing a dev tag

- Dev tags from this release on pair the `deadset` host with a `deadset-ts` worker packed from the same tag: [`docs/install-dev.md`](../install-dev.md) gives the commands (clone the tag, `npm ci`, `npm version --no-git-tag-version <tag without v>`, `npm pack`, `npm install --global --ignore-scripts <tarball>`, `go install github.com/cplieger/deadset/v2/cmd/deadset@<tag>`). Nothing publishes `@cplieger/deadset-ts` from this repository; the last published set (deadset v2.0.0-dev.59, deadset-go v2.0.0-dev.79, deadset-ts 8.0.0-dev.36) stays the supported install.
- The deadset-ts package in this repository has the version `0.0.0-devel` until a release sets one, and `npm pack` writes `src/build-id.json` into the package, naming the release version or `devel+<commit>`; `BUILD_ID_DIGITS=12 npm pack` names the 12-digit commit instead, the form a deadset installed from a pseudo-version carries.

## Other changes

- `--template` and `--central` are read only from a regular file of at most 16 MiB (16,777,216 bytes): a named pipe, a device or a larger file ends the run with exit code 2 before any analysis, where a template was read whole however large and a named pipe with no writer stalled the run.
- Checking a JSON document against its schema (`deadset.json`, the other configuration files and the reports deadset reads) takes time and memory in proportion to the document. Before, each value under a member named with a long string copied that name, so a 259 KiB file of one 64 KiB member name over 50,000 list items took 3.4 GiB and about 4 seconds to read; it now takes about 5 MiB.
- No file of the target fills the memory: a Go source file larger than 128 MiB ends the run with exit code 3 and `run failure: unreadable-source`, naming the file, and a `package.json` larger than 16 MiB names no package. A larger file a template pattern matches is read as no template, and a named pipe under a source's name is refused, where its read stalled the run.
- A machine that refuses deadset a file or a process it needs ends the run with exit code 3 and `run failure: unreadable-source`, in the graph's own reads too, so a loaded machine never changes what is reported.
- Code that does not compile is named as the project's fault. A Go file of the target that does not parse, or a declared consumer that does not compile, ends the run with exit code 3 and the new class `setup failure: source-not-compiled`. A platform deadset chose itself is left out instead, where the code of another one loads. A `go.mod` that names no module ends it with `unreadable-configuration`, and a module that is not downloaded with `missing-module`. Before, each ended with `run failure: product-fault` and the advice to reinstall deadset.
- `deadset.json` can name no program: the run starts none a repository names, whatever `providers.analyzers` holds.
- A Go package that only its own tests use stays test-support code when one of its files does not type-check. Before, the declaration the type error skipped made the package production code, so the functions its tests call were reported as exports only tests reference (DS1102) and its tests as tests of dead code (DS1103).
- With `analysis.generated_files: include`, a finding about a declaration of a generated file carries fixability `none` in every language.
- An ignore or baseline record of a code its mechanism cannot name binds nothing, and the stale message of such a record in Go says "which no suppression can name", as TypeScript's did.

## What deadset publishes differently

The differences below are those against deadset v2.0.0-dev.59 with deadset-go v2.0.0-dev.79 and deadset-ts 8.0.0-dev.34, over the conformance corpus, the five repositories of this project and eight others.

### Findings that were wrong

- Go, DS1403: a result a package below `testdata` or `node_modules`, or a loaded consumer, reads is read. Before, a function whose only reader was such a package was reported as having a result every caller drops.
- Go, DS1101: a method a type assertion finds on a value a test file converts to another interface is used.
- Go, DS1301 and DS1403: a variable or a result two platforms declare is judged for both where one shared line writes, reads or drops it for both. Before, it was called deletable on one of them, which would have broken that line.

### Findings that are new

- Go, DS1103: a library's test that calls a method of an unexported type nothing exported hands out is a test of dead code when all it tests is dead (case `library-method-of-a-type-nobody-hands-out`). Before, such a method counted as published.

### Findings no longer reported, or reported at a lower confidence

Each is held by a rule that keeps a declaration live where the earlier analyzers' separate passes could prove it dead, so it is never a wrong deletion; the finding the earlier releases gave was true.

- Go, DS1101 and DS1102: a method several declarations hold through one exemption is held by each holder alone (corpus `errors-as-asserts-an-interface`: `busy.Remaining` DS1101; `errors-duck-typing-through-an-interface`: `rejected.Unwrap` DS1101).
- Go, DS1002: a test-file declaration a test reaches is live test code (corpus `test-reached-code-test-file-helpers`: `base`, `helper`).
- Go, DS1501: a reference from another package counts as an outside use whether its source is live or dead (corpus `satisfaction-assertion-published-interface`: `InternalInterface`).
- TypeScript, DS1002: a mark holds the declaration in the marked view (corpus `declaration-file-beside-an-edge-side`: `helper`).
- TypeScript, DS1001: a type query of a namespace object reads every export, so the exports only a type query of a type-only namespace import names are held (`typedUsed`, `typedSpare`).
- TypeScript, DS1501: a type a body names only through an unexported helper is held exported.
- Lowered to `possible`, so withheld at the default minimum: Go `Inner.Loud` DS1101 (corpus `enum-group-value-an-importer-holds`, promoted through an exported struct's embedded field), `ClientFile` DS1602 (`published-package-note`, `target-kind-per-language-go-application`), `TemplateFile` DS1602 (`unlinked-application-package`), `counter.Mode` DS1003 (`encoding-reflection`): the component cap and the inherited ceiling take the lowest confidence of the component's roots, including the components an exemption splits.

### Suppressions that become stale or dormant

- Go: a function that calls itself and that only tests of dead code call is reported under DS1102 and no longer under DS1002 or DS1101, because its own call is no reference. A record that names the old code becomes stale.
- A directive on a declaration a type error holds is dormant, not stale (corpus `stale-suppression-names-each-confidence-beside`: `BrokenDirective`): the declaration is held whole, so the directive can neither bind nor be proven unused.
