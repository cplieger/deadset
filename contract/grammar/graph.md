# The graph

Every front end turns its language into fragments of one graph, and one reachability pass over the graph of every language in a run decides which declarations are live, which dead declarations are deleted together, and how confident each finding is. This page states what each record means. [`graph.schema.json`](../graph.schema.json) declares each record's members.

## Transfer

A front end's transfer is its fragments, then its coverage, then its `report` records, then `end`. A front end that runs in the host process writes the records to the host's builder as values; a front end that runs in a worker process sends each record as one frame, after a `hello` record naming its build identity. A worker that meets a setup failure sends one `failure` record and exits with the setup code instead.

A worker reads its request first: the host writes `request` records on the worker's standard input, the scope document's chunks then the worker's configuration's, each chunk numbered from 0 within its document and naming the document's total, then `end-request`, and closes standard input. The joined texts are the documents as the host would write them to files, run in the target root: a relative path of the scope document is read from the target root, and an empty scope document is the target root alone with no consumer. A worker that reads a chunk out of its numbering, a document without its chunks, or a record after `end-request` sends a `failure` record.

A fragment is one package instance under one reading: a Go package as the go command resolved it, type-checked under one configuration; one JS module file within one project. Two configurations share one fragment only when their whole reading is equal, which the fragment's `inputs` record states. A fragment is its `fragment` record, then its `names`, `inputs-part`, `node`, `edge`, `root`, `candidate`, `question`, `unread`, `mark` and `note` records, then a `complete` record whose counts equal the records received. The builder refuses, and the run fails naming the front end and the record:

- a record after `complete`, or a fragment opened before the previous one is complete;
- a key sent twice, or a fragment after coverage;
- a `names` chunk that does not start at the number of strings received so far;
- a string index outside the table, or a local id outside the fragment;
- a node or candidate id out of the canonical order (Local ids);
- counts that differ from what arrived;
- a candidate whose code has no row in Conditions, whose row is `host`, or whose condition is not that row's conjunction;
- a remote endpoint naming a fragment the transfer does not hold, or a ref no node of that fragment carries, checked at `end`;
- a coverage chunk out of its numbering, a reading with two entries, or a `loaded` target reading that no complete fragment serves (its package under one of its configurations); a declared consumer's uses may arrive as roots of target nodes, so its reading needs no fragment;
- a `report` record before every coverage chunk arrived, or one with no member or two set;
- `end` before every coverage chunk arrived, or any record after `end`.

## Strings

A fragment names each path, ref, kind and reason once, in its string table, and every record names it by index. A string is well-formed Unicode, written as a JSON string; a JavaScript string holding a lone surrogate, written as `{"utf16": base64}` of its UTF-16 code units, big-endian; or a name that is not UTF-8, written as `{"bytes": base64}`. A value that could be written as a JSON string must be, so each value has one spelling and two different inputs never decode to one key.

## Local ids

A front end numbers its fragment's nodes from 0 in the canonical order: by the first span's path, start offset and end offset (a node with no span sorts as the empty path at offsets 0), then kind, then ref. Candidates are numbered from 0 by subject node, part range (a candidate with no part first), site and code. Strings compare by form (text, then utf16, then bytes), then bytewise over their UTF-8 or raw bytes, never by UTF-16 code unit; ids, offsets, lines and columns compare as numbers. The builder refuses an id that is not the next number or a record that does not follow the previous one in that order, so the same source gives the same ids whatever order the front end discovered it in.

## Records

| record | meaning |
| --- | --- |
| `fragment` | Opens a fragment: its key (language, package instance, reading), the configurations it serves, its `inputs`, and the `module` its package belongs to where the language has modules. |
| `names` | A chunk of the string table, by the index of its first string. |
| `inputs-part` | More files, settings, dependencies and lookups of the fragment's `inputs`. |
| `node` | A declaration, file, import binding or dependency: its public ref, its symbol kind, its spans, whether it is reportable, generated or test code, whether a test file names it though that keeps nothing of its kind (`test_named`), its confidence caps, its edit hazards, the node whose deletion removes its text (`owner`) and its positional dependents. |
| `edge` | A reference from one endpoint to another (Edges). |
| `root` | Gives facts to a node with no caller in the graph (Roots). |
| `candidate` | One possible finding: its subject (a node, or a part of one), its code, site and details, the condition that publishes it (Conditions), and how its finding is spelled (Findings). |
| `question` | An unanswered semantic question. Its answer could use the nodes it lists, or every node of the package, target or run, as code the analysis does not see uses them: it gives each `reached` and `used` at tier `question`, and the edges pass both on as from any caller. A candidate with the condition `always`, which the front end decided inside one declaration, waits for no answer. |
| `unread` | An entry the front end did not read. It holds nothing and lowers every finding in its scope to `possible`. |
| `mark` | An inline suppression directive: its text and position, the codes it names, its reason, and the nodes or candidates it binds. A declaration mark roots the nodes it binds at tier `mark` with `used` and `reached`, live under both relations as [`suppression.md`](suppression.md) states; a part mark withholds only the candidates it binds, and the nodes it names are the declarations it is written on or names, which it neither roots nor withholds. A directive that binds nothing is a mark binding no node and no candidate, which the host reads stale unless dormant; one that lacks its reason is a mark whose reason is empty, which binds nothing and which the host reports under `DS9001`. A front end writes such a mark in the fragment of the directive's file, or in its artifacts fragment where that file has none. A front end whose line directives can render two directives at one position names where each is written in `written`, so they are two records. |
| `note` | A note about the run. |
| `complete` | Closes the fragment with the count of each record type. |
| `coverage` | After every fragment, the state of each reading the front end was asked for, each target package and each declared consumer under each configuration: `loaded`, `empty`, `missing` or `failed` with its class, and `consumer` on a declared consumer's reading. The chunks are numbered from 0 and each names the total. A failed or missing target reading gives every node of its language's target what a question gives; a declared consumer's reading only sets the class of the exposed surface ([`analysis/confidence.md`](analysis/confidence.md)). |
| `report` | One entry of a run section of the report that the front end states (Report). |
| `end` | Closes the transfer. |

## Facts

A fact is one reason a node is live. A node holds each fact at a tier.

| fact | the node is live because |
| --- | --- |
| `reached` | production code reaches it |
| `test` | test code reaches it |
| `evaluated` | its module or package initializer runs |
| `escaped` | a namespace object holding it escapes |
| `whole` | production code reads it in a way no rule judged, reaching everything it exports |
| `test-whole` | test code reads it so |
| `passed` | a re-export passes it on whole |
| `used` | code the analysis does not see uses it |
| `generated` | only the generated-file exemption holds it |

The tiers, strongest first, are `caller`, `exemption`, `question` and `mark`. The unmarked view of a run is every fact held at `question` or stronger; the marked view adds `mark`. A fact held at `question` is one only the answer to a question, or a lost reading, could give. A root of the class `type-error` is at `question` too: part of the body it stands for is unread. A suppression record is stale or dormant by comparing the two views.

## Edges

An edge's `kind` is `runtime` (a reference that executes), `requires` (a compile-time requirement: a method an interface needs, a type a signature names) or `together` (two declarations removed in one edit). `runtime` and `requires` edges propagate facts; a `together` edge propagates none and has no `use`. An edge fires when its source holds every fact in `when`, or any fact when `when` is empty, and each declaration in `with` is live, and gives its target each fact in `gives` at the weaker of the edge's tier and the tier at which the source holds the facts it fired on. No edge of a node that is not test code fires on `test`, so `test` marks what test code names, not what that code reaches in turn. A module test code reads whole holds `test-whole`, which the edges to its exports fire on and give as `test` and `test-whole`, whether or not the module is test code. An edge with no `gives` gives the facts it fired on: the fact the source took when `when` is empty, else the facts of `when`, so an ordinary reference passes every fact on with one edge, but for `used`, which such an edge gives as `reached`: code the analysis does not see uses the source, and reaches what the source references as production code does. A `runtime` edge names its `use`: `call`, `read`, `write`, `type`, `assert`, `discard-result` or `other`. A `call` edge that reads some of its callee's results and drops the others names the dropped results' indexes in `discards`; a call that drops every result is `discard-result`. The pass counts the live in-edges of each node by use, production and test apart, and the conditions read those counts. An endpoint is a node of the fragment, or a node of another fragment by its public ref.

## Declared edges

An entry of the edges file ([`edges.schema.json`](../edges.schema.json)) links the declarations its two public refs name, in whatever languages they are. The host makes the link after every fragment is read; no front end writes one.

1. A live side holds every node of the other side at tier `exemption`, whichever side it is. Two dead sides hold nothing and fall together, in one component.
2. A side is absent only when its language's front end read the package the ref names completely, in every applicable configuration, and no node carries the ref; then the edge is reported under DS9005 and the other side is held. A side whose package is unread, failed or out of scope never establishes absence, and the other side is held too.
3. A dead side whose finding the publication minimum or a severity withholds reads as live for the other side.

## Roots

A root gives its facts to its node at its tier, for its reason: a class of [`analysis/roots.md`](analysis/roots.md), an exemption class of [`exemptions.json`](../exemptions.json) or a convention row. A root whose `caller` is `observed` stands for a caller the run sees. A root whose `caller` is `hypothetical` stands for a library's published API: it gives its node no fact, so the node stays dead unless an observed use reaches it, and it sets the class [`analysis/confidence.md`](analysis/confidence.md) gives the exposed surface. Its node's edges that fire on `reached` or `used` and wait on no other fact give their targets what they would give from a node holding both at the root's tier, because an outside caller of the API reaches and uses what the API reaches; the edges linking the node to other nodes of its own public ref are not followed. A hypothetical root's node that a reference (an edge with a `use`) from a reportable production node of another public ref names, live or dead, holds `reached` at the root's tier: the published API stays out of the findings until nothing in the run names it, so a dead chain into it is reported one link at a time.

## Conditions

A candidate is published when every predicate of its condition holds over the pass's result, with the facts held at `question` and without them, so whatever the answers to the run's questions are. One that holds only without them waits for an answer and is not reported. A record of a code is dormant where an answer could change what a candidate of the code about its symbol reads. A candidate is read so, predicate by predicate:

A declaration has one fate, whatever number of nodes stand for it: a fact one of them holds, each holds. In Go it is the text at one place, which several configurations read, so the declarations two platforms write under one public ref are two and one of them can be dead. In the other languages it is everything a public ref names, since TypeScript merges its declarations.

| predicate | holds when |
| --- | --- |
| `dead` | the node's declaration is dead: no node that stands for it holds a fact |
| `test-only` | the node holds `test` and no other fact but `test-whole`, which says how test code reads it |
| `no-use` | the node holds a fact other than `test` and `test-whole`, no live source has an in-edge of the node with a use the predicate lists, and the node does not hold `used` |
| `has-use` | some live source has an in-edge of the node with a use the predicate lists |
| `no-outside-use` | the node is live with a fact other than `test` and `test-whole`, or is test code that holds `test`, a live in-edge reaches the node itself (another declaration of its public ref does not count), no in-edge from another package names it, from a live source or a dead one, and the node does not hold `used`. With `module`, no in-edge from another module names it, two fragments of one language with one `module` being one module, and some in-edge from another package of its module does |
| `results-discarded` | the node has a live `discard-result` in-edge, every live `call` in-edge of it is `discard-result`, it has no live in-edge of use `other`, and it does not hold `used`. With a `result` index the predicate reads that one result: a live `call` in-edge whose `discards` names the index drops it as a `discard-result` one does |
| `callers-complete` | the node is not a library's exposed surface, and every reading that could call it is `loaded`. Beside a predicate with `references` it asks only whether every reading is `loaded`: the front end sends no such candidate for a function a program it does not see may call |
| `always` | the front end decided it inside one declaration; a node of test code is live, or would be with an answer |

A use predicate with `references` counts references instead of the uses of live code: reference counting, which [`kinds.json`](../kinds.json) states as Go's rule. A front end sends it on every use predicate of its `DS1301`, `DS1403`, `DS1501` and `DS1502` candidates, and it is read in the marked view alone, where what a record keeps live counts, before a record withholds the finding: the record that does is in effect. What is held only at `question` keeps no node live for it.

- With `references`, `no-use` holds when the node holds a fact other than `test` and `test-whole`, and no production code reads it: no reference with a use the predicate lists, but one from test code or a reader that does not count, and no use by a loaded consumer's production code.
- With `references`, `has-use` holds when production code writes the node itself, and where readers that do not count read it, a declaration that is none of them does.
- With `references`, `no-outside-use` holds when the node is live with a fact other than `test` and `test-whole`, or is test code that holds `test`, some reference names it, and none from another package does; `module` reads module scope as above, and the node itself holds the fact, not another declaration of its public ref.
- With `references`, `results-discarded` holds when some call drops the result, and no `call` reference reads it, nor an `other` one but a dead reader's.

Two readers do not count, because no production code references them and their own finding has the class `certain`. A dead reader is a declaration that is dead: reference counting finds it so, and what it reads is not read. A production declaration that test code alone uses, a kept test included, reads what it reads for the tests, as test code does; what it writes, production code writes. References are counted per declaration: the declarations two platforms write under one public ref are two, unless one declaration references both, whose references stand or fall together, and the readings of one declaration in several configurations are one. A root with a `use` is a loaded consumer's reference of its node: it counts as one from another package, in a test of the consumer too (a front end sends no `DS1502` candidate for a node code of another module names), and any use its production code makes, a write included, reads the node, because deleting the declaration would break code the target does not own. A consumer's call that assigns its results drops none, for the same reason: the assignment has a place for each, a blank one too. A node an exemption, a convention or a question gives `used` has readers the analysis does not see, so no predicate but `has-use` holds of it; a record's own hold and a configured root are no reader. A `DS1501` or `DS1502` candidate of a node whose `DS1301` candidate is published is not: deleting the declaration is the change. No finding of a predicate with `references` is published in the marked view about a node whose only production facts start at a mark on test code: what a kept test needs is kept with it. A `DS1301` finding about a declaration test code reads, in a unit no production code reaches (confidence.21), has the class `possible`.

A production fact whose chain starts at a root of the class `global-augmentation`, at the class `type-error`, at a root whose reason is `test-reached`, the one of what a Go package only tests reach runs or states itself, an `init` or a blank declaration, or at a root whose reason is an exemption class of [`exemptions.json`](../exemptions.json), reaches no unit for [`analysis/confidence.md`](analysis/confidence.md)'s test-only rules (confidence.20, .21): the outside declaration the merged interface stands for calls nothing of its file, and an exemption states a use no caller the run sees makes, so only tests may still reach the unit. A node a hypothetical root names counts as a live source for every edge of it that fires on `reached` or `used` and waits on no other fact: the published API uses what it references, as an outside caller reaches and uses it.

A declaration candidate whose node's `owner` is a reportable node that is dead, or that is no test code and holds no production fact, is not published in the marked view: the member falls with its container, whose finding stands for it. A declaration several configurations read falls where each of its nodes does. The unmarked view judges it alone, so a record that binds it is not stale.

Each code of [`kinds.json`](../kinds.json) has one row. A front end's candidate for a code carries that row's conjunction. A code whose subject is a `record` is never a candidate: the host decides it, from the suppression records, the configured roots and the edges file.

| code | conjunction |
| --- | --- |
| DS1001 | `dead` |
| DS1002 | `dead` |
| DS1003 | `dead` |
| DS1004 | `dead` |
| DS1005 | `dead` |
| DS1006 | `dead` |
| DS1101 | `dead` |
| DS1102 | `test-only` |
| DS1103 | `test-only`, `dead` |
| DS1104 | `dead` |
| DS1201 | `dead` |
| DS1202 | `dead` |
| DS1203 | `dead` |
| DS1301 | `no-use`, `has-use` |
| DS1401 | `always` |
| DS1402 | `always` |
| DS1403 | `results-discarded`, `callers-complete` |
| DS1404 | `always` |
| DS1405 | `always` |
| DS1406 | `always` |
| DS1501 | `no-outside-use` |
| DS1502 | `no-outside-use` |
| DS1503 | `no-outside-use` |
| DS1601 | `dead` |
| DS1602 | `dead` |
| DS1701 | `dead` |
| DS1702 | `dead` |
| DS9001 | host |
| DS9002 | host |
| DS9003 | host |
| DS9004 | host |
| DS9005 | host |
| DS9006 | host |

A DS1301 candidate about a field a reader the graph does not show may read, such as one `reflect.DeepEqual` compares, carries the detail `unseen-reader` with the value `true`. The host decides it as any other and keeps it out of the report, at the confidence `possible`, so where its predicates hold a record that names it is dormant and not stale.

DS1103's `test-only` holds of a test that holds no production fact, reached by a test or not, and its `dead` reads each node the test tests: the candidate carries one detail `target` per tested node, whose value is that node's public ref, and the predicate holds when none of its targets is live. A target is live where a node it names holds a production fact or is a library's exposed surface; of the nodes that carry its ref, it names those the test's own declaration references, and all of them where it references none. It also carries one detail `support` per test-support declaration the test names; the predicate does not hold when another DS1103 candidate naming the same support also names a live target, because a support declaration a live test shares counts as a live target of every test naming it. Nor does it hold when a support declaration the test names holds a production fact, which only a `roots.patterns` entry gives test-support code: that declaration is a live target. A published DS1103 finding withholds, in its view, every candidate of its node whose condition is `dead` alone, and every part candidate of the node: the test of dead code stands for them. A DS1103 candidate that waits for an answer withholds the same. DS1203's subject is the assertion's own node. DS1301's `no-use` lists every use but `write`, so a call through a variable or a field reads it, and its `has-use` lists `write`. Both count no use test code makes of production code: write-only is about what production code does. A node a question or a lost reading names holds `used`, so no use predicate but `has-use` holds of it. A DS1403 candidate carries the detail `signature-free` with the value `true` when the function satisfies no interface and is assigned to no function type; without it the condition does not hold. A DS1403 candidate about one result names its index in the predicate's `result`. A DS1502 candidate's `no-outside-use` carries `module`, and so does a narrowing candidate of a language whose package is one file, whose finding is about the module (TypeScript's DS1501, a package being one npm package). A part candidate the front end decided at a lower class names it in the detail `class`. A candidate whose finding is reported under a ref other than its node's carries that ref as the detail `ref`: a part's own ref, the enclosing declaration's ref of a constant or type a function body declares, which is a node of its own, so its fate is not its container's, or the ref of the interface a DS1203 assertion is reported under. A declaration mark that binds a node also withholds the candidates of its codes whose `ref` detail is that node's ref.

## Findings

The core decides whether a candidate is published and at what confidence; its finding's words are the front end's, because only the front end can spell its language. Every candidate carries `finding`: the subject's kind and display name as [`finding.schema.json`](../finding.schema.json)'s `symbol` states them, its visibility where the front end states one, the subject's last line, the finding's message about a subject nothing references and, where it differs, about one only dead code or tests reference, and the members of the finding's `details` the front end knows: `name_literal`, `narrower_visibility`, `excluded_by`, `dependency_class`, `replacement`, `implementations`, `write_positions` and `removes_last_use_of`, the dependencies whose last use the subject's text writes, which the host keeps on a deletable finding alone. The host writes the rest of the published finding: its kind row, language, position, ref, classes, liveness relation, whether only test code references the subject, component, configurations, loaded consumers, fixability, severity, generated flag, `overlap` and `retained_by`, and picks the message by whether the run holds an in-edge of the subject from another declaration.

## Report

After its coverage a front end sends one `report` record per entry of a run section of the report that it states, each in [`report.schema.json`](../report.schema.json)'s item shape: the target's identity and the kind of its language, each configuration built and each one derived and dropped, each declared consumer loaded or unavailable, each file excluded by cgo, each test-file rule, each type-error skip, each note, each configuration's unanswered questions, each convention applied, and each configured declaration that named no declaration it read (`unmatched_declaration`: the entry's ref, the name a finding shows for it and its key), which the host reports under DS9006. Where the request's `end-request` record carries `evidence`, a front end also sends one `evidence` entry per exemption record: the declaration's ref, kind and place, the class, the clause naming the evidence, the place it is written at, a loaded consumer's file below its module path, what the exemption does with the declaration and the refs it holds only beside. The host leaves out one whose holder is dead, which keeps nothing. No report holds these entries: `print-kept` and `explain` print them. Every path an entry names is relative to the target root, as the graph's are; a consumer's directory climbs out of it with `..` where the consumer sits beside the target, and the host spells each path relative to the directory the run was invoked from. The host joins the front ends' entries, one per identifier where a section is keyed by one, and writes every other member of the report itself.

## Order

Every array of the report is a total order over its records, with no input from the environment. A finding's key is `(path, line, column, code, symbol.ref)`, compared component by component in that order; the first component that differs decides: `position.path` bytewise, `position.line` and `position.column` ascending, the code bytewise (every code is `DS` and four digits, so this is the numeric order), then `symbol.ref` bytewise. Language is absent from the key: two languages never share a path, so a mixed repository interleaves a Go handler with the TypeScript client generated from it, and each finding names its language in its own `language` field. The same key orders `stale_suppressions`, each component taken from the field `report.schema.json` maps to it; a component a record does not carry is the empty value, which sorts before every present value. Two records equal on every component are ordered by the bytewise comparison of their compact JSON encodings in the schema's field order. A component lists its members by the same key read from each member's `position` and `ref`, and `components` lists one entry per component the findings name, in the order of the first finding naming it. Every other array holds one entry per distinct entry, in the order `report.schema.json` states for it.

## Inputs

A fragment's `inputs` record states how it was produced: every source and generated file read with its SHA-256; the compiler identity and the effective build options as settings; the front end's build identity; the conventions data version and the rows that activated; the resolver settings; each consumed dependency by its key with the SHA-256 of its own source files; and every directory listing, symlink resolution and failed lookup whose outcome could change if a file were added. Settings that only shape the report are left out. A reading that read something the front end cannot account for sets `reusable` to false.
