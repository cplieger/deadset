# Confidence evidence

The evidence that lowers a finding's reachability class, generated from `contract/confidence.json`. Each row names the rule of [the analysis](../contract/grammar/analysis.md) that states when it holds; a finding takes the lowest class any row that holds for it gives, then its kind's `max_class` and the component cap apply.

| Evidence | Lowers to | Languages | Rule | When |
| --- | --- | --- | --- | --- |
| `consumers-not-loaded` | `probable` | `go`, `ts` | [`confidence.2`](../contract/grammar/analysis/confidence.md) | A subject of a library's published API, while a declared consumer did not load. |
| `no-consumer-information` | `possible` | `go`, `ts` | [`confidence.2`](../contract/grammar/analysis/confidence.md) | A subject of a library's published API, in a run that holds no consumer information. |
| `unlinked-go-package` | `possible` | `go` | [`roots.25`](../contract/grammar/analysis/roots.md) | A declaration outside an internal tree of a Go package of an application that no build links, in a run that declares no consumer. |
| `name-literal` | `possible` | `go` | [`confidence.8`](../contract/grammar/analysis/confidence.md) | A package-level Go declaration whose identifier a string literal of a production file spells, in a program that reads Go source or loads plugins. |
| `in-operand` | `possible` | `ts` | [`confidence.13`](../contract/grammar/analysis/confidence.md) | A TypeScript member whose name the left operand of an in expression of a production file spells. |
| `outside-filler` | `possible` | `go` | [`confidence.14`](../contract/grammar/analysis/confidence.md) | A field the encoding-reflection class records only as filled, or maybe printed, by a callee outside the analyzed program. |
| `decoded-outside` | `possible` | `go`, `ts` | [`confidence.19`](../contract/grammar/analysis/confidence.md) | A member of a type the program only decodes into, where a callee outside the analysis, or an any or unknown value, fills it. |
| `test-reached` | `possible` | `ts` | [`confidence.20`](../contract/grammar/analysis/confidence.md) | A declaration of a TypeScript file only tests reach that is no test-support file, and each dead declaration it reaches through dead declarations. |
| `test-reached` | `possible` | `go` | [`confidence.21`](../contract/grammar/analysis/confidence.md) | A declaration of a Go package only tests reach that is no test-support package and that test code references, and each dead declaration it reaches or holds. |
| `possible-class` | `possible` | `go`, `ts` | [`confidence.23`](../contract/grammar/analysis/confidence.md) | A member that only records of exemption classes whose confidence is possible hold. |
| `roots-incomplete` | `probable` | `ts` | [`confidence.25`](../contract/grammar/analysis/confidence.md) | A TypeScript declaration found dead under reachability alone, or a file only dead code imports, while ts.roots_complete is not true. |
| `computed-load` | `probable` | `ts` | [`confidence.26`](../contract/grammar/analysis/confidence.md) | A finding the roots cap applies to, in a configuration that compiles a load by a computed path. |
| `unwritten-run-path` | `possible` | `ts` | [`confidence.35`](../contract/grammar/analysis/confidence.md) | A file of a package one of whose command strings may run a file whose path no word of it writes. |
| `unmapped-entry` | `possible` | `ts` | [`confidence.36`](../contract/grammar/analysis/confidence.md) | A file of a package one of whose manifest entries reads back to no source file. |
| `named-dependency` | `possible` | `ts` | [`confidence.37`](../contract/grammar/analysis/confidence.md) | A dependency that no import names, and that a tool's configuration beside its manifest or an import in the text of a string does. |
| `written-run` | `possible` | `ts` | [`confidence.38`](../contract/grammar/analysis/confidence.md) | A file that a line of a shell script, of a task runner's or a container's file or of a page of the target runs. |
| `expected-error` | `possible` | `ts` | [`confidence.39`](../contract/grammar/analysis/confidence.md) | A declaration on the line an @ts-expect-error comment covers, whose deletion deletes a check of the types. |
| `erased-value` | `possible` | `ts` | [`confidence.40`](../contract/grammar/analysis/confidence.md) | A conversion method, toJSON or toString among them, of a type whose values go where the type any, unknown, object or {} hides who converts them, or a member of a class with such values whose name the program reads of a value it knows no such member of. |
