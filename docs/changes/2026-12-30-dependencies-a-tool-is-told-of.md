# A dependency that only a tool's configuration names is no longer certain

deadset reported a development dependency as unused with certainty when nothing imports it and no script runs it, although a tool's configuration names it. That happened with hooks in `package.json`, with files such as `.changeset/config.json`, with presets in a shared configuration helper and with a command in a script of a workspace package.

## What is different

A dependency counts as needed in more cases:

- A script of a package below runs its command.
- A file that a configuration module imports names it, or a key of such a module does, as in `plugins: { autoprefixer: {} }`. A `package.json` above the module's package may declare it.
- A step of an action in the same repository runs its command, where a workflow uses the action by its path.
- It is a type package that `package.json` declares under another name with `npm:`, and a file imports the package it describes.
- A `require()` or an `import()` loads a computed name that begins like it, such as `eslint-` followed by a version.

A dependency is a `possible` finding, which the default level leaves out, in these cases, because deadset cannot tell whether a tool uses it:

- Only a member of `package.json` that no convention row knows names it, such as `husky` or `ava`.
- Only a JSON or YAML file names it whose name, or whose directory's name, starts with a dot. The name of such a file counts too, as in `.huskyrc.json`.
- Only a text in quotation marks in a source file names it, such as code that the file writes or evaluates.
- Its tool can find it without being told: `@vitest/coverage-v8`, `jest-environment-*`, `karma-*`, `@size-limit/*` and `eslint-import-resolver-*`.

## What to change

- Remove suppressions of `DS1701` for such dependencies. deadset names each one as stale.
- Read contract version 8.16.0 where you compare it.
