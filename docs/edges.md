# Cross-language edges

A cross-language edge declares that one symbol exists because a symbol in another language uses it. The shape it exists for is a Go type whose only consumer is the TypeScript client generated from it. Nothing in the Go program references the type, so a Go analysis alone reports it as unused. Nothing in the TypeScript program declares it, so a TypeScript analysis alone cannot say whether it is still needed. This page is for a maintainer declaring an edge.

An edge is a pair of language-tagged symbol references. The pair names no language in its own shape, so a further language joins without a change of form. A maintainer or a code generator declares an edge, and nothing infers one. The source is `contract/grammar/boundary.md`, the `edge` scheme.

No front end reads an edge. Each front end sends its language's declarations into one graph, and the host reads the edges document and links the two sides there, so one reachability pass decides both languages together. The source is `contract/grammar/boundary.md`, Linking.

## The edges document

The edges document is `deadset-edges.json` at the target root, and the host alone reads it. `contract/edges.schema.json` states the document's shape. A document outside that shape ends the run with the usage code, 2, before any analysis, and so does one larger than the bound `contract/config.schema.json` declares under `x-max-bytes`. A name that resolves outside the target root, or to anything but a regular file, ends the run with the failure code, 3.

```json
{
  "description": "Each edge pairs a Go wire type with the TypeScript generated from it.",
  "edges": {
    "wire/ServerEvent": {
      "because": "generated",
      "provides": "go://example.com/app#ServerEvent",
      "used_by": "ts://@example/app/src/wire.ts#ServerEvent"
    }
  }
}
```

| Member | Meaning |
| --- | --- |
| `description` | What a file header comment would have carried. |
| `edges` | The declared edges, each under its identifier. May be empty. |
| identifier | Each member name of `edges`: one or more `/`-separated segments of ASCII letters, digits, `_`, `.` and `-`. |
| `because` | Why the pair exists, for whoever reads the document next. |
| `provides` | The stable symbol reference of the symbol the pair's other side uses. |
| `used_by` | The stable symbol reference of the symbol that uses it. |

An identifier written twice is a key written twice and ends the run with the usage code, so one identifier names one edge. The form is defined once, as `edge_identifier` in `contract/finding.schema.json`, and the edges document and every finding about an edge reference it.

An edge has exactly two sides, `provides` and `used_by`, and `provides` exists because `used_by` uses it. Each side names one symbol in the grammar `contract/grammar/symbol-ref.md` states. A reference in that grammar is language-tagged and carries no line number, so an edge survives every edit above the declarations it names.

A side may name any declaration, a type or a member. An edge that names a type says nothing about that type's members. Each member is judged on its own, or through an edge whose side names it, so an edge on a type holds none of the type's members live.

Both references are exact. An edge admits no pattern, no glob and no bare name, for the same reason an ignore entry does not. A declaration broader than one symbol would silence findings nobody declared. The source is `contract/grammar/symbol-ref.md`, patterns.

## What an edge holds

Each side of an edge holds every declaration of the other side live, whichever side it is, so a live Go provider keeps an otherwise dead TypeScript `used_by` symbol and everything it references, and a live TypeScript consumer keeps the Go type. When both sides are dead, both are reported, and their components are one deletion unit, because deleting one side alone would leave the other side's reason in place. A side whose finding the minimum confidence or a severity of `allow` withholds counts as live for the other side, so turning a dial never turns the other side into a deletion. The sources are `contract/grammar/boundary.md`, Linking rules 3 and 4, and `contract/grammar/graph.md`.

A narrowing candidate reads the edge the same way. A declared edge counts as a reference from outside the symbol's own package, so a wire type consumed only through its generated client is never reported as unnecessarily exported. A file whose only declarations are edge-paired is not reported as never imported while the edge names one of them. The sources are `contract/kinds.json`, rows `DS1501`, `DS1502` and `DS1602`.

## A stale edge

A side is absent when its language's front end read the package the reference names completely, in every configuration that applies, and no declaration carries the reference. The host then reports the edge as `DS9005`, `stale-cross-language-edge`, once for the edge however many sides are absent, and the other side is held live, because a misspelled reference must not turn a live pairing into a deletion. A side whose package is unread, failed or out of scope never counts as absent, because nothing looked. The source is `contract/grammar/boundary.md`, Linking rule 3.

Three edits produce a stale edge, and the finding names the edge, each side's symbol and each side's state so a reader can tell which:

- The reference is misspelled, or it was written in a form the grammar does not define.
- The symbol was renamed or moved, which changes its reference.
- The symbol was deleted, and the edge is the record that outlived it.

`DS9005` carries the `deny` severity, so a run that emits one returns the findings code, 1. The sources are `contract/kinds.json`, row `DS9005`, and `contract/exit-codes.json`, code 1.
