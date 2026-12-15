# Commands and configuration

This page lists what deadset reads, what it runs and what it writes. It is for anyone wiring deadset into CI or a script.

## Commands

| Command | What it does |
| --- | --- |
| `deadset analyze` | Runs the front end of every language in scope, decides every finding over the one graph they send, prints the result and exits with the verdict |
| `deadset explain <ref>` | Analyzes as `analyze` does, then prints why the declarations one public ref names are live or dead, and the findings about them |
| `deadset print-config` | Prints the resolved configuration as JSON and the source of every setting |
| `deadset print-languages` | Prints, as JSON, the languages a run puts in scope, the analyzers it runs and the languages it leaves out |
| `deadset version` | Prints the deadset version and the contract version it implements, one to a line |

Each command takes only the options listed for it, and `version` takes none. `explain` takes one argument, the public ref, after its options; every other command takes none. Any other option, a `--fix` flag among them, and any other argument end the run with exit code 2 and print the command's usage text. deadset only reports and never edits a source file.

## Explaining one symbol

`deadset explain` takes `--target`, `--scope`, `--central`, `--languages` and `--min-confidence`, runs the analysis `analyze` would run with them, and prints on standard output what the one graph says about the public ref its argument names, such as `go://example.com/app#used`:

```text
symbol: go://example.com/app#used
answer: live
declaration: go function at main.go:5:6
  configurations: linux-amd64
  holds: reached at caller
  step: reached at caller by reference, from go://example.com/app#main
  seed: reached at caller by main
findings: none
```

`answer` is `live` when a declaration carrying the ref holds a fact from a caller or an exemption, and `dead` otherwise. Each declaration carrying the ref gets a `declaration` line, its configurations and the facts it holds, then the path that gives it its strongest fact, from the declaration back to the root, exemption or record it starts at. A `step` names the edge's reason, the boundary role it crosses, such as `binds` from a Go declaration generated for a proto field, and the ref it comes from, in whatever language. A `finding` line names each finding the report lists about the ref, and a `withheld` line each one a dial or a record keeps out of the report, with what keeps it out. A ref no declaration of the run carries ends the run with exit code 2 and lists the refs that contain it.

## Flags of analyze

| Flag | Description | Default |
| --- | --- | --- |
| `--target` | The target root, which holds `deadset.json` | `.` |
| `--scope` | The scope document naming the target and its consumers, described in [Libraries and their consumers](scope.md) | _(unset)_ |
| `--central` | A central configuration, whose settings `deadset.json` overrides | _(unset)_ |
| `--template` | The template file the `template` format renders | _(unset)_ |
| `--sarif` | The file the `sarif` format is written to, which `--formats` must then name | _(unset)_ |
| `--baseline-write` | `on` to write `deadset-baseline.json` with the run's findings | `off` |
| `--exit-code` | `on`, or `off` to exit with 0 whatever the verdict | `on` |
| `--languages` | The languages in scope, `go` and `ts`, separated by commas | detected from the tree |
| `--min-confidence` | The lowest class reported: `certain`, `probable` or `possible` | `probable` |
| `--formats` | The formats, separated by commas: `text`, `json`, `github`, `sarif`, `template` | `text` |
| `--sort` | `position`, or `size` to list the largest deletion first | `position` |
| `--cascade` | How much of a dead component the renderings list: `roots`, or `full` for every member | `roots` |
| `--max-findings` | The most findings the report lists, `0` for every finding | `0` |
| `--fail-on` | The lowest severity that fails the run: `allow`, `warn` or `deny` | `deny` |

`print-config` takes `--target`, `--central`, `--languages`, `--min-confidence`, `--formats` and `--fail-on`, and `print-languages` takes `--target`, `--scope`, `--central` and `--languages`. A flag value outside its set ends the run with exit code 2. So do a `--central`, `--scope` or `--template` file that cannot be read, a `--scope` document the scope schema refuses, the `sarif` format without `--sarif`, and `--sarif` without the `sarif` format. A `--sarif` file that cannot be written ends the run with exit code 3 and `run failure: unwritten-output`.

## Configuration

deadset reads each setting from the first of four sources that sets it:

1. The flags on the command line.
2. `deadset.json` at the target root.
3. The central configuration `--central` names.
4. The setting's default.

The keys are those of the contract's [configuration schema](../contract/config.schema.json). A run exits with 2 on a key the schema does not declare, a value it refuses, or a document over 16 MiB. The table below names the settings deadset acts on itself. It checks every other setting and hands each language's settings to its front end, whose own docs describe them.

| Key | Default | Description |
| --- | --- | --- |
| `target.kind` | required | `application` or `library` for the whole target, or an object naming the kind of each language, as `{"go": "application", "ts": "library"}`, with both members. It is never inferred, and a run with no source setting it exits with 2. Where the languages' kinds differ, the merged report's kind is `mixed` and its `language_kinds` names each |
| `analysis.languages` | `[]` | The languages in scope, `go` or `ts`. Empty detects them from the tree |
| `providers.analyzers` | `deadset-go` for `go`, `deadset-ts` for `ts` | The entry claiming each language, described below |
| `reporters.formats` | `["text"]` | The formats, at least one |
| `reporters.fail_on` | `deny` | The lowest severity that fails the run |
| `reporters.sort` | `position` | `position`, or `size` to list the largest deletion first |
| `reporters.max_findings` | `0` | The most findings the report lists. `0` lists every one, and the exit code always counts every finding |

## Documents at the target root

Before any front end runs, deadset checks the documents it reads at the target root: the ignore file `deadset-ignore.json`, the baseline `deadset-baseline.json` and the edges document `deadset-edges.json`. A run exits with 2 on one that is not strict JSON, that the contract refuses or that is larger than 16 MiB, every entry checked whatever its language, and names the document and the entry. An absent document is none. A document that cannot be read ends the run with exit code 3 and `setup failure: unreadable-document`, as does one that is not a regular file inside the target root, such as a symbolic link to a file outside it or a named pipe. Every symbol reference must take the one shape the contract gives all of them, with the scope's path segments percent-encoded, whatever its language.

## How languages are detected

With `analysis.languages` empty, deadset reads the names of the files under the target, never their contents. Go is in scope when the tree holds a `go.mod`, or a `.go` file whose name starts with neither a full stop nor an underscore, the files the go command reads. TypeScript is in scope when it holds a `tsconfig*.json` or a `jsconfig*.json`, or a JavaScript file (`.js`, `.jsx`, `.mjs` or `.cjs`) whose name does not end with `.min.js`, `.min.cjs` or `.min.mjs`, the files its front end reads a program from. A `.ts` file alone does not put TypeScript in scope. Each language skips the directories its front end skips. Go skips `node_modules`, `testdata`, `vendor` and every directory whose name starts with a full stop or an underscore. TypeScript skips only `node_modules` and `.git`, so a `tsconfig.json` under `.config` or `testdata` puts it in scope. Protocol Buffers is in scope when the tree holds a `buf.yaml`, a `buf.work.yaml` or a `.proto` file outside `node_modules`, `vendor`, directories whose names start with a full stop, and the test-input directories `testdata`, `fixtures` and `__fixtures__`. Within a `buf.yaml` module, the schema files its `excludes` or `includes` leave out are not read, since `buf` does not build them. A tree whose only schema files are ones deadset does not read, or that holds a `buf.yaml` and no `.proto` file, holds no Protocol Buffers program: deadset then leaves Protocol Buffers out as it leaves out a language whose front end finds no program, as described below, and where `analysis.languages` names it the run ends with exit code 3 and `setup failure: no-program`. deadset reads Protocol Buffers itself, so nothing is installed for it, and a provider entry that claims it ends the run with exit code 2. A tree with no language in scope ends the run with exit code 3 and the line `setup failure: no-program`. The TypeScript front end also leaves out JavaScript files that git ignores, that are build output or that are minified by their line lengths, so where a tree's only JavaScript files are such files it finds no program. The run then leaves TypeScript out, prints a line naming the language it leaves out and why, and reports the other languages. A consumer that `--scope` declares and that holds only languages the run leaves out, or no language still in scope, is left out too, and the same line names it. A module is then named as it is in a tree with no JavaScript: a front end that was handed a module under another name, such as `.` for a target two languages load, runs again, and only that second run's graph is read. A failure of the second run ends the run with that front end's own failure line, as on a first run. Where no front end finds a program, the run leaves every language out and names each. With nothing left to analyze, it writes a report that names no language and no finding, with every rendering `--formats` asks for, and exits with 0, so a tree that holds only a `tsconfig.json` with no sources passes. Where Protocol Buffers is then the only language left in scope, deadset reads the schemas alone, as it does in a tree holding only schema files. A language `analysis.languages` names is always analyzed, so there its front end's `no-program` ends the run.

## The language census

`deadset print-languages` prints the census of the run `deadset analyze` would make with the same `--target`, `--scope`, `--central` and `--languages`. It plans that run, then stops before any analyzer runs, so it needs no analyzer installed. It does not read the ignore file, the baseline or the edges document, so `analyze` over the same target can still end at the check of those documents described above. A CI job can call it first to learn which analyzers to install:

```json
{
  "languages": [
    {
      "language": "go",
      "provenance": "detected"
    }
  ],
  "analyzers": [
    {
      "name": "deadset-go",
      "languages": [
        "go"
      ]
    }
  ],
  "left_out": []
}
```

- `languages` lists every language in scope. Its `provenance` is `detected` when the tree put the language in scope. When `analysis.languages` named it, the provenance is the source that named it, as `print-config` spells it, such as `flag: --languages`.
- `analyzers` lists every provider entry the run invokes, in the provider list's order, with the languages in scope it is handed. Protocol Buffers, which deadset reads itself, is in no entry.
- `left_out` is always empty: deadset reads every language it detects, and leaves out only a language whose front end then finds no program, which `print-languages` cannot know.

The census follows the contract's [census schema](../contract/census.schema.json). Where the plan ends the run, `print-languages` ends the same way and prints no census. A tree with no language in scope exits with 3 and `setup failure: no-program`, and a language no provider entry claims exits with 2. A detected language whose front end then finds no program is still left out by `analyze`, as the section above describes, since only that front end can tell.

## The provider list

`providers.analyzers` names, for each language that is not read in this process, the entry that claims it. The default is:

```json
[
  { "name": "deadset-go", "languages": ["go"], "command": "deadset-go" },
  { "name": "deadset-ts", "languages": ["ts"], "command": "deadset-ts" }
]
```

A language in scope that no entry claims ends the run with exit code 2. deadset runs no entry's command: each language has one front end, described below, whatever the entry names.

## Front ends

Each language in scope has one front end. Go and Protocol Buffers are read in this process. JavaScript and TypeScript are read by the `deadset-ts` worker, which deadset looks up on `PATH` and starts in the target root with a clean environment. A worker that is not found or does not start ends the run with exit code 3 and `run failure: missing-frontend`, and a worker of another build than the host ends it with `run failure: frontend-version`, naming both builds and the install command.

Every front end sends its graph of what it read, and deadset decides every finding over the one graph they make: what is reachable, the dead components, each finding's confidence and every suppression record, once for every language. A declared edge links its two sides in that graph, so `DS9005`, the stale edge, and `DS9004`, a configured root nothing matched, come from the same pass. deadset makes no network request.

## Outputs

Standard output carries the `text`, `json`, `github` and `template` formats, in the order `--formats` lists them. The `sarif` format is written to the file `--sarif` names. The `text` format ends with a line that counts the findings `--min-confidence` left out, when it left any out.

Standard error carries the summary line and, when a finding fails the run, one remediation line for each kind of thing the failing findings are about, counting those `reporters.max_findings` leaves out of the list: a declaration, a part of one, an import, a file, a dependency or a configuration record. Each line names the change that removes such a finding and the suppressions that can name it. A file or a configuration record has none, so its line offers no inline directive or `deadset-ignore.json` entry. It also names each language left out because its front end found no program, the count of stale suppressions when there are any, and the verdict when `--exit-code=off` hid it. What the worker printed is shown only when the run fails.

A run that ends with exit code 3 then prints exactly one class line. It opens with `setup failure: <class>:` for a cause in the project, or with `run failure: <class>:` for a cause in the environment or a front end, and names what failed and the fix. Each further failure follows on its own line as `<class>: <detail>`, with no prefix. A front end that fails for a cause deadset has no class for is `run failure: frontend-failed`, and any other error deadset has no class for is `run failure: product-fault`. An interrupt or a termination signal stops the front ends and ends the run with `run failure: interrupted-run`.

The `sarif` format writes SARIF 2.1.0 with one run. It reads the source lines its results name, inside the target root only. The `template` format renders the template `--template` names. The template uses the subset of Go's `text/template` that the contract's [template rendering](../contract/grammar/template.md) states. It reads the report by its JSON member names. A run that asks for `template` with no `--template` ends with exit code 2 before any front end runs. So does one that names a template that cannot be read or does not parse.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | No finding fails the run, and the report holds no stale suppression. Also the code of a run with `--exit-code=off` that produced a report, whatever its verdict |
| 1 | A finding at or above `reporters.fail_on`, or a stale suppression whatever its severity |
| 2 | The run was asked something it refuses: a malformed command line or configuration, no target kind, a `fix` flag, or a configuration, scope or template file that cannot be read |
| 3 | The run produced no answer, and standard error names the class: the tree holds no program, a consumer did not load or a document at the target root cannot be read (`setup failure:`), or a front end was missing, of another build or failed, a rendering or the baseline could not be written, or the run was interrupted (`run failure:`) |

A stale suppression fails the run whatever its severity. A run that ends with 2 or 3 keeps that code under `--exit-code=off`. When one front end stops on a setup failure, the run still ends with 3. The contract's [exit codes](exit-codes.md) page states the whole table.

## Versions

`deadset version` prints the version of the build and the contract version it implements, 8.2.0. The test suite checks the binary against the contract files under [`contract/`](../contract/) and uses [rapid](https://pkg.go.dev/pgregory.net/rapid) for property tests. Neither is part of the binary.
