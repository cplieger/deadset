# Examples

Documents that are instances of the contract's JSON Schemas, and documents that are not. This
repository's own test suite validates every one of them, so a schema and the shapes it admits are
checked together.

## Layout

```text
examples/
  findings/<kind>.json    one finding per issue-kind family, an instance of contract/finding.schema.json
  reports/<state>.json    one report per envelope state, an instance of contract/report.schema.json
  scope/<shape>.json      one scope document per shape, an instance of contract/scope.schema.json
  describe/<state>.json   one describe document per conformance state, an instance of contract/describe.schema.json
  edges/<shape>.json      one edges document per shape, an instance of contract/edges.schema.json
  census/<shape>.json     one language census per shape, an instance of contract/census.schema.json
  negatives/<name>.json   a refused document, each violating exactly one constraint
  negatives/index.json    one row per refused document: its schema, its constraint, its instance path
```

## findings/

One document per family of the code space, named for the `kind` field it carries. The nine
families are the live ranges of [`../contract/kinds.json`](../../../../contract/kinds.json), so a family
gains an example when it gains a kind, and every example carries the `details` its own code
requires.

A finding here is a complete finding: every field
[`../contract/finding.schema.json`](../../../../contract/finding.schema.json) requires, the optional fields
a real analyzer writes where the subject has them, and values drawn from the contract's
vocabularies. The module and package paths are neutral: `example.com/app` for Go, `@example/app`
for TypeScript, `example.v1` for Protocol Buffers.

## reports/

One document per state a report envelope can be in: `clean.json` for a run with no findings,
`findings.json` for a run that reports some, `pending.json` for a run holding an edge evaluation
whose state is `dead`, `stale-suppressions.json` for a run whose suppressions no longer match,
`declared-gaps.json` for a run that declines capabilities the corpus covers,
`configuration-not-built.json` for a run that derived a configuration from the tree, could not
build it and dropped it from the matrix, `typescript-configurations.json` for a run whose matrix is
a set of compiler configurations rather than a set of platforms, with a configuration whose checker
left questions unanswered and a convention row it applied, `setup-records.json` for a run that
skipped a function holding a type error, classified test-support code and carries a note,
`merged.json` for the report a merge writes over two analyzers' reports,
`merged-kinds-per-language.json` for the same merge over a target whose Go code is an application
and whose TypeScript code is a library, and `merged-from-none.json` for the report of a run that
analyzed nothing because every analyzer found no program: it names no language and no input report.

Every finding inside a report here is also an instance of the finding schema on its own, and every
count in `totals` is the count of the array it describes.

A report a product commits as a fixture belongs in this directory too, so it is validated where
the schema lives rather than in the product that wrote it.

## scope/

The scope documents an analyzer accepts. `target-alone.json` names a target and nothing else, and
`target-and-consumers.json` names every member
[`../contract/scope.schema.json`](../../../../contract/scope.schema.json) declares: a target with its name
and role, a workspace file, one consumer with every member and one with its path alone. The
negatives whose row names that schema are the scope documents an analyzer refuses, so the two sets
together state what a conforming scope decoder accepts, and an analyzer runs its own decoder over
both. A decoder also refuses a key written twice in one object, which no schema keyword states, so
no document here carries one.

## describe/

The documents an analyzer's describe command writes. `conformance-recorded.json` carries the
analyzer's conformance record, and `conformance-not-recorded.json` omits the member, which is how
an analyzer that records no conformance run describes itself; an invoking product refuses both an
absent record and a result other than pass. The negatives whose row names
[`../contract/describe.schema.json`](../../../../contract/describe.schema.json) are the describe documents
a decoder refuses, a `null` conformance among them. A decoder also refuses a key written twice and
anything after the object, which no schema keyword states, so no document here carries one.

## edges/

The edges documents a product accepts. `declared.json` names every member
[`../contract/edges.schema.json`](../../../../contract/edges.schema.json) declares, and a reference whose
`*` sits inside a quoted component, which names one symbol. The negatives whose row names that
schema are the edges documents a product refuses. A decoder also refuses a key written twice in
one object, an edge identifier among them, which no schema keyword states, so no document here
carries one; the command-line vector `edge-identifier-written-twice-refused` does.

## census/

The documents the orchestrator's print-languages verb writes. `detected.json` is the census of a tree holding Go and TypeScript, `configured.json` one whose languages a repository configuration names, and `left-out.json` one that leaves a language out with a declared consumer. The negative whose row names [`../contract/census.schema.json`](../../../../contract/census.schema.json) is a census naming no language, which the verb never writes: a tree holding none ends it with a setup failure.

## negatives/

Each document is refused by the schema `index.json` names for it, at the instance location and by
the constraint that row names, and by nothing else. A document that stops being refused, or that
is refused somewhere else, is a document whose defect has drifted away from the constraint it
exists to exercise.

Two refusals of the contract are outside a schema's reach and are not here. A report whose
`analyzer.conformance.result` is `fail` is a valid instance that a merge refuses before it runs, and
a report whose `schema_version` falls outside the range a caller accepts is a valid instance a merge
refuses on admission. Both are decisions of the merge, which
[`../contract/grammar/merge.md`](../../../../contract/grammar/merge.md) states.
