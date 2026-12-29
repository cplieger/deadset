# Protocol Buffers are no longer read

deadset reads Go, TypeScript and JavaScript. It no longer reads `.proto` files, so it no longer reports a message, field, enum value, service or RPC that no generated code uses. Go and TypeScript code generated from a schema is read as before: a file marked as generated keeps its declarations, unless `analysis.generated_files` is `include` or an edge of `deadset-edges.json` names them. With `include`, a generated enum value that no code names is reported, where the schema's reader held every value of an enum whose names hand code prints.

## What to change

- Remove the `proto` section from `deadset.json` and from a central configuration. A run that finds it ends with exit code 2 and `key "proto" is not implemented`.
- Remove `proto` from `analysis.languages` and `--languages`. A run that finds it ends with exit code 2.
- Remove the keys `DS18` and `DS1801` to `DS1805` from `severity`. A run that finds one ends with exit code 2.
- Remove `schema-option`, `schema-vendored` and `schema-default-value` from `exemptions.disabled`. A run that finds one ends with exit code 2.
- Remove the entries of `roots.patterns` that matched only schema symbols. An entry that begins with `proto://` matches nothing and is not reported, and one with a wildcard in place of the language is reported as `DS9004`.
- Remove the inline directives in Go and TypeScript files that name one of those codes. Each is reported as stale (`DS9003`). An entry of `deadset-ignore.json` or a row of `deadset-baseline.json` that names a `proto://` symbol binds nothing and is not reported, so it can go too.
- Remove the edges of `deadset-edges.json` that name a `proto://` symbol, or name the Go or TypeScript declaration that uses it instead. deadset cannot tell whether such a symbol exists, so the other side of the edge stays live for as long as the edge is there.
- Remove declared consumers that hold only `.proto` files. A run that finds one ends with exit code 3 and `setup failure: missing-consumer`.
- Remove deadset from the pipeline of a repository that holds only `.proto` files. A run there ends with exit code 3 and `setup failure: no-program`.

Expect code-scanning alerts to open once under a new category. The SARIF category names the languages of the run, so `deadset/go+proto/` becomes `deadset/go/` and `deadset/go+proto+ts/` becomes `deadset/go+ts/`. GitHub closes an alert only when the same tool uploads to the same category again, so an alert still open under an old category stays open until you [remove its configuration](https://docs.github.com/en/code-security/code-scanning/managing-code-scanning-alerts/resolving-code-scanning-alerts).

## What leaves the contract

- The codes `DS1801` to `DS1805` are retired and are never given to another kind.
- The language `proto`, the symbol kinds `message`, `service` and `rpc`, and the exemption classes `schema-option`, `schema-vendored` and `schema-default-value`.
- The notes `binding-unsupported`, `generation-config-unread`, `schema-findings-withheld`, `schema-unparsed`, `unbound-schema` and `unresolved-import`.
- The setup failures `missing-import-path`, `binding-undecodable` and `unsupported-language`, and `contract/generators.json`.
- `left_out` in the output of `deadset print-languages`, which was always empty.
- The boundary endpoints of the graph. The rules for declared edges between Go and TypeScript stay as they were and are now in [`contract/grammar/graph.md`](../../contract/grammar/graph.md).
- The column `takes_target_kind` of `contract/languages.json`, which was the same for every language, and the option `facts` of `contract/cli.json`.
- The two name forms only links to schemas spelled: a property of a module-level constant's literal, and a constituent of a discriminated union with `:case`.
