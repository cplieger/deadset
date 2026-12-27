# Suppression

One suppression grammar, implemented identically by every analyzer, in two mechanisms and no third: an inline directive in the source, and a committed ignore file at the target root. A third document, the baseline, records a finding set so a run fails only on what is new; it uses the same row shape but adjudicates nothing. Every suppression carries a reason, is scoped to one code at one site, acts before the sweep rather than filtering the report after it, marking its symbol live unless its code reports a part of a declaration or a dependency row, and is itself a finding when it stops matching. This page states the grammar formally enough to implement from, then the semantics, for an implementer who has no access to any existing implementation. The token corpus in [`suppression-corpus.json`](suppression-corpus.json) holds every accepted and refused string with the rule it exercises; the grammar self-test in this repository reads it, and a product's conformance suite reads it too.

The host applies all three in one ledger over the one graph ([`graph.md`](graph.md)): a front end binds each inline directive it reads to its node as a mark, and the host reads the ignore file and the baseline and resolves each row to a node or a candidate before the core runs.

## Vocabulary

A **suppression record** is one code bound to one site: an inline directive naming two codes is two records with one reason. A record binds to a declaration or to a dependency row and to nothing else. A part of a declaration — a parameter, a receiver, a result, a statement, a store or a case — is suppressed through the declaration that holds it without marking that declaration live. A **dependency row** is the subject of a dependency kind, `DS1701` or `DS1702`: a `require` or a `replace` directive of a module file, or a dependency a manifest declares. It is bound by an ignore entry or a baseline row naming its reference, and marks nothing live. A finding whose subject is any other record of a document rather than a declaration of the program — a file, a suppression record, a configured root or a cross-language edge — has no suppression at all, its remedy being the change the finding names or the severity the configuration gives its code. The `remedies` table of [`kinds.json`](../kinds.json) lists, per subject, the mechanisms whose record can name a finding about it and the change that removes the finding. A record is **bound** when the site it names resolves to a symbol; it **matches** each finding its symbol would otherwise have produced under the record's code, as the Staleness section below computes them; it is **in effect** when it matches at least one finding and the configuration reports one of the findings it matches; **dormant** when it is bound, matches at least one finding, and every finding it matches is one the configuration withholds: by setting the severity of that finding's code to `allow`, by setting a minimum confidence that finding does not reach, or by withholding in either way a root finding of the component that finding's `component.id` names. A bound record that matches no finding is dormant as well while the configuration sets the severity of the record's own code to `allow`, because no run at that severity can check it. A record is **stale** when it is bound to nothing, or matches no finding and is not dormant; and **refused** when it fails a rule below, in which case it binds nothing and the rule's outcome applies. A refused string has one of three outcomes: it is not a directive at all and nothing happens; the run ends with exit code 2 before any finding exists; or the run continues and the string is reported under a `DS90xx` code.

A dormant record is neither in effect nor stale: it produces no finding, and `totals.suppressions_in_effect` does not count it. It is counted under `totals.reasons_recorded` like every record that carries a reason, because that total counts the records that carry one and not the records that hold a finding back. Dormancy is what makes the two configuration dials safe to turn: setting a kind to `allow`, and raising the minimum confidence above a finding's own, never fails a run over the adjudications that setting either back would need. The two dials are one rule, because a record for a finding the configuration withholds is a claim nobody can check either way.

## The namespace

The namespace is `deadset:`, lowercase, followed by a directive name. A comment in any other namespace is not a directive of this contract: it suppresses nothing, it is reported as nothing, and the finding it sits above stays reported. The same holds for a near miss, `//deadset-ignore`, `// Deadset:ignore` or `deadset:ignore` inside a block comment: the analyzer does not read it, and the finding it was meant to cover is what tells the maintainer.

The spelling is the [Go directive-comment form](https://go.dev/doc/comment#directives): a line comment of the form `//toolname:directive arguments`, lowercase tool name, no whitespace before the colon. `//deadset:ignore …` is therefore a directive comment under Go's own definition, so `gofmt` keeps it out of the rendered documentation and moves it to the end of the doc comment, directly above the declaration, which is what the placement rule below relies on.

This contract defines one directive name, `ignore`. A comment in the namespace with any other name is malformed: the run ends with exit code 2 and names the file and line, in the same way an undeclared key in a JSON document does (the closed key lists below). The namespace is closed so that a later contract version can add a name without a product having silently ignored it first.

## The inline directive

### The shape

```text
deadset:ignore <CODE>[,<CODE>…] -- <reason>
```

The directive is the first token of a `//` line comment, with optional whitespace between `//` and the token, and it names one or more codes and then a reason after the separator `--`. Both spellings, `//deadset:ignore` and `// deadset:ignore`, parse to the same directive. The no-space form is the Go directive convention above, which `gofmt` preserves; the space form is what a TypeScript formatter keeps. After the whitespace between `//` and the token is removed, the two are one string. A `//` starts a line comment only where the language reads one: inside a string, a template, a regular expression or JSX text it starts none, JSX text that begins with `//` included, so no directive is read there. A Protocol Buffers schema file reads `//` line comments as Go does, and inside a string literal starts none.

The grammar, in EBNF:

```text
directive  = "//" , { ws } , "deadset:ignore" , ws , { ws } , codes , ws , { ws } , "--" , ws , { ws } , reason , { ws } ;
codes      = code , { "," , code } ;
code       = "DS" , digit , digit , digit , digit ;
reason     = non-ws , { any } ;            (* at least one character that is not whitespace *)
ws         = " " | "\t" ;
non-ws     = any character other than " ", "\t", CR and LF ;
any        = any character other than CR and LF ;
```

Whitespace, on this page and in every document field the contract requires to hold a character that is not whitespace, is exactly four characters: the space (U+0020), the tab (U+0009), the line feed (U+000A) and the carriage return (U+000D). `ws` names the two a single line can hold. Every other character is text, the no-break space (U+00A0) and every other Unicode space included, so a reason made of one of them is a reason. An expression tests for the four with the explicit class `[ \t\r\n]` or its complement `[^ \t\r\n]`, never with `\s` or `\S`, which name different sets in the two dialects below.

A directive is one line. The code list is codes joined by a comma with no whitespace inside the list. The separator is exactly `--`, one token, with whitespace on both sides. The reason is everything after the separator up to the end of the line, with trailing whitespace trimmed, and it is not parsed: it may contain a colon, a code, a path or a further `--`.

An implementer applies three expressions in order, written in the intersection of RE2 as Go's `regexp` package implements it and ECMAScript `RegExp` with no flags, so one string compiles unchanged in a Go implementation and in a TypeScript one ([`text-line.md`](text-line.md) states the dialect rules). The first recognizes a candidate, the second the well-formed directive, the third a directive that lacks only its reason:

```text
^//[ \t]*deadset:
```

```text
^//[ \t]*deadset:ignore[ \t]+(?<codes>DS[0-9]{4}(?:,DS[0-9]{4})*)[ \t]+--[ \t]+(?<reason>[^ \t\r\n][^\r\n]*?)[ \t]*$
```

```text
^//[ \t]*deadset:ignore[ \t]+(?<codes>DS[0-9]{4}(?:,DS[0-9]{4})*)(?:[ \t]+--)?[ \t]*$
```

The decision procedure, over the text of each `//` comment from its first slash to the end of its line:

1. The comment does not match the first expression. It is not a directive. Nothing happens, whatever else it says.
2. The comment matches the second expression. It is a directive: one record per code in `codes`, all carrying `reason`.
3. The comment matches the third expression. It is a directive with no reason: one record per code in `codes`, each refused, each reported as `DS9001` (`suppression-without-reason`) at the comment's position, and each binding nothing. A reasonless directive naming two codes is therefore two refusals.
4. Otherwise the comment is in the namespace and malformed: the run ends with exit code 2, naming the file, the line and the expected form.

Step 4 covers a directive name other than `ignore`, a missing or misspelled code, whitespace inside the code list, a code outside the `DS` shape, and text after the code list that does not begin with the separator. The malformed case ends the run rather than becoming a finding because it is a maintainer's instruction the analyzer cannot carry out: read as prose the instruction would do nothing, and if the finding it was meant to cover has already gone, nothing would say so.

The reason is required: it records for the next reader why the finding is not to be reported. No setting makes it optional, and a suppression that carries none is a finding at either mechanism.

### Where it sits

A declaration begins on the line of its first token, a decorator or a modifier included, and a doc comment is no token of it. A directive alone on its line sits on the line immediately above the declaration it targets, and binds to every symbol whose declaration begins on the next line. A directive that follows another token on its line, a trailing directive, binds to every symbol whose declaration begins on that same line, and to nothing on the next. Apart from the wrapped-signature positions the table lists, nothing else binds either form: not a line two above with a blank line, a doc-comment line or any other comment line between, a marker another tool needs directly above the declaration included, and not a line below. A directive on any other line is well formed and bound to nothing, so it is reported as `DS9003` (`stale-suppression`) at its own position, and the finding it was meant to cover stays reported.

| Where the directive sits | What it binds |
| --- | --- |
| Alone on the line immediately above the line where a declaration begins | That declaration |
| After the code on the line where a declaration begins | That declaration |
| Alone on the line immediately above a parameter or result on a later line of a wrapped signature | The function that declares the parameter or result |
| After a parameter or result on a later line of a wrapped signature, on that line | The function that declares the parameter or result |

The declaration begins at its first token. In Go that is the keyword of a declaration (`func`, `type`, `var`, `const`), the name of a specification inside a grouped declaration (`var (` … `)`), a field name inside a struct, or a method name inside an interface. In TypeScript and JavaScript it is the first token of the declaration node, a decorator, a modifier (`export`, `private`, `static`, `readonly`) or the keyword (`class`, `function`, `const`, `enum`, `interface`, `type`), whichever comes first. In a Protocol Buffers schema file it is the keyword of a `message`, `enum`, `service` or `rpc`, a field's label (`optional`, `required`, `repeated`) or, where it has none, its type, `map` for a map field, `group`'s label for a group, and an enum value's name; a field of an `extend` block begins as any field does, and an `extend`, `oneof` or `option` line declares no symbol and binds nothing. A doc comment is not a token of the declaration, so a directive placed above a doc comment is not immediately above the declaration; in Go, `gofmt` moves a directive comment to the end of the doc comment for exactly this reason, so a formatted file always has the directive on the right line. A line that declares several symbols, `var a, b int` or `const x = 1, y = 2`, binds the directive to each of them; a `var (` or `const (` line declares no symbol and binds nothing. A function's parameters and results declared on the function's first line bind alongside the function, which is where a `DS1401` or `DS1403` directive goes. A parameter on a later line of a wrapped signature takes a directive alone on the line above it, inside the parameter list, or a trailing directive after it on the same line. Either directive binds the function, as every directive for a part kind binds the declaration that holds the part, so its record withholds every finding of its code about a part of that function.

A TypeScript parameter property, a constructor parameter that carries a modifier, is both a field of its class, which is a declaration, and a parameter of the constructor, which is a part of the class. A directive in a position that binds it binds both: a record for a code that reports a declaration binds the field, and a record for a part kind binds the class, whose constructor declares the parameter. An ignore entry binds whichever of the two its `code` names, through the `symbol.ref` and `position.path` the finding under that code carries: the field's own reference for a code that reports the field, and the class's for `DS1401`.

A finding may carry the reference of a declaration other than the one at its position: a `DS1203` finding carries the reference of the interface its satisfaction assertion names, at the assertion's position, as [`symbol-ref.md`](symbol-ref.md) states. A directive names what is written in its own file, whatever path a `//line` directive renders it under. So a directive above such an assertion names that assertion's finding, and a directive above the interface names every such finding of the interface whose assertion is written in the directive's file, and none written in another file.

A directive binds in every configuration of the run: the run reads the directives of every file any configuration compiles, and a directive a file several configurations compile holds is one record, bound at its one site.

A directive covering a range of lines and a file-wide directive are not admitted: a suppression here names one site so that its staleness can be decided at that site, and a range or a file-wide directive has no single symbol to be stale against.

### Rendered

Go, with a doc comment, in the position `gofmt` produces:

```go
// ResolveAlias returns the catalog entry an alias stands for.
//
//deadset:ignore DS1001 -- Reached only through the generated client; see client_gen.go:88.
func (c *Catalog) ResolveAlias(name string) string {
```

TypeScript, on a class member:

```ts
// deadset:ignore DS1003 -- Read by the Vitest snapshot serializer through a string index.
private cachedLayout: Layout | null = null;
```

Go, two codes on one line, two records with one reason:

```go
//deadset:ignore DS1001,DS1501 -- Public by the v3 API promise; narrowing it is a major bump.
func (c *Catalog) Aliases() []string {
```

Go, a trailing directive, where a marker another tool reads must stay directly above the declaration:

```go
// pin: datasource=git-refs name=example-list
const listCommit = "1b85a37cf88b85d7cd00a611671be61a05655b75" //deadset:ignore DS1102 -- The generator reads this value from source.
```

## The ignore file

### The document

`deadset-ignore.json` at the target root, one file per target, name and location fixed. An absent file is an empty one. The document is strict JSON (RFC 8259), decoded by each language's standard library with a closed key list: on the Go side `encoding/json` with `DisallowUnknownFields`, on the TypeScript side `JSON.parse` followed by a structural check against the same key list. No comment syntax, no trailing comma, no other file name and no converter from another tool's format.

```json
{
  "description": "Adjudications for example.com/app. Every entry names a path: a bare symbol name is refused (DS9002).",
  "ignore": [
    {
      "code": "DS1001",
      "symbol": "go://example.com/app#Catalog.ResolveAlias",
      "path": "catalog.go",
      "reason": "Kept for the v3 API promise; removing it is a major bump. Revisit at v4."
    }
  ]
}
```

| Key | Type | Required | Meaning |
| --- | --- | --- | --- |
| `description` | string | no | What a file header comment would have carried. Not read by the analysis. |
| `ignore` | array of entries | yes | The adjudications, in document order. May be empty. |

Any other top-level key is a decode error: the run ends with exit code 2 and names the key.

### The entry

| Key | Type | Meaning |
| --- | --- | --- |
| `code` | string | The issue-kind code, `DS` followed by four digits, rendered exactly as a text line, a configuration key and a SARIF rule identifier render it. One code per entry. |
| `symbol` | string | The stable symbol reference of the declaration or of the dependency row, in the grammar `symbol-ref.md` states: `go://<module-path>[/<package-dir>]#<Name>[.<Member>]`, `ts://<package-name>/<source-path>#<Container>[.<Member>]` or `proto://<package>#<Declaration>[.<Member>]`, each path segment spelled as [Path segments](symbol-ref.md#path-segments) states. It is in the shape every document checks ([`symbol-ref.md`](symbol-ref.md#the-shape-every-document-checks)). Compared for equality with the finding's `symbol.ref`; no glob, no regular expression, no bare name. |
| `path` | string | The path of the file that holds the declaration or the row, relative to the target root, with `/` as the separator, no leading `./`, no trailing `/`, never absolute: the same form the finding's `position.path` takes ([`text-line.md`](text-line.md), `path`). Its segments are none of them empty, `.` or `..`, and it holds no control character (U+0000 to U+001F, U+007F); every other character, a backslash, which is no separator, a space, a `+`, a `$`, a bracket, a parenthesis or one outside ASCII, is written as it is. |
| `reason` | string | Why the finding is not to be reported. At least one character that is not whitespace. |

The four keys are the whole key list. An entry with a key outside it, `line` included, is a decode error and ends the run with exit code 2, as does a value of the wrong type. `code` and `symbol` are required by the decoder in the same way: without them the entry can name nothing. `path` and `reason` are required by a finding rather than by the decoder, because each has its own rule in the contract and each is the field a maintainer drops when carrying an entry over from a format that did not have it:

- An entry whose `reason` is absent, empty or whitespace only is refused and reported as `DS9001` (`suppression-without-reason`) at the entry's position.
- An entry whose `path` is absent or empty is refused and reported as `DS9002` (`unscoped-ignore-entry`) at the entry's position rather than matched, so a bare name cannot mask a match anywhere else in the project.

The two are separate checks and both run. An entry lacking both its `reason` and its `path` is two findings at one position, `DS9001` and `DS9002`, so a maintainer who supplies the missing reason still sees the missing path.

A `code` outside the `DS` shape, a `symbol` that does not parse under `symbol-ref.md`, and a `path` outside the form above are malformed values: the run ends with exit code 2 and names the entry and the expected form. A `code` in the right shape that names no live kind in [`kinds.json`](../kinds.json), a retired code for example, is well formed and can match nothing; it is reported as `DS9003`.

An entry's position, for the findings above and for a malformed entry the run names, is the line and column of the entry's first character in `deadset-ignore.json`: the `{` that opens an entry object, and the first character of an entry that is not an object.

### Matching

An entry matches a symbol when its `code`, `symbol` and `path` all equal the finding the symbol would produce: the finding's `code`, its `symbol.ref` and its `position.path`. It never matches a symbol of the same name in another file or another package. For a TypeScript entry the reference already carries the source path and `path` repeats it; the two must agree once the reference's path segments are decoded as [Path segments](symbol-ref.md#path-segments) states, so `ts://./src/my%20file.ts#unused` agrees with the path `src/my file.ts`, and an entry whose `path` names a different file from its `symbol` matches nothing and is `DS9003`.

An entry names the code, the symbol and the file exactly, and admits no glob, no regular expression, no bare name and no substring match in any of them, so an adjudication written for one symbol in one file masks nothing else.

An entry names what a finding reports, so an entry whose `symbol` is the reference such a finding carries for another declaration, as a `DS1203` finding carries its interface's, matches every finding of its code that carries that reference at its `path`, whatever file each is written in.

The `path` an entry matches is the finding's `position.path`, never the path of the declaration holding a part, so an entry naming the holder's file does not match a part a `//line` directive renders under another path, and an entry naming that other path does. An entry whose `symbol` and `path` resolve to several declarations is one record per declaration, as a baseline row is: a finding the entry matches about one of those declarations, or carrying its reference, is matched by that declaration's record, and any other finding it matches, such as a part a `//line` directive renders at another declaration's path, by its first record.

A dependency row is matched the same way: an entry whose `code`, `symbol` and `path` equal a `DS1701` or a `DS1702` finding's `code`, `symbol.ref` and `position.path` matches the row, the module file or the manifest that declares it being the path. An inline directive never binds a dependency row, because a directive binds the declaration of a source file that it sits beside or above.

An analyzer reads only the entries and the baseline rows whose `symbol` names its own language by the reference's scheme, `go://` for a Go analyzer, `ts://` for a TypeScript one and `proto://` for the schema reader of Protocol Buffers, because a target analyzed in both languages holds one ignore file and one baseline that both analyzers read. A record of another scheme is decoded and its values checked for the form every record shares, its `symbol` only for the shape every document checks ([`symbol-ref.md`](symbol-ref.md#the-shape-every-document-checks)), a malformed one ending the run with exit code 2 as any entry's does; the reference itself is checked only by the analyzer of that scheme's language. It binds nothing in this analyzer, counts in neither total, and is reported under no code, `DS9001`, `DS9002` and `DS9003` included, so each record is reported once, by the analyzer of its language. A record whose language no analyzer of the run implements is checked by none.

## The baseline

`deadset-baseline.json` at the target root, name and location fixed, written by an analyzer and read back by a later run of the same analyzer. It records a finding set so that only a finding absent from it fails the run, a ratchet on the finding total rather than an adjudication of any one finding.

```json
{
  "description": "Recorded before the migration; shrink it, never grow it.",
  "baseline": [
    {
      "code": "DS1001",
      "symbol": "go://example.com/app#Catalog.ResolveAlias",
      "path": "catalog.go",
      "reason": "recorded by deadset-go 1.0.0"
    }
  ]
}
```

| Key | Type | Required | Meaning |
| --- | --- | --- | --- |
| `description` | string | no | Not read by the analysis. |
| `baseline` | array of rows | yes | One row per recorded finding, in the report order of the run that wrote it. |

A row has the same four keys as an ignore entry, with the same types, the same closed key list, the same value forms, the same two findings when `reason` or `path` is missing (`DS9001`, `DS9002`) and the same matching rule. The shape is shared so that one decoder and one matcher serve both documents and so that a row can be moved into the ignore file by adding a maintainer's reason. What differs is what `reason` holds. The analyzer writes it as the two words `recorded by`, a space, its `analyzer.name`, a space and its `analyzer.version`, the same two strings its report carries; it is the provenance of the row and never a maintainer's judgement. A reader must not take a baseline row as an adjudication: the finding it records is real, and the row says only that it was already there when the baseline was written.

When asked to write a baseline, an analyzer writes the rows of a fixpoint over its own analysis, and nothing else. The first round analyzes the target with no baseline read, the directives and the ignore file read as on every run; each later round analyzes it again with the rows recorded so far read back as the baseline. A round records one row per record of its `findings`, in report order, after the rows earlier rounds recorded, the row's `code` the finding's `code`, its `symbol` the finding's `symbol.ref` and its `path` the finding's `position.path`; it records no row identical to one already recorded, which two findings about parts of one declaration under one code would otherwise produce, and it removes every row it reports stale. The write ends with the first round that records no row and removes none, and the document holds the rows that remain. A write replaces the rows of its own language's scheme and keeps every row of another scheme as the document held it, member for member, so a `reason` or a `path` the row leaves out stays left out, and the document holds its rows ordered by their scheme name compared bytewise, the `go://` rows before the `proto://` rows and those before the `ts://` rows, each scheme's rows in the order written, so two analyzers writing one baseline in either order write the same bytes. Those bytes are UTF-8 JSON indented by two spaces: an object holding `description`, the text "Recorded findings: a run fails only on a finding this document does not hold. Every reason is the analyzer that recorded the row, never an adjudication.", then `baseline`, each row's members in the key-list order above, and a final line feed. A string holds each character as itself except the quotation mark, the reverse solidus and a control character, which take JSON's escapes, the short form where JSON has one and otherwise `\u` with four lowercase hexadecimal digits, and U+2028 and U+2029, written `\u2028` and `\u2029`. A lone surrogate a row read back spells is read as U+FFFD. A write over a document whose rows cannot be read, one that does not parse, is no baseline or holds a row of any scheme in a shape no record takes, ends the run with exit code 3 and leaves the document as it is, rather than overwrite rows of the other language. A round never reports a finding a recorded row withholds, so no row is recorded twice. Reading the rows back can expose a finding the recorded ones kept out of the report: a member of a recorded container, which fell with the container and carried no finding of its own, or a narrowing finding on a declaration only a recorded symbol references. The next round records it, so the document read back on the tree it was written from reports no finding a row can withhold and no stale row.

A row a round removes as stale is never recorded again within the write, so the write ends. A row recorded for a finding that carries a liveness relation or falls with dead declarations is never stale, because its match is computed with every record's mark withdrawn (below), and that sweep is the same in every round; so every mark such a row adds stays, and the live set only grows from round to round. Every other recorded finding is about a declaration the run holds live, about a part of a declaration or about a dependency row no code uses, which no mark changes. A row for the first marks a symbol that is already live, and a row for either of the others marks nothing (below), so none of them adds to the live set while it stands or takes from it when it is removed. A growing live set only adds references and reads, so a finding of any of these three shapes, once gone, which is the only way its row turns stale, is not reported again. A pending finding records no row, so a declaration an edge side names, dead when the write starts, turns live on read back only through the mark of a row whose finding carries a liveness relation, and that side then stays live in every later round. Each round but the last records or removes at least one row, and each distinct row is recorded at most once and removed at most once, so a write whose rounds report N distinct rows ends within 2N + 1 rounds.

A round records no row for a stale suppression, for a finding a directive or an entry already suppressed, or for a finding whose subject is a row of a document other than a dependency row: a file, a suppression, a configured root, a configured declaration or a declared edge. No record binds to such a row, so a row recorded for one would be stale on its first read back; such a finding fails a run after the baseline is written as it did before, and its remedy is the change it names or the severity the configuration gives its code. No timestamp and no host detail is written, so the document is the same bytes for the same tree. The published test vectors under [`vectors/baseline/`](../../internal/contract/testdata/vectors/baseline/README.md) pin the rows one round records from its report.

A stale row is a finding like any other stale suppression: a row bound to nothing, or to a symbol that would not have produced the recorded code, is reported as `DS9003` at the row's position, the line and column of the row's first character, the `{` that opens it. A row whose symbol and path bind more than one declaration, as two declarations of one name in one file do, binds one record per declaration, and the row is stale only when every record it binds is stale: a row with one record in effect is not reported. The ratchet turns on this: the total goes down when a maintainer deletes dead code and rewrites the baseline, and a stale row that is not rewritten fails the run, so the baseline cannot drift into a list of claims about code that has gone.

## Before the sweep

A bound suppression record has two effects, and both happen before mark and sweep run. A record whose code's subject is not a declaration has the second effect alone. A **part kind** is a kind whose subject is a part of a declaration: the kinds of the `inside-functions` range in [`kinds.json`](../kinds.json), `DS1400` to `DS1499`, whose subjects are a parameter, a receiver, a result, a statement, a case and a store.

First, it marks its symbol live, under both liveness relations the analysis uses, reference counting and reachability. The symbol is then live for every kind that asks whether a symbol is used, and every symbol the marked one references is live through it, so the marked symbol's dependents never cascade into findings. A marked symbol of test code is live as a test is: what it references is referenced from test code. Second, it withholds the finding the record's code would have produced for that symbol, which is what a record for a kind that is not about liveness needs: a write-only member (`DS1301`) is referenced, so the mark alone would change nothing.

The consequence is plain and it is deliberate: **a suppressed symbol keeps every symbol it references alive.** If `ResolveAlias` is suppressed and it is the only caller of `normalizeName`, then `normalizeName` is not reported, and neither is anything only `normalizeName` reaches. Delete the directive and the whole chain is reported together, as one dead component with `ResolveAlias` at its root. A maintainer who suppresses a symbol is asserting that the symbol is wanted, and a wanted symbol's callees are wanted with it.

Filtering the report after the sweep does not implement this rule. Under a filter the suppressed symbol stays dead in the graph, so every symbol only it references is still reported, and because a dead component reports its root and not its members, an adjudication on a root would remove the only line on which the rest of the component was visible.

A record for a part kind keeps nothing alive. It says that the part is wanted, not that the declaration holding it is. Its symbol is that declaration, because a part other than a parameter has no reference of its own and a parameter's reference is spelled under it, so a mark would make the declaration live on the strength of an adjudication about one of its parts. A directive for an unused parameter (`DS1401`) of a function nothing calls therefore withholds the parameter's finding and nothing else: the function is reported as dead, and every symbol only it references falls with it.

A record for a dependency kind keeps nothing alive either. A dependency row is no symbol of the graph, so the record withholds the finding about the row and nothing else.

Nor does a record whose code's subject is an import binding, a file or a record of a document. Its finding names no declaration, so a mark would keep the declaration the record bound live on the strength of an adjudication about something else; such a record withholds its own finding where one exists, and a directive under such a code above a declaration is stale (below).

A record for a part kind matches every finding of its code about a part of the declaration it binds: each parameter, receiver, result, statement, store or case the code reports there. One record withholds all of them, because the parts of one declaration share its reference, but for a parameter, whose reference is the declaration's followed by the parameter's name, as `symbol-ref.md` states: an inline directive, and an ignore entry or a baseline row whose `symbol` is the declaration's reference, match every such parameter finding of the declaration, and an entry or a row whose `symbol` is a parameter's reference matches that parameter's finding alone. Whether such a record is dormant is decided by those findings' own severity and confidence, never by the reachability class of the declaration that holds the parts, because a part's finding states what the body does whatever the callers are. So a record for an unused parameter of a method a library publishes is in effect. Both mechanisms bind a part the same way: an inline directive in any position the placement rule gives, and an ignore entry or a baseline row whose `symbol` is the finding's `symbol.ref` and whose `path` is its `position.path`.

The ordering of the run, then: resolve every directive, entry and row to a record; bind each record to its symbol; mark; sweep; compute each record's `matched`; report. The mark step is step 0 of the mark-and-sweep in the design, and the marked set is the union of the symbols of every bound record whose code's subject is a declaration.

### Staleness

`matched` is the finding a record's symbol would have produced under the record's code had no record been there, for a part kind every such finding about a part of the record's declaration, and for a code whose finding carries the record's symbol at another declaration's position every such finding the record names, computed by running that kind's candidate test on the record's symbol alone, with the kind evaluated under the run's resolved configuration. For a kind whose finding carries a liveness relation, and for a finding that falls with dead declarations, as a dependency row only dead code uses does, the test reads the sweep with every record's mark withdrawn, so a record on a symbol that falls with another record's symbol is in effect, a row only another record's dead declarations use among them, and the test holds for a member of a dead container although the report carries the container's finding rather than one of the member's own. For any other kind, whose finding is about a declaration the run holds live, a part of a declaration or a dependency row no code uses, the test reads the run with every record's mark in place and the record's own withholding aside. The severity the configuration gives the code and the minimum confidence it sets are outside that test: each decides whether the run reports a finding rather than whether one exists, so a record whose finding either of them withholds is dormant rather than stale. Either dial that withholds a root finding withholds with it every finding whose `component.id` names the root's component, whatever severity and confidence those findings carry: every other root member of the component, the other root members of the root's own cycle among them, and every symbol that falls with a root, which is dead only through it. A root finding the minimum withholds only because production code only tests use lowers it, as [`analysis.md`](analysis.md) "Confidence" states, withholds itself alone. A record whose finding is withheld that way is dormant too. Whether a finding is withheld is read from that finding alone, its code's severity, its own confidence and its own component, and never from the component or the reachability class of the record's symbol, so a record that matches no finding is not dormant because its symbol sits in a withheld component. A hold makes a record dormant as well, because a hold is a gap in the analysis and not evidence that the code changed: a finding is withheld by a hold where a type error's skip withholds it ([`program.30`](analysis/program.md)), or where it is about a declaration an unanswered question holds ([`program.33`](analysis/program.md)), the held text of a command among them ([`roots.13`](analysis/roots.md)), and a record's symbol is held where such a question holds the declaration it binds, which every liveness relation then treats as live, so no finding about it is computed. A record with a match is in effect, unless every finding it matches is withheld, by a dial or by a hold, which makes it dormant. A record with none is dormant where the configuration sets its own code's severity to `allow` or its symbol is held, and stale otherwise. A stale record is reported as `DS9003` (`stale-suppression`) at the record's own position, whatever its mechanism: the directive's line for an inline directive, the entry's opening brace in `deadset-ignore.json`, the row's opening brace in `deadset-baseline.json`. The `details` object of a `DS9003` finding carries `mechanism` (`inline`, `ignore` or `baseline`) and the record's `entry`; `finding.schema.json` fixes their shape.

A record is stale when:

- it is bound to nothing: a directive on the wrong line, or above a line that declares no symbol, or an entry whose `symbol` and `path` resolve to no declaration and no dependency row in the target;
- its symbol is used, so no kind reports it; this is the stale directive left behind after the code changed, and it is the case that fails the run. A held symbol is not used in this sense: its record is dormant, as above;
- its symbol is held back by an exemption class, so no suppression was needed; this is the expected fate of most existing adjudications, because the exemption model resolves the type-dependent classes (interface satisfaction, encoding and reflection, the `String` and `io.Writer` contracts, iota groups) without a suppression;
- its symbol would produce a finding, but under a code the record does not name; a directive for `DS1001` on a symbol that reports `DS1002` is stale. A record for a liveness kind is in effect only when its code is the code its symbol's finding carries with every record's mark withdrawn; the mark alone never makes it so. The mark still keeps the symbol live, so a liveness kind's finding for it is withheld and the `DS9003` is what the run reports; its message names the code the symbol would have produced, so the maintainer corrects the code rather than hunting for it. A kind the mark does not touch (`DS1301`, `DS1401`) is reported beside the stale record. A record for a part kind marks nothing, so a directive for `DS1401` on a function nothing calls whose parameters are all read leaves the function's own finding reported beside the stale record;
- its code names a kind whose subject is a record of a document other than a dependency row: the self-check kinds `DS9001` to `DS9005` report a directive, an entry, a root or an edge, and `DS1601` and `DS1602` report a file, so in neither case does a declaration exist for a record to bind to;
- another record already matched the same finding. A finding is matched by at most one record. Records are resolved in the order inline directives, ignore entries, baseline rows, and within a document in document order, and the first record to match a given finding is the one in effect for it; a later one is stale. Two identical entries are one entry written twice, and the second is reported. A record matches every finding it names that no earlier record matched, so one record may match several: each part finding of its declaration for a part kind, and each finding that carries its declaration's reference at another declaration's position. A later record naming only findings already matched is stale.

A stale record's message names every code, other than those the stale records of its site name, of a finding about a declaration they bound, read as `matched` reads a finding, with that finding's confidence and what withholds it from the report: the message ends with `, and its declaration reports`, a space and one entry per distinct code, confidence and withholding, each the code, ` at ` and the confidence, followed by `, withheld by a type error` where a hold withholds the finding, otherwise by `, withheld by a reader the analysis does not see` where it is a `DS1301` about a field such a reader may read, which no run reports, otherwise by `, withheld by roots.patterns` where the finding is a `DS1501` or `DS1502` of a language a `roots.patterns` entry reads, which no run reports, otherwise by `, withheld by severity allow` where the severity dial does, otherwise by `, withheld by analysis.min_confidence` where the minimum confidence does, otherwise by `, withheld by an inline directive`, `, withheld by an ignore entry` or `, withheld by a baseline row` where a record of that mechanism matches it; the entries run in code order, then from `certain` to `possible`, then with the one nothing withholds first and the others in that order, and two or more are separated by `;` and a space, with `and` and a space after the last separator, so the `certain` of a stale-suppression line, which is the record's own, is never read as the confidence of a finding it names (`…, and its declaration reports DS1102 at possible, withheld by analysis.min_confidence; and DS1403 at certain`). Before those entries, a record whose codes include one whose subject the remedies of [`kinds.json`](../kinds.json) give no suppression of the record's mechanism says why it matches nothing: `, because`, a space and one clause per such subject in the remedies' order, separated by `;` and a space, each the codes of that subject, ` reports ` (` each report ` for two or more) and the subject's name in the remedies, followed by `, which only`, the mechanisms that can name it (`an ignore entry or a baseline row`) and `can name`, or, for a subject no mechanism names, by `, which no suppression can name; fix what the finding names instead`, with `or set the severity of` and its codes a severity setting can change before `instead` (`ignore entry for DS1602 on ts://app/src/orphan.ts# matches no current finding, because DS1602 reports a file, which no suppression can name; fix what the finding names or set the severity of DS1602 instead`). Such a record binds nothing.

Staleness has no severity dial. `DS9003` is fixed on at `deny` (`"fixed": true` in [`kinds.json`](../kinds.json)): no flag, no severity setting and no per-mechanism exception reduces it below a finding, and a configuration naming it under a severity key is an unimplemented key. A run that reports at least one stale suppression exits with the findings code, 1, whatever else it holds ([`exit-codes.json`](../exit-codes.json)).

### The counts

The report's `totals.suppressions_in_effect` counts records in effect and `totals.reasons_recorded` counts the directives, entries and rows that carry a reason; `report.schema.json` fixes both. An entry or a row of the other language's scheme counts in neither. The summary line prints them, which is where a suppressed finding is visible, because no finding exists for it in `findings` or in any output rendered from `findings` ([`text-line.md`](text-line.md); [`sarif.md`](sarif.md) omits suppressed findings and never emits the SARIF `suppressions` property).

## The refusals, in one table

| Defect | Mechanism | Outcome |
| --- | --- | --- |
| Comment in another namespace, a near miss of this one, `deadset:ignore` not the first token, or a block comment | inline | Not a directive. Nothing happens; the finding stays reported. |
| Directive name other than `ignore`; no code; whitespace inside the code list; a code outside `DS` and four digits; text after the codes without the `--` separator | inline | Exit code 2, the file and line named, before any finding is produced. |
| Separator absent and no reason, or separator present and the reason empty or whitespace | inline | One `DS9001` per code the directive names, at the directive's line. Binds nothing. |
| A directive alone on its line that is not immediately above a line where a declaration begins, or a trailing directive on a line where no declaration begins | inline | Well formed, bound to nothing: `DS9003` at the directive's line. |
| Document not strict JSON; a key outside the closed list; a value of the wrong type; `code` or `symbol` absent; a `code`, `symbol` or `path` value outside its form | ignore entry, baseline row | Exit code 2, the document and the entry named. |
| Document larger than the `x-max-bytes` of [`config.schema.json`](../config.schema.json) | ignore file, baseline, edges document | Exit code 2, the document named, before it is read whole. |
| Document name resolving outside the target root, or to anything but a regular file: a FIFO, a device, a socket, a directory | ignore file, baseline | Exit code 3, the document named; nothing is read from it. |
| `reason` absent, empty or whitespace | ignore entry, baseline row | `DS9001` at the entry's position. Binds nothing. |
| `path` absent or empty | ignore entry, baseline row | `DS9002` at the entry's position. Binds nothing. |
| `reason` and `path` both absent or empty | ignore entry, baseline row | `DS9001` and `DS9002` at the entry's position. Binds nothing. |
| Well formed, bound to nothing or in effect for nothing | all three | `DS9003` at the record's position. |

## The token corpus

[`suppression-corpus.json`](suppression-corpus.json) is an array of cases. Each case is `{ "input", "kind", "accepted", "rule", "reason" }` and may carry a sixth member, `reports`: `kind` is `inline`, `ignore-entry` or `baseline-row`; `accepted` says whether the input is a well-formed, bound suppression under this page; `rule` names the rule the case exercises from the vocabulary below; `reason` says why, and for a refused case names the outcome. For an `inline` case the input is `{ "comment", "line_offset" }`, where `comment` is the text of the comment from its first `/` to the end of the line, with no leading indentation, and `line_offset` is the comment's line number minus the line it targets, the first line of the declaration or, for a parameter or result on a later line of a wrapped signature, the line of that parameter or result: `-1` for a comment alone on its line and `0` for a trailing comment are the two accepted values. For an entry or a row the input is the JSON object itself.

A refused case has exactly one defect unless it carries `reports`, an array naming one code per finding the input produces, in the order the rules below apply. Such a case names under `rule` the rule of its first defect, and `reports` is what says how many findings the input is. The two inputs that carry it are the two the count is not otherwise readable from: a reasonless directive naming two codes, which is one refusal per code, and an entry lacking both its `reason` and its `path`, which fails two separate checks.

The rule vocabulary, with the outcome a refused case under it has:

| Rule | Applies to | On refusal |
| --- | --- | --- |
| `spelling-no-space`, `spelling-space`, `trailing` | inline | accepted forms only |
| `reason-text` | all three | accepted forms only |
| `code-list` | inline | accepted when two codes are comma-joined; exit code 2 when the list is absent, spaced or outside the `DS` shape |
| `namespace`, `first-token`, `line-comment-only` | inline | not a directive |
| `directive-name`, `reason-separator` | inline | exit code 2 |
| `reason-required` | all three | `DS9001` |
| `line-above` | inline | `DS9003` |
| `entry-shape`, `row-shape` | ignore entry, baseline row | accepted forms only |
| `path-required` | ignore entry, baseline row | `DS9002` |
| `path-form`, `symbol-form`, `code-form`, `closed-keys`, `value-type` | ignore entry, baseline row | exit code 2 |

### Accepted

Inline, each at `line_offset` `-1` unless stated:

```text
//deadset:ignore DS1001 -- Reached only through the generated client; see client_gen.go:88.
// deadset:ignore DS1003 -- Read by the Vitest snapshot serializer through a string index.
//<TAB>deadset:ignore DS1002 -- Called by name from the generated dispatcher in dispatch_gen.go.
//deadset:ignore DS1001,DS1501 -- Public by the v3 API promise; narrowing it is a major bump.
//deadset:ignore DS1401 -- kept -- the upstream callback signature fixes the arity.
// deadset:ignore DS1301 -- see DS1301 in docs/adjudications.md: the binder writes it by reflection.
//deadset:ignore DS1001 -- Kept for the plugin loader, which resolves it by name.   
//deadset:ignore DS1001 -- <NBSP>
//deadset:ignore DS1001 -- Reached only through the generated client.        (line_offset 0)
```

The third has one tab character between `//` and the token, written `<TAB>` above because a rendered tab is invisible; the corpus file holds the real character. The fourth yields two records; the fifth has a `--` inside its reason, which is not parsed; the seventh has trailing whitespace, which is trimmed; the eighth's reason is one no-break space, written `<NBSP>` above, which is text rather than whitespace; the ninth trails the code on the line where its declaration begins. The accepted entries are the three under `entry-shape` in the corpus (a Go method, a TypeScript class member, a symbol in a nested Go package) and one under `reason-text` whose `reason` is one no-break space, seven under `path-form` whose paths hold the characters a file's name carries (a SvelteKit group and `+` prefix, a nested package's route, a Remix `$`, a Next.js `[...slug]`, a space, a character outside ASCII, and a backslash, which is a character of the name and never a separator, so an entry spelling a Windows path binds no declaration and is stale, `DS9003`), and the accepted rows are the two under `row-shape`.

### Refused

Inline, at `line_offset` `-1` unless stated:

```text
//deadset:ignore DS1001
//deadset:ignore DS1001 --
//deadset:ignore DS1001 --    
//deadset:ignore DS1001,DS1501
//deadset:ignore DS1001 -- Reached only through the generated client.        (line_offset -2)
//deadset:ignore DS1001 -- Reached only through the generated client.        (line_offset 1)
//nolint:unused // legacy hook kept for the plugin loader
//lint:ignore U1000 legacy hook kept for the plugin loader
// eslint-disable-next-line @typescript-eslint/no-unused-vars -- kept for the snapshot serializer
//revive:disable-next-line:unused-receiver
//deadset-ignore DS1001 -- Reached only through the generated client.
// Deadset:ignore DS1001 -- Reached only through the generated client.
// TODO deadset:ignore DS1001 -- Reached only through the generated client.
/* deadset:ignore DS1001 -- Reached only through the generated client. */
/** @public */
//deadset:disable DS1001 -- Reached only through the generated client.
//deadset:ignoreDS1001 -- Reached only through the generated client.
//deadset:ignore -- Reached only through the generated client.
//deadset:ignore DS1001, DS1002 -- Reached only through the generated client.
//deadset:ignore U1000 -- Reached only through the generated client.
//deadset:ignore ds1001 -- Reached only through the generated client.
//deadset:ignore DS1001 Reached only through the generated client.
//deadset:ignore DS1001 --Reached only through the generated client.
//deadset:ignore DS1001 --- Reached only through the generated client.
```

In order: four with no reason (`DS9001`), the fourth naming two codes and so reported twice; two on the wrong line (`DS9003`); six in another namespace or a near miss of this one, one with the token not first, and two block comments (not directives); two with a directive name the contract does not define; four with a malformed code list; three with a malformed separator (each exit code 2).

The refused entries and rows are in the corpus under `reason-required` (no `reason`, an empty one, a whitespace one, and one lacking both its `reason` and its `path` and so reported under `DS9001` and `DS9002` both), `path-required` (no `path`, an empty one; `DS9002`), `path-form` (absolute, `./`-prefixed, a lone `..`, a `..` segment inside the path, an empty segment, a trailing `/`, a tab, an escape character and the delete character), `symbol-form` (a bare name, a glob), `code-form` (`EU1002`, `ds1001`), `closed-keys` (a `line` key) and `value-type` (an array for `code`, a number for `reason`), the last five exit code 2.

## What other documents fix

- `symbol-ref.md`: the grammar of the `symbol` value, per language.
- [`finding.schema.json`](../finding.schema.json): the `DS9001`, `DS9002` and `DS9003` finding shapes and their `details` (`mechanism`, `entry`), and `symbol.ref` and `position.path`, the two fields an entry is matched against.
- [`report.schema.json`](../report.schema.json): the `stale_suppressions` array and the `totals` fields `suppressions_in_effect`, `reasons_recorded` and `stale_suppressions`.
- [`kinds.json`](../kinds.json): the three codes, their `deny` severity, and `DS9003`'s `"fixed": true`.
- [`exit-codes.json`](../exit-codes.json): code 1 for a run with a stale suppression, code 2 for a malformed directive or document.
- [`text-line.md`](text-line.md): how a stale suppression renders, and the path form the `path` key shares.
- [`sarif.md`](sarif.md): the omitted suppressed finding and the never-emitted `suppressions` property.
- [`graph.md`](graph.md): the marks a front end sends for the inline directives it binds.
