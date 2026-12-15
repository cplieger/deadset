# The stable symbol reference

A stable symbol reference names one declaration across runs, across reports and across the documents a maintainer writes, without naming a line. It is the value of a finding's `symbol.ref` and `symbol.parent`, the `symbol` of an ignore entry and of a baseline row, each side of a cross-language edge, the string a configured root names, the fifth component of the merge's canonical key, and the input of the `deadsetSymbolRef/v1` fingerprint. One grammar serves every one of those places, so a reference copied from a text line into an ignore entry matches by construction. This page states the grammar for an implementer who has no access to any existing implementation: one section per language, the rules that hold in every language, one regular expression per form, and what is deliberately not representable. Every string the corpus in [`symbol-ref-corpus.json`](symbol-ref-corpus.json) accepts matches its form's expression and every string it refuses matches none; the grammar self-test in this repository checks both.

The reference is a string compared as bytes. Every consumer, the core included, compares two references with a plain byte comparison ([`graph.md`](graph.md), Order), so the producer writes each reference in exactly one spelling, the canonical one this page fixes, and a hand-written reference matches only when it is byte-identical to that spelling. A reference that is not, whether misspelled or spelled in a form this page does not define, matches nothing, and the self-check kinds make that visible rather than inert: a suppression naming it is a `DS9003`, a root naming it is a `DS9004`, an edge naming it is a `DS9005` ([`kinds.json`](../kinds.json)).

## The shape

```text
<language>://<scope>#<fragment>
```

Rendered, one per language:

```text
go://example.com/app#Catalog.ResolveAlias
ts://@example/app/src/features/tabs/index.ts#TabStrip.cachedLayout
proto://v1#BackupRequest.dry_run
```

The reference borrows the shape of a URL so that a reader sees a language, a location and a fragment at a glance. It is not a URL: only a path segment is percent-encoded, as [Path segments](#path-segments) states, and a TypeScript package name, as [The TypeScript scope](#the-typescript-scope) states; nothing else is encoded or decoded, no Unicode normalization is applied, a non-ASCII identifier travels as its UTF-8 bytes, and characters a URL fragment forbids, such as `[`, `<` and `'`, appear in a fragment as they are, except inside a file operand, which [Path segments](#path-segments) spells. The corpus refuses `go://example.com/fixture#%C3%9Cnused` and accepts `go://example.com/fixture#Ünused` for this reason.

Six rules hold in every language.

1. **The language prefix is the namespace.** `go` covers Go; `ts` covers TypeScript and JavaScript, because one analyzer covers both and [`languages.json`](../languages.json) names its language `ts`; `proto` covers Protocol Buffers, the schema language of that file's `proto` row. The prefix is lowercase and is followed by `://`. A third language joins by adding a prefix and a section to this page, and nothing else changes: an edge pairs two references and names no language in its own shape.
2. **The first `#` splits the scope from the fragment.** The scope never contains `#`; the fragment may, in a TypeScript private name.
3. **An empty fragment names the scope itself**: the Go package, or the TypeScript module. The `#` is still written, so that a scope is never mistaken for a symbol: without it, the scope's last element reads as a symbol of that name.
4. **No character of [the unsafe set](#the-unsafe-set) but a tab, anywhere.** The set holds CR, LF and every other control character, the bidirectional controls and the line and paragraph separators. A reference is a field of a text line, one half of an LF-separated hash input ([`sarif.md`](sarif.md), `deadsetSymbolRef/v1`) and a JSON string, and each of those needs the guarantee. A TypeScript name that holds one is quoted, a tab stands inside quotes as itself and every other character of the set is escaped, as [Components](#components) states, and a path segment percent-encodes them, as [Path segments](#path-segments) states.
5. **No whitespace outside a quoted TypeScript component.** Go and Protocol Buffers have no quoted component, so their references contain no whitespace at all. Whitespace is every code point of Unicode's `White_Space` property ([UAX #44](https://www.unicode.org/reports/tr44/#White_Space)) and U+FEFF, which ECMAScript also reads as whitespace: U+0009 to U+000D, U+0020, U+0085, U+00A0, U+1680, U+2000 to U+200A, U+2028, U+2029, U+202F, U+205F, U+3000 and U+FEFF.
6. **Case is significant** everywhere and compared bytewise: `Catalog` and `catalog` are two symbols, a module path keeps the case its `go.mod` spells, and a selector is lowercase.

### The unsafe set

The unsafe set is the characters a reference never carries raw, because a terminal acts on them or a viewer reorders the text around them ([CVE-2021-42574](https://nvd.nist.gov/vuln/detail/CVE-2021-42574)): the control characters, the characters of Unicode's `Bidi_Control` property ([UAX #9](https://www.unicode.org/reports/tr9/)), and the line and paragraph separators. In a name a language holds as UTF-16 code units, as TypeScript does, half of a surrogate pair standing alone is in the set too, because no UTF-8 document can carry it. Each product generates its test for the set from this table.

| First | Last | Reads |
| --- | --- | --- |
| `U+0000` | `U+001F` | the C0 controls, the tab, LF and CR among them |
| `U+007F` | `U+009F` | DEL and the C1 controls |
| `U+061C` | `U+061C` | the Arabic letter mark |
| `U+200E` | `U+200F` | the left-to-right and right-to-left marks |
| `U+2028` | `U+2029` | the line and paragraph separators |
| `U+202A` | `U+202E` | the embeddings, the overrides and their pop |
| `U+2066` | `U+2069` | the isolates and their pop |

A quoted TypeScript component spells each character of the set as an escape, as [Components](#components) states, and a path segment percent-encodes it, as [Path segments](#path-segments) states.

## What makes it stable

The reference is built from names and containers only: the scope, the declared name, and the chain of containers between them. No line, no column, no byte offset and no index enters it. An edit above a declaration, a reformat, or a reordering of the fields of a struct or the members of a class leaves every reference in the file unchanged, so a suppression, a root or an edge written against it still matches. Three edits change a reference, and each is a change to the thing named: renaming the declaration, moving it to another package or module, and changing its container, such as moving a method to another type.

The position key `path:line:col` an analyzer uses inside one run is a different identifier with a different job, and the two never mix: the position locates the finding in the report, the reference identifies the symbol across reports.

A member is named, never numbered by its position in its container, so inserting a field or a method above another changes nothing. A reference carries no signature either, so adding a parameter changes nothing. The scope and the fragment are separated by `#` rather than by a dot, because a module path may itself contain dots and a dot would split such a reference ambiguously.

## Go

```text
go://<import-path>#<fragment>
```

### The Go scope

The scope is the import path of the package that declares the symbol: the module path from `go.mod`, then `/` and the package's directory below the module root, which is what `go list` reports as `ImportPath` and what `types.Package.Path()` returns. The package at the module root has the module path alone as its scope. A `main` package is scoped like any other. The corpus carries `go://example.com/app/cmd/tool#run`.

Two test packages exist per directory and they scope differently. A test file whose package clause names the production package (`package app`, in `catalog_test.go`) is a variant of the production package: the analyzer keys its declarations by position so each appears once, and its symbols share the production scope, `go://example.com/app#TestResolve`. A test file whose package clause carries the `_test` suffix (`package httpapi_test`) is a separate package whose path is the directory path with that suffix, `go://example.com/app/httpapi_test#TestSearch`. Neither carries the bracketed test-binary suffix that `go list -test` appends to the import path and `go/packages` keeps in a package's `ID`: the reference uses `PkgPath`, which is `example.com/app` for the variant and `example.com/app/httpapi_test` for the external package. The synthetic `main` package the toolchain builds for a test binary declares nothing of the target and is never a scope.

An import path neither starts nor ends with `/`, and each element is spelled as [Path segments](#path-segments) states: ASCII letters, digits and `-`, `.`, `_`, `~` as themselves, and every other byte percent-encoded. A module path holds nothing outside that set, but a package directory may: [`module.CheckImportPath`](https://pkg.go.dev/golang.org/x/mod/module#CheckImportPath) also admits `+`, so the package in directory `c++` is `go://example.com/app/c%2B%2B#`. The set contains no `#`, which is what lets the first `#` split the reference. The expressions below check the character set and the slash placement; they do not check the finer rules, such as an element not ending in a dot, because the toolchain already refused any package that breaks them.

### Declarations

A package-level declaration is its name: a function, a type of any kind, a constant or a variable, exported or not, with the case it was declared in.

```text
go://example.com/app#Resolve
go://example.com/app#normalize
go://example.com/app#Exact
```

A member is its container's name, a dot and its own name, and a chain of members is read from the package-level declaration inward. Three kinds of member exist.

**A method** is `Type.Method`, with no receiver star and no type arguments: `Catalog.ResolveAlias` for `func (c *Catalog) ResolveAlias`, and `List.Push` for `func (l *List[T]) Push`. The star carries nothing, because the language forbids a value-receiver and a pointer-receiver method of one name on one base type ([Go specification, method declarations](https://go.dev/ref/spec#Method_declarations)). The display name `(*Catalog).ResolveAlias` keeps the star and is `symbol.name`, which [`text-line.md`](text-line.md) renders and this page never carries. A method declared on an alias of a defined type belongs to the defined type, so its container is that type's name. An interface method takes the same form, `Fetcher.Fetch`.

**A struct field** is `Type.Field`. An embedded field is spelled by its field name, which the language defines as the unqualified type name ([Go specification, struct types](https://go.dev/ref/spec#Struct_types)): `Buffered.Buffer` for `*bytes.Buffer` embedded in `Buffered`. A field of an anonymous struct type is reached through the field that carries the type, whatever pointer, slice, array, channel or map-value wrappers sit between: `Manifest.Tools.Version` for `Tools []struct{ Name, Version string }`. A field always carries its struct: a field name alone is a package-level reference, and two structs may each declare a field of one name, so the whole chain is what identifies the field rather than labelling it.

**A type parameter** of a function is the function name followed by the parameter name in square brackets, the language's own instantiation syntax: `Best[T]` for `func Best[T Tag](want T, have []T)`. A type parameter of a method follows the method's own reference in the same brackets: `Catalog.Decode[T]` for `func (c *Catalog) Decode[T any](raw string) (T, error)`. The constraint never appears. The brackets carry the declaration's own type parameter and never a receiver type's, so `List.Map[T]` names `T` of `func (l *List[E]) Map[T any](f func(E) T) []T` and `E` belongs to `List`. An interface method declares no type parameters, so the form never applies to one. Only a function's and a method's type parameters have a form, because `DS1006` reports on functions and methods only; a type's parameters belong to the type and are not a subject ([`kinds.json`](../kinds.json), `DS1006`). The chain therefore carries at most one member: a type parameter is declared on a function or a method and nowhere else, a function declares one at package level and a method's container is a package-level type, so `Type.Method[T]` is the longest form and a deeper chain names no declaration.

A Go enumerated member is a package-level constant and takes the package-level form. Type arguments never appear on a container, in either language: the type parameter list is part of the declaration, not of its identity.

### The package, a file and a module directive

The package itself is the empty fragment, `go://example.com/app#`. It is the `symbol.parent` of every package-level declaration.

A source file is its base name followed by the `:file` selector, scoped by the import path of the directory that holds it, whatever package clause the file carries: `go://example.com/app/internal/legacy#render_windows.go:file`. The base name is a file operand, spelled as [Path segments](#path-segments) states, so `never built.go` is `never%20built.go:file`. The selector exists because a file name is not an identifier chain and must not be read as one: `render_windows.go` without the selector parses as the member `go` of `render_windows`. The file name is not folded into the scope, because an import path element may legally end in `.go`, so `go://…/legacy/render_windows.go#` would be the spelling of a package rather than of a file. A selector is an operand, a colon and a lowercase word, and every subject that is not an identifier chain carries one.

A `require` directive is the required module path followed by `:require`, scoped by the module whose `go.mod` carries it, which is the module path itself: `go://example.com/app#github.com/example/left:require`. The required version is the directive's value, not its identity, so it never appears: a bump leaves the reference unchanged. A `replace` directive is the replaced module path, then `@` and the version when the directive names one, then `:replace`: `go://example.com/app#github.com/old/mod@v1.2.3:replace`, or `#github.com/old/mod:replace` for a directive with no version. The version stays on a `replace` because two `replace` lines for one module at two versions are two directives. A nested module inside the target is its own scope. No other directive has a form, because no other directive is a finding subject (`DS1702`'s precondition in `kinds.json`).

### Go parameters

A parameter a `DS1401` finding names is the reference of the declaration whose part it is, followed by the parameter's name in parentheses, the language's own parameter-list syntax: `Resolve(limit)` for `func Resolve(name string, limit int)`, and `Catalog.ResolveAlias(name)` for a method, which names no receiver. The type parameters of a function do not appear, so a parameter of `func Best[T Tag](want T, have []T)` is `Best(have)`. A function literal no declaration declares has its parameters spelled under the declaration that holds it, the function or method whose body holds it or the package-level variable whose initializer holds it, or under the package's empty fragment where a blank declaration holds it: `run(line)` for a literal inside `run`, and `go://example.com/app#(line)` for one that `var _ = …` holds. One parameter list declares a name once, so two parameters of one function are two references. A declaration and the literals it holds may each declare a name, and their parameters of that name share one reference, as two parts of one declaration share its reference: an ignore entry or a baseline row naming that reference matches the finding of each. No spelling tells two such functions apart without a position or an ordinal, either of which an edit elsewhere in the holder would change. A parameter has no type and no position in its spelling, so adding a parameter changes no other parameter's reference. A receiver is no parameter: a `DS1402` finding carries its method's reference.

### Deliberately not representable in Go

Each of the following has no reference of its own. A finding whose subject is one of them carries the reference of the nearest enclosing symbol that has one, and its `position` and `symbol.name` say which part of that symbol it concerns.

- **A declaration inside a function body**: a local type, constant, variable or closure. A local name has no container chain from the package scope, and an ordinal within the body would change when a declaration is added above it. The enclosing function's reference stands for it. `DS1002` reports an unreferenced local constant or type this way, at its own position, under the `symbol.kind` its declaration's kind gives it.
- **A named result, an unnamed result, a receiver, a statement, a case clause and a store** (`DS1402` to `DS1406`). These are parts of a declaration, not declarations the analysis enumerates as symbols, and a statement has no name at all. The enclosing function or method is the reference; the finding's position locates the site. Two `DS1404` findings on one function share a reference and differ in position and `symbol.name`. A parameter is a part too, and the exception, spelled as [Go parameters](#go-parameters) states.
- **A blank-identifier declaration**, `var _ Iface = (*T)(nil)`. A package may hold any number of them, all named `_`, so the name cannot identify one, and an ordinal would not survive an insertion. Such a declaration is a root and is never itself reported dead; the one kind that reports at one, `DS1203`, carries the reference of the interface the assertion names, at the assertion's position. A satisfaction assertion of a type only dead code builds is no root and falls with that type, as the `interface-satisfaction` class of [`exemptions.json`](../exemptions.json) states.
- **`init` functions.** A package may declare several, all named `init`, and all are roots. A reference `#init` denotes every one of them in its package; a finding inside one is told apart by position.
- **A field of an anonymous struct that is a map key, a function parameter or result type, or an element of an interface method's signature.** The chain steps into an anonymous struct only through the wrappers named above, because a map's key struct and value struct could otherwise produce one reference for two fields. The carrying field or declaration is the reference.
- **A promoted field or method, a cgo name, and a symbol of a package outside the target.** None is a declaration of the target.

Three spellings parse and match nothing, and the self-check kinds are the safety net for each: a field written without its struct is syntactically a package-level reference; a type parameter in brackets on a declaration that declares none, a type or an interface method, is syntactically a function's or a method's; and an object path such as `T.UM0.RA1.F0` is syntactically a member chain. A suppression carrying one is reported as `DS9003`.

## TypeScript and JavaScript

```text
ts://<package-name>/<source-path>#<fragment>
```

### The TypeScript scope

The scope is the module: the name of the package the file belongs to, then `/`, then the file's path inside that package, with `/` as the separator, the file's own extension, and each segment spelled as [Path segments](#path-segments) states, so `src/my file.ts` is `src/my%20file.ts`. The package name is the `name` field of the nearest `package.json` at or above the file's directory, up to the target root, and the path is relative to that manifest's directory.

```text
ts://@example/app/src/wire.ts#
ts://@example/app/src/features/tabs/index.ts#TabStrip
```

When no manifest at or above the file carries a `name`, the package component is a single dot and the path is relative to the target root: `ts://./src/wire.ts#ServerEvent`. The two cannot collide, because an npm package name never starts with a dot ([validate-npm-package-name](https://github.com/npm/validate-npm-package-name)). An npm name also never contains `#`, `:`, whitespace or `*`, and contains `/` only after a leading `@scope`, which is what lets the package component be split from the path and lets a pattern's wildcard stay unambiguous. A name npm installed before its current rules, or a manifest key outside them, can hold other characters, such as `~`, `'`, `!`, `(`, `)` and `*` ([validate-npm-package-name](https://github.com/npm/validate-npm-package-name), `validForOldPackages`), so the package component percent-encodes ([RFC 3986, section 2.1](https://www.rfc-editor.org/rfc/rfc3986#section-2.1)) every UTF-8 byte of the name outside ASCII letters, digits, `.`, `_` and `-`, with uppercase hexadecimal digits, keeping the `@` and the `/` of a scoped name `@scope/name`: `left~pad` is `left%7Epad`. That is the one canonical spelling, compared as bytes like the rest of the reference, and a reader that recovers the name decodes it. Every name that is not empty is spelled.

Two packages of one name below the target root that each hold a file at one path spell a declaration of each with one reference. Such a reference names every declaration it spells. An edge side naming it names each of them and is present where one of them is, and an entry of a configuration key that names a declaration names each of them and matches where one of them does. An ignore-file entry and a baseline row carry the path of the file they bind, so each binds the declaration at that path alone.

The path names a source file, never an import specifier, so the extension is always present: one of `.ts`, `.tsx`, `.mts`, `.cts`, `.d.ts`, `.d.mts`, `.d.cts`, `.js`, `.jsx`, `.mjs` or `.cjs`, or the extension of a component file whose script blocks the analysis reads, one of those `ts.component_extensions` names (`.vue`, `.svelte` and `.astro` by default): `ts://@example/app/src/Panel.vue#Row.dead`. Because the configuration decides which extensions are component files, the expression checks the extension for its form only, a dot followed by letters and digits other than `json`, the form that key's values take: a `.json` file declares nothing a reference can name, and the `package.json` is a scope for the dependency form alone. The reference names the declaring file rather than a package entry point, because a module-local declaration that is not exported has no entry-point path at all, and `DS1002` reports exactly those.

A JavaScript file is scoped and spelled exactly as a TypeScript file, under the `ts` prefix: `ts://@example/app/scripts/build.mjs#bundle`.

### Components

A fragment is a chain of components joined by `.`, read from the module-level declaration inward. A component takes one of four spellings, and the spelling is decided by the name alone, never by what else the module declares, so it cannot change when a sibling is added. The name is the one the language holds, never the source text: a key's value with its escapes resolved, so `ab`, `\u0061b` and `"a\u0062"` are one component, `ab`.

- **An identifier name** is written bare: `TabStrip`, `default`, `static`, `größe`. The test is the ECMAScript `IdentifierName` production ([ECMA-262](https://tc39.es/ecma262/#prod-IdentifierName)), which admits reserved words, so `default` and `static` are bare.
- **A private name** keeps its leading `#`: `TabStrip.#frame` for `#frame = 0;`. The sign is part of the name in the language, `this.#frame` is how the source spells a use, and a class may declare `#frame` and `frame` side by side, so dropping the sign would merge two members. This is the one place a `#` appears after the scope separator, and rule 2 above already splits at the first `#`. A private name is only ever a member, so it never opens a fragment.
- **A string** is written in single quotes when the name is not an identifier name: `Headers.'content-type'`, `Kind.'tab-close'`, `Quirks.'it\'s'`. Inside the quotes a quote is `\'`, a backslash is `\\`, LF is `\n`, CR is `\r` and a tab stands for itself; every other character of [the unsafe set](#the-unsafe-set) is `\u{H}`, ECMAScript's escape of its code point, with uppercase hexadecimal digits and no leading zero: `Theme.'\u{1B}[31mX'`, `Files.'safe\u{202E}.exe'`, and `Keys.'\u{D800}'` for a lone surrogate. That escape is written for the characters of the set and no other, so `\u{41}`, `\u{1b}` and `\u{01B}` spell nothing and a key has one spelling. Every other character stands for itself, non-ASCII included. So every key's value has a spelling, and a reader that recovers the value decodes each escape. The quotes are single rather than double, so that a reference sits inside a JSON string with no escaping, which is where every document carries one, and so that the reference matches the spelling `text-line.md` fixes for `symbol.name`. A string key whose value is `#a` is `'#a'`, never the private name `#a`. A numeric key is a string in this sense, its value's string form ([ECMA-262](https://tc39.es/ecma262/#sec-numeric-types-number-tostring), `Number::toString`): `1.5` and `1.50` are `'1.5'`, and `0x10` and `16` are `'16'`. A bigint key has no spelling, because the compiler binds no member for one (its error TS1539, "A 'bigint' literal cannot be used as a property name").
- **A computed key** is the key's source text inside square brackets with every whitespace character of rule 5 removed: `TabStrip.[Symbol.iterator]` for `*[Symbol.iterator]()`. The text is compared as written, so `[Symbol.iterator]` and `[globalThis.Symbol.iterator]` are two references, which is right, because they are two declarations. A key whose text contains `]`, or a character of [the unsafe set](#the-unsafe-set) that is not whitespace, has no spelling.

### Module-level declarations and exports

A module-level declaration is one component: a function, class, interface, type alias, enum, namespace or variable, exported or not. `ServerEvent`, `measure`, `GAP`. A value and a type of one name in one module are one symbol under declaration merging, so they are one reference; the two meanings are not separable here, because the analysis reports the symbol, not a meaning of it.

A default export is spelled `default`, its export name: `export default class App {}` is `#default`, and so is the anonymous `export default class {}`. The local name, `App`, is `symbol.name` where one exists. A module has at most one default export, so the spelling is unambiguous.

An export specifier creates an alias symbol distinct from the declaration it names, and the analysis reports the two separately: a re-export nothing imports is a finding on the alias while the declaration behind it may be live. The alias is spelled by its exported name followed by `:alias`: `TabStrip:alias` for `export { TabStrip } from './features/tabs'`, `Strip:alias` for `export { TabStrip as Strip }`, `default:alias` for `export default App;` written as a statement, and `ns:alias` for `export * as ns from './m'`. The selector is what keeps `const a = 1; export { a };` apart, where the module holds a local `a` and an export alias `a` with one name. The alias is marked rather than the local, because the unexported local is the more frequent subject and reads better unmarked. An exported name that is not an identifier, `export { x as 'my-name' }`, is a quoted component with the selector: `'my-name':alias`. An export specifier inside a `declare module` block, an ambient module declaration or a module augmentation, creates its alias inside that block, so the block's own component comes first: `'*.vue'.default:alias` for `export default component;` inside `declare module '*.vue' { }`. The block's component is always quoted, whatever the module name, so `declare module 'lodash'` gives `'lodash'.default:alias` while the module declaration itself is `lodash`. The aliases two such blocks of one file declare under one exported name are therefore two references.

A name an import declaration binds is a symbol of its own file, distinct from the declaration it imports, because a binding nothing in the file reads is a finding while the declaration behind it may be live. It is spelled by its local name followed by `:import`: `basename:import` for `import { basename } from 'node:path'`, `path:import` for `import * as path from 'node:path'` and for `import path = require('node:path')`, and `React:import` for `import React from 'react'`. A file binds one name once, so the spelling is unambiguous.

A name a module-level destructuring declaration binds is a module-level variable of its own, spelled by that name: `export const { useField, useForm } = createHooks()` declares `useField` and `useForm`.

### A module-level constant's literal members

A property of an object type literal that is a type argument of a module-level `const`'s declared type, and a property of an object literal that initialises a module-level `const`, is spelled as the variable's component, a dot and the property's component, recursively through nested literals of either kind: `ts://@example/app/gen/v1/service_pb.ts#Backrest.getConfig` for `export const Backrest: GenService<{ getConfig: { … } }>`, `ts://@example/app/gen/eliza_connect.ts#ElizaService.methods.say` for `export const ElizaService = { methods: { say: { … } } }`, and `ts://@example/app/gen/config_pb.ts#PhoneType.UNSPECIFIED` for `export const PhoneType = { UNSPECIFIED: 0 } as const`. The form is the member form below, so a reader sees a constant's literal member spelled as a class's. Where two such literals of one variable declare one name, the variable stands for both, as the type-alias constituent rule below states for an alias.

### A discriminated union constituent

An object type literal that is a constituent of a union that is the declared type of a property, where the union tells its constituents apart by one property whose type is a string literal type, is spelled as the property's reference, a dot, the discriminant's literal as a quoted component, and the selector `:case`: `ts://@example/app/gen/config_pb.ts#RetentionPolicy.policy.'policyKeepLastN':case` for `policy: { case: "policyKeepLastN"; value: number } | { case: undefined; value?: undefined }`. The literal is always quoted, whatever its spelling, so the constituent is never read as a member named by the literal, and the selector keeps the form apart from a quoted member name. A constituent whose discriminant is not a string literal type, such as `{ case: undefined }`, has no reference.

### Members

A member is its container's component, a dot and its own component. The containers and their members:

| Container | Member | Example |
| --- | --- | --- |
| class | instance property, method, accessor | `TabStrip.cachedLayout`, `TabStrip.render` |
| class | static property or method | `TabStrip.count:static` |
| class | private name | `TabStrip.#frame` |
| interface | property, method | `ServerEvent.seq` |
| type alias | member of the object type it declares | `Layout.gap` for `type Layout = { gap: number; width: number }` |
| enum | member | `Kind.Resize`, `Kind.'tab-close'` |
| namespace | exported declaration, recursively | `Wire.Server.Event` |

An instance member is bare and **a static member always carries `:static`**, because a class may declare a static and an instance member of one name and the spelling must not depend on whether it does. One side is marked, and always marked, so the reference is canonical. A getter and a setter of one name are one symbol and one reference. A private modifier (`private cachedLayout`) changes nothing in the spelling; only the `#` form is spelled differently, because only it is a different name. A parameter property, a constructor parameter that carries a modifier, declares an instance member of its class and is spelled as one: `constructor(private readonly label: string)` in `TabStrip` declares `TabStrip.label`.

A member of a type alias is a member of the object type literal the alias declares, or of a literal that is a direct constituent of a union or intersection under it. Parentheses are syntax and are not a constituent: the direct constituents of a parenthesized type are the type's own, so `type Layout = ({ gap: number }) | { width: number }` declares `Layout.gap` and `Layout.width`, and the constituents of `(A | B) & C` are `A`, `B` and `C`. Where two constituents declare one member name, the member has no reference of its own and the alias stands for it. Nested classes do not exist as declarations in the language; a class inside a namespace is a namespace member, `N.C`, and a class expression assigned to a property has no name and no reference.

### Type parameters

A type parameter of a function or method is the function's or method's reference followed by the parameter name in angle brackets, the language's type-argument syntax: `decode<T>` for `export function decode<T>(raw: string): T`, `Codec.decode<T>` for a method, and `Codec.of:static<T>` for a static method, the selector first and the type parameter last. The chain carries any depth, because a container may nest: a class inside a namespace is a namespace member, so the type parameter of that class's method is `Wire.Server.Codec.decode<T>`. The constraint never appears, and a type's own parameters have no form, for the reason `DS1006` states. Go spells the same subject with square brackets; each language keeps its own bracket, and the two never meet in one reference.

### Parameters

A parameter a `DS1401` finding names is the reference of the declaration whose part it is, followed by the parameter's name in parentheses, the language's own parameter-list syntax: `partial(unread)` for `function partial(read: number, unread: number)`, `Codec.decode(raw)` for a method, `Codec.of:static(raw)` for a static method, the selector first and the parameter last, and `TabStrip(label)` for a constructor parameter that carries no modifier, which is a part of its class. A name a binding pattern of a parameter binds is spelled by that name, `measure(right)` for `function measure({ left, right })`. A function expression or an arrow function that no declaration declares has its parameters spelled under the declaration that holds it, or under the module's empty fragment where the module's top level holds it: `total(first)`, and `ts://@example/app/src/main.ts#(first)`. One parameter list declares a name once, so two parameters of one function are two references. Two functions one declaration or one module's top level holds may each declare a name, and their parameters of that name share one reference, as two parts of one declaration share its reference: an ignore entry or a baseline row naming that reference matches the finding of each. No spelling tells two such functions apart without a position or an ordinal, either of which an edit elsewhere in the holder would change. A parameter has no type, no default and no position in its spelling, so adding a parameter changes no other parameter's reference.

### The module and a dependency

The module itself is the empty fragment, `ts://@example/app/src/wire.ts#`. It is the `symbol.parent` of every module-level declaration and the reference of a file-level finding (`DS1601`, `DS1602`).

A manifest dependency is scoped by the manifest, `<package-name>/<path>`, the package name and the path being those the scope rule above gives the manifest as a file: a manifest that carries a `name` is its own nearest named manifest, so its path is `package.json`, and a nested manifest that carries none takes the name of the nearest manifest above it that carries one, or a single dot, and its path from that manifest's directory, or from the target root, as `ts://./static-src/package.json#html-validate:dev-dependency` does. The dependency is spelled by its own package name, percent-encoded as the scope's is, and followed by the selector of the section that declares it: `:dependency` for `dependencies`, `:dev-dependency` for `devDependencies`, `:peer-dependency` for `peerDependencies`, the three sections `DS1701` names in `kinds.json`.

```text
ts://@example/app/package.json#lodash:dependency
ts://@example/app/package.json#@types/node:dev-dependency
ts://./static-src/package.json#html-validate:dev-dependency
ts://@example/app/package.json#left%7Epad:dependency
```

The declared version range is the entry's value, not its identity, and never appears.

### Deliberately not representable in TypeScript

- **An overload signature.** A function with three overload signatures is one symbol with one reference. An index over the signatures would shift when a signature is inserted above it, which is the instability this grammar exists to avoid.
- **A constructor, a call signature, a construct signature and an index signature.** None has a name. The class or interface stands for them.
- **A declaration inside a function body, a binding element of a destructuring pattern inside a function body, a statement and a store**, for the reasons the Go section gives. The enclosing function or method is the reference. A parameter is the exception, spelled as [Parameters](#parameters) states.
- **A member of a class expression**, and a member whose key has no spelling, as [Components](#components) states: a computed key holding `]` or a character of the unsafe set, and a bigint key.
- **An `export =` assignment**, whose export name the compiler spells `export=`.
- **One meaning of a merged symbol**: the type half of a value-and-type pair, the namespace half of an enum-and-namespace merge. The symbol is the unit of analysis.

As in Go, a spelling can parse and match nothing: `#Green` for an enum member written without its enum is syntactically a module-level reference, and `ts://src/wire.ts#X` is syntactically a module in a package named `src`. Both are reported by the self-check kinds when a document carries them.

## Protocol Buffers

```text
proto://<package>#<fragment>
```

### The Protocol Buffers scope

The scope is the package the schema file's `package` statement declares, `v1` or `google.api`, or a single dot when the file declares none. A package never starts with a dot, so the two cannot collide. The scope is the package and not the file, because generated code names a declaration by its package-qualified name and a binding written from it must spell the same reference ([`bindings.md`](analysis/bindings.md)).

### Declarations

The fragment is the chain of declarations from the package inward, joined by `.`, each spelled by its declared name: a message `BackupRequest`, a nested message `RetentionPolicy.TimeBucketedCounts`, a field `BackupRequest.dry_run`, an enum value `DoRepoTaskRequest.Task.TASK_PRUNE`, a service `Backrest`, an RPC `Backrest.GetConfig`, and an extension `foo` at file level or `Msg.foo` inside the message that declares it.

```text
proto://v1#BackupRequest.dry_run
proto://v1#DoRepoTaskRequest.Task.TASK_PRUNE
proto://v1#Backrest.GetConfig
proto://.#Ping
```

- **An enum value is spelled inside its enum**, not by its protobuf full name, which places it beside the enum. The containment chain is what the grammar fixes in every language, and protoc refuses two siblings of one name.
- **A oneof member is a field of its message**, `RetentionPolicy.policy_keep_last_n`, because oneof members share the message's scope. The oneof itself has no reference: its members carry the findings.
- **A proto2 group is two declarations**, as protoc models it: its message `Msg.Result` and its field `Msg.result`.
- **A field is named, never numbered**, so renaming a field changes its reference, as for every other declaration, and renumbering it does not.

### A schema file

A schema file is its import path followed by the `:file` selector, scoped by the package it declares: `proto://v1#v1/service.proto:file`. Each segment of the import path is a file operand segment, spelled as [Path segments](#path-segments) states, so `my protos/a b.proto` is `my%20protos/a%20b.proto:file`. The import path is relative to the import root that holds the file, or to the target root where no import root holds it ([`schemas.md`](analysis/schemas.md), `schemas.3`), so a change of `proto.import_paths` or of a `buf.yaml` module root changes the reference.

### Deliberately not representable in Protocol Buffers

- **A map entry message**, which the compiler synthesises; the map field is the reference.
- **A `reserved` range or name, and an option value.** Neither is a declaration.
- **A oneof**, for the reason above.

## Path segments

A reference carries a path segment in three places: each element of a Go import path, in the scope and in the module path a `require` or `replace` operand names; each segment of a TypeScript source path, in the scope after the package and in the directories of a manifest's scope; and each segment of a file operand, the Go file name before `:file` and each segment of a Protocol Buffers import path before `:file`. Every path segment is spelled by its bytes: a byte of its set below as itself, and every other byte, `%` included, as `%` followed by the byte's value in two uppercase hexadecimal digits ([RFC 3986, section 2.1](https://www.rfc-editor.org/rfc/rfc3986#section-2.1)).

| Segment | Bytes spelled as themselves |
| --- | --- |
| Go import-path element | ASCII letters, digits, `.`, `_`, `~` and `-` |
| TypeScript source-path segment | every byte of a well-formed UTF-8 sequence except those of a character of [the unsafe set](#the-unsafe-set), of the whitespace of rule 5, and of `#`, `%`, `*`, `?` and `/` |
| File operand segment | the TypeScript set less `'`, `[`, `]`, `\` and `:` |

The sets keep what a reference cannot hold out of it: whitespace and the unsafe set (rules 4 and 5), the `#` that splits the scope from the fragment (rule 2), the `*` and `?` a root pattern reads as wildcards, and, in a file operand, which sits in the fragment, the `'` and `[` that open a quoted component or a computed key, the `:` that opens a selector, and the `\`. The TypeScript package component keeps its own set, as [The TypeScript scope](#the-typescript-scope) states. A byte that is not part of a well-formed UTF-8 sequence, which a file name may hold, is encoded too, so a reference is always well-formed UTF-8 and travels in a JSON document. The separator `/` is never encoded, because a segment never holds it, and a segment is never empty.

That spelling is the one canonical spelling, compared as bytes like the rest of the reference: `c++` is `c%2B%2B`, `my file.ts` is `my%20file.ts`, `a#b.ts` is `a%23b.ts`, `100%.ts` is `100%25.ts`, and `[id].tsx`, `größe.ts` and `v1.2` are spelled as they are. A reader that needs the path or the name a segment spells, to compare an entry's `path` with its `symbol` or to locate the file a reference names, decodes each `%` and its two digits to that byte. Matching never decodes: a reference matches when it is byte-identical to the canonical spelling. An escape whose digits are not uppercase hexadecimal, and a `%` that opens no escape, are outside every expression below, so a document carrying one is refused where its shape is checked. An escape of a byte the set spells as itself, such as `%41` for `A`, and an escape that decodes to a byte no segment holds, such as `%2F`, are well formed and spell no symbol: an edge side naming one is absent, a suppression naming one is a `DS9003`, and a root naming one is a `DS9004`. A reader therefore takes a segment as the spelling of a path segment only when it is not empty, its decoding holds no `/` and is neither `.` nor `..`, which name no file a reference scopes and would lead a reader that locates the file out of its directory, and its decoding, encoded again, gives the same bytes.

[`segment-corpus.json`](segment-corpus.json) is an array of cases. Each case names a `set` (`go-element`, `source-path` or `file-operand`), a `spelled` segment, whether that spelling is `canonical`, the bytes it spells as `raw_hex` (two lowercase hexadecimal digits per byte) for a canonical case, and a `reason`. The cases cover each set's boundary bytes, a byte that opens no well-formed UTF-8 sequence, well-formed sequences of two, three and four bytes, the C1 controls, the bidirectional controls and the whitespace past ASCII, and spellings that are not canonical: an escape of a byte spelled as itself, an escape of the separator, lowercase digits, a `%` with fewer than two digits, a raw character the set encodes, `.`, `..` and the empty segment.

## Patterns

A configured root may be a pattern (`roots.patterns` in [`config.schema.json`](../config.schema.json)). Each entry is matched against the reference of every symbol the analysis enumerates: `*` matches any run of characters including the solidus, `?` matches exactly one character counted as a Unicode code point, no other character is special, and an entry holding neither wildcard matches only the symbol whose reference it spells exactly. A pattern is matched against the canonical spelling, path segments encoded, so a root naming every declaration of `src/my file.ts` is `ts://./src/my%20file.ts#*`, and a path segment never holds a wildcard. The host hands the core every entry a language of the run reads: one with no `://`, one whose text before its first `://` holds a wildcard, and one whose text before it names a language the run analyzes. An entry the core matches to no symbol is a `DS9004` finding, its `symbol.ref` the entry as the configuration spells it, at line 1, column 1 of the document the `provenance` of `roots.patterns` names, or of `deadset.json` where no document supplied the key, unless a question or a lost reading holds the whole target of a language the entry reads, which may declare what it names.

```text
go://example.com/app#Catalog.*
go://example.com/app/internal/*#*
ts://@example/app/src/generated/*.ts#*
ts://@example/app/src/route-v?.ts#*
```

Patterns are accepted for roots only. An ignore entry, a baseline row and an edge name exact references, because an adjudication broader than one symbol masks findings nobody adjudicated.

[`pattern-corpus.json`](pattern-corpus.json) is an array of cases. Each case carries a `pattern`, a candidate `reference` an analysis enumerated, whether the pattern `matches` that reference, and a `reason`. The cases cover a star that runs across the solidus, the `#` and the `.`, a star that stands for no character, a question mark on an ASCII character and on a code point outside the Basic Multilingual Plane, an entry holding neither wildcard, a doubled star, which means what one star means, and the characters the rule reads as themselves: a dot, square brackets and a backslash. Every sample above is the pattern of a case. The grammar self-test in this repository reads the corpus, and a product's conformance suite reads it too.

## The grammar

The expressions are written in the intersection of two dialects, RE2 as Go's `regexp` package implements it ([syntax](https://pkg.go.dev/regexp/syntax)) and ECMAScript `RegExp` with no flags, so one string compiles unchanged in a Go implementation and in a TypeScript one; `text-line.md` follows the same rule. Two consequences shape the identifier classes. Neither dialect offers a Unicode identifier property without a flag, so an identifier character outside ASCII is written as a class that excludes `\x00-\xA0`, the whitespace past U+00FF and the bidirectional controls, which accepts every code point outside ASCII but the C1 controls, the bidirectional controls and the whitespace of rule 5, none of which an identifier holds; the expressions are therefore form checkers, not identifier validators, and the compiler that already accepted the declaration is the validator of its name. And ECMAScript without the `u` flag matches that class one UTF-16 code unit at a time while RE2 matches one code point, which gives the same answer for any run of non-ASCII characters, astral ones included, because neither half of a surrogate pair is a code point the class excludes. No escape spells a code point past U+00FF in both dialects, so a class that excludes the whitespace past U+00FF (U+1680, U+2000 to U+200A, U+2028, U+2029, U+202F, U+205F, U+3000 and U+FEFF) or the bidirectional controls (U+061C, U+200E, U+200F, U+202A to U+202E and U+2066 to U+2069) holds each of those characters as itself, one by one rather than as a range. A pattern of `roots.patterns` is matched by the rule [Patterns](#patterns) states and not by these expressions, and there the unit decides the answer: `?` counts a code point, so an implementation on UTF-16 strings matches with a code-point-aware engine (the ECMAScript `u` flag) and never a unit-wise one.

### Building blocks

| Name | Expression | Reads |
| --- | --- | --- |
| `PCT` | `%[0-9A-F]{2}` | one percent-encoded byte |
| `GO_ELEM` | `(?:[A-Za-z0-9._~-]\|PCT)+` | an import path element, percent-encoded |
| `TS_SEG` | `(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]\|PCT)+` | a TypeScript source-path segment, percent-encoded |
| `OP_SEG` | `(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?'\[\]\\:]\|PCT)+` | a file operand segment, percent-encoded |
| `GO_IDENT` | `(?:[A-Za-z_]\|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]\|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*` | a Go identifier |
| `GO_PATH` | `GO_ELEM(?:/GO_ELEM)*` | an import path or module path |
| `GO_VERSION` | `[A-Za-z0-9.+-]+` | a module version, as `go.mod` spells it |
| `GO_FILE` | `OP_SEG\.go` | a Go file's base name |
| `TS_IDENT` | `(?:[A-Za-z_$]\|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]\|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*` | an ECMAScript identifier name |
| `TS_QUOTED` | `'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]\|\\['\\nr]\|\\u\{(?:[0-8BCEF]\|1[0-9A-F]\|7F\|[89][0-9A-F]\|61C\|200[EF]\|202[89A-E]\|206[6-9]\|D[89A-F][0-9A-F]{2})\})*'` | a single-quoted component |
| `TS_COMPUTED` | `\[[^\]\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩]+\]` | a computed key |
| `TS_HEAD` | `(?:TS_IDENT\|TS_QUOTED)` | a component that may open a fragment |
| `TS_MEMBER` | `(?:TS_IDENT\|#TS_IDENT\|TS_QUOTED\|TS_COMPUTED)` | a component after a dot |
| `TS_PACKAGE` | `(?:@(?:[A-Za-z0-9._-]\|PCT)+/)?(?:[A-Za-z0-9._-]\|PCT)+` | an npm package name, percent-encoded, or `.` |
| `TS_EXT` | `(?:[A-Za-z0-9]{1,3}\|[A-Za-ik-z0-9][A-Za-z0-9]{3}\|j[A-Za-rt-z0-9][A-Za-z0-9]{2}\|js[A-Za-np-z0-9][A-Za-z0-9]\|jso[A-Za-mo-z0-9]\|[A-Za-z0-9]{5,})` | a file extension other than `json` |
| `TS_FILE` | `(?:TS_SEG/)*TS_SEG\.TS_EXT` | a source path with its extension, a script's or a component file's |
| `PROTO_IDENT` | `[A-Za-z_][A-Za-z0-9_]*` | a Protocol Buffers identifier |
| `PROTO_PACKAGE` | `(?:\.\|PROTO_IDENT(?:\.PROTO_IDENT)*)` | a package, or `.` |
| `PROTO_PATH` | `(?:OP_SEG/)*OP_SEG\.proto` | a schema file's import path |
| `SCHEME` | `[a-z][a-z0-9]*` | a language prefix |
| `SHAPE_SCOPE` | `(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩#%*]\|PCT)+` | a scope in the shape every document checks |
| `SHAPE_PLAIN` | `(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩'\[\]*%]\|PCT)` | a fragment character outside a quoted component and a computed key |
| `SHAPE_FRAGMENT` | `(?:SHAPE_PLAIN\|TS_QUOTED\|TS_COMPUTED)*` | a fragment in the shape every document checks |

### One expression per form

Each row is anchored, `^` to `$`, and is the whole reference. The corpus names the form of each case with the `form` value in the first column; several forms share one expression because they differ in what the symbol is, not in how the reference is spelled.

| Language | Corpus `form` | Expression |
| --- | --- | --- |
| go | `package` | `^go://GO_PATH#$` |
| go | `package-level` | `^go://GO_PATH#GO_IDENT$` |
| go | `method`, `interface-method`, `field` | `^go://GO_PATH#GO_IDENT(?:\.GO_IDENT)+$` |
| go | `type-parameter` | `^go://GO_PATH#GO_IDENT(?:\.GO_IDENT)?\[GO_IDENT\]$` |
| go | `parameter` | `^go://GO_PATH#(?:GO_IDENT(?:\.GO_IDENT)?)?\(GO_IDENT\)$` |
| go | `file` | `^go://GO_PATH#GO_FILE:file$` |
| go | `require` | `^go://GO_PATH#GO_PATH(?:@GO_VERSION)?:require$` |
| go | `replace` | `^go://GO_PATH#GO_PATH(?:@GO_VERSION)?:replace$` |
| ts | `module` | `^ts://TS_PACKAGE/TS_FILE#$` |
| ts | `module-level`, `default-export` | `^ts://TS_PACKAGE/TS_FILE#TS_HEAD$` |
| ts | `alias` | `^ts://TS_PACKAGE/TS_FILE#(?:TS_QUOTED\.)?TS_HEAD:alias$` |
| ts | `import` | `^ts://TS_PACKAGE/TS_FILE#TS_HEAD:import$` |
| ts | `class-member`, `private-member`, `interface-member`, `type-member`, `enum-member`, `namespace-member`, `computed-member`, `literal-member` | `^ts://TS_PACKAGE/TS_FILE#TS_HEAD(?:\.TS_MEMBER)+$` |
| ts | `static-member` | `^ts://TS_PACKAGE/TS_FILE#TS_HEAD(?:\.TS_MEMBER)+:static$` |
| ts | `case-constituent` | `^ts://TS_PACKAGE/TS_FILE#TS_HEAD(?:\.TS_MEMBER)+\.TS_QUOTED:case$` |
| ts | `type-parameter` | `^ts://TS_PACKAGE/TS_FILE#TS_HEAD(?:\.TS_MEMBER)*(?::static)?<TS_IDENT>$` |
| ts | `parameter` | `^ts://TS_PACKAGE/TS_FILE#(?:TS_HEAD(?:\.TS_MEMBER)*(?::static)?)?\(TS_IDENT\)$` |
| ts | `dependency` | `^ts://TS_PACKAGE/(?:TS_SEG/)*package\.json#TS_PACKAGE:(?:dependency\|dev-dependency\|peer-dependency)$` |
| proto | `message`, `enum`, `field`, `enum-member`, `service`, `rpc` | `^proto://PROTO_PACKAGE#PROTO_IDENT(?:\.PROTO_IDENT)*$` |
| proto | `file` | `^proto://PROTO_PACKAGE#PROTO_PATH:file$` |

### Expanded

The same twenty expressions with every block substituted, one per line under its language and form, for copying into a test. Every line compiles under Go's `regexp` and under an ECMAScript `RegExp` with no flags.

```text
go package
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#$

go package-level
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*$

go method, interface-method, field
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*(?:\.(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*)+$

go type-parameter
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*(?:\.(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*)?\[(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*\]$

go parameter
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#(?:(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*(?:\.(?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*)?)?\((?:[A-Za-z_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*\)$

go file
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?'\[\]\\:]|%[0-9A-F]{2})+\.go:file$

go require
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*(?:@[A-Za-z0-9.+-]+)?:require$

go replace
^go://(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*#(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+(?:/(?:[A-Za-z0-9._~-]|%[0-9A-F]{2})+)*(?:@[A-Za-z0-9.+-]+)?:replace$

ts module
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#$

ts module-level, default-export
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*')$

ts alias
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'\.)?(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'):alias$

ts import
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'):import$

ts class-member, private-member, interface-member, type-member, enum-member, namespace-member, computed-member, literal-member
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*')(?:\.(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|#(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'|\[[^\]\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩]+\]))+$

ts static-member
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*')(?:\.(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|#(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'|\[[^\]\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩]+\]))+:static$

ts case-constituent
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*')(?:\.(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|#(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'|\[[^\]\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩]+\]))+\.'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*':case$

ts type-parameter
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*')(?:\.(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|#(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'|\[[^\]\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩]+\]))*(?::static)?<(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*>$

ts parameter
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+\.(?:[A-Za-z0-9]{1,3}|[A-Za-ik-z0-9][A-Za-z0-9]{3}|j[A-Za-rt-z0-9][A-Za-z0-9]{2}|js[A-Za-np-z0-9][A-Za-z0-9]|jso[A-Za-mo-z0-9]|[A-Za-z0-9]{5,})#(?:(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*')(?:\.(?:(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|#(?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'|\[[^\]\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩]+\]))*(?::static)?)?\((?:[A-Za-z_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])(?:[A-Za-z0-9_$]|[^\x00-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩])*\)$

ts dependency
^ts://(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?]|%[0-9A-F]{2})+/)*package\.json#(?:@(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+/)?(?:[A-Za-z0-9._-]|%[0-9A-F]{2})+:(?:dependency|dev-dependency|peer-dependency)$

proto message, enum, field, enum-member, service, rpc
^proto://(?:\.|[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)#[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$

proto file
^proto://(?:\.|[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)#(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?'\[\]\\:]|%[0-9A-F]{2})+/)*(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩/#%*?'\[\]\\:]|%[0-9A-F]{2})+\.proto:file$
```

A reference is valid when it matches one of its language's expressions. A refused string in the corpus matches none of them.

### The shape every document checks

A document carrying a reference checks its shape and not its form: an edge side, an ignore entry, a baseline row, a finding's `symbol.parent`, its `symbol.ref` unless that carries a configuration's spelling ([`finding.schema.json`](../finding.schema.json)), and the `symbol` of a declaration the TypeScript section of a configuration names ([`config.schema.json`](../config.schema.json)), each matches the one expression below, and only the analyzer of the reference's own language checks the form, because a reference in shape that its language does not define is a self-check finding (`DS9003`, `DS9005`) rather than a usage error, and a third language joins without touching any document. The shape is written from the building blocks, so it admits every string every per-form expression admits, and the grammar self-test checks that it does.

| Name | Expression | Reads |
| --- | --- | --- |
| `REF_SHAPE` | `^SCHEME://SHAPE_SCOPE#SHAPE_FRAGMENT$` | a language prefix, `://`, a scope, `#` and a fragment |

It reads: a lowercase prefix and `://`; a scope that holds no whitespace, no character of the unsafe set, no `#` and no `*`, every `%` opening an escape with uppercase digits; then `#` and a fragment in which whitespace appears only inside a quoted component, the one character of the unsafe set there being a tab and each other written as an escape, a `*` only inside a quoted component or a computed key, `'`, `[` and `]` only as the quotes and brackets of one, and every `%` outside them opens an escape with uppercase digits. A Go type parameter `[T]` reads as a computed key and a TypeScript private name `#frame` as plain characters. Expanded:

```text
^[a-z][a-z0-9]*://(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩#%*]|%[0-9A-F]{2})+#(?:(?:[^\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩'\[\]*%]|%[0-9A-F]{2})|'(?:[^'\\\x00-\x08\x0A-\x1F\x7F-\x9F؜‎‏‪‫‬‭‮⁦⁧⁨⁩  ]|\\['\\nr]|\\u\{(?:[0-8BCEF]|1[0-9A-F]|7F|[89][0-9A-F]|61C|200[EF]|202[89A-E]|206[6-9]|D[89A-F][0-9A-F]{2})\})*'|\[[^\]\x00-\x20\x7F-\xA0                　﻿؜‎‏‪‫‬‭‮⁦⁧⁨⁩]+\])*$
```

## The corpus

[`symbol-ref-corpus.json`](symbol-ref-corpus.json) is an array of cases. Each case carries the `input` string, its `language`, the `form` it takes or nearly takes, whether it is `accepted`, a `reason`, and for an accepted case an `example` of one or two source lines the reference denotes. Every form above has at least one accepted case, and every rule has a refused near-miss: the display name with its receiver star, a parameter carrying its type, a field written with a slash, a trailing dot, a parenthesized selector, a `#` or a `!` as a member separator, a double-quoted string, a Go bracket on a TypeScript type parameter, an unquoted or double-quoted discriminant before `:case`, a leading dot or a field number in a Protocol Buffers fragment, a schema file with no `:file` selector, a package with a trailing dot, a percent-encoded identifier, a stray CR or LF, a raw character of the unsafe set other than a tab inside a quoted component, an escape with lowercase digits, with a leading zero or of a character outside the set, a spelling in which the selector precedes its operand, and, for every path segment, a raw space, a raw `#`, a raw `%`, lowercase escape digits and a `%` that opens no escape. Every refused case also carries `shape`, whether the expression of [The shape every document checks](#the-shape-every-document-checks) admits it, and every accepted case is admitted by it.

## What other documents fix

- [`finding.schema.json`](../finding.schema.json): the `symbol` object, its `ref`, `parent`, `name`, `kind` and `objectpath` fields, and what `symbol.ref` carries for a finding whose subject is a configured root (`DS9004`) or a declared edge (`DS9005`).
- [`report.schema.json`](../report.schema.json): the edge-evaluation record whose `symbol` is a reference, and the stale-suppression record whose `symbol.ref` is the reference the suppression named.
- `suppression.md`: the ignore entry and baseline row that carry a reference beside a path, and the inline directive that names none because its position is the declaration below it.
- [`config.schema.json`](../config.schema.json): `roots.patterns`, the one place a pattern is accepted.
- [`kinds.json`](../kinds.json): the kinds whose subjects fix which forms exist, and the self-check kinds that report a reference matching nothing.
- [`graph.md`](graph.md): the bytewise comparison of `symbol.ref` in the report order.
- [`sarif.md`](sarif.md): the `deadsetSymbolRef/v1` digest over the code, one LF and the reference.
- [`text-line.md`](text-line.md): `symbol.name`, the display form this page never carries.
