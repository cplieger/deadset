# A dependency that only a tool's configuration names is no longer certain

deadset reported a development dependency as unused with certainty when nothing imports it and no script runs it, although a tool's configuration names it. That happened with hooks in `package.json`, with files such as `.changeset/config.json`, with presets in a shared configuration helper and with a command in a script of a workspace package.

## What is different

A dependency counts as needed in more cases:

- A script of a package below runs its command.
- A file that a configuration module imports names it.
- A `require()` or an `import()` loads a computed name that begins like it, such as `eslint-` followed by a version.
- Its tool finds it without being told: `@vitest/coverage-v8`, `jest-environment-*`, `karma-*`, `@size-limit/*` and `eslint-import-resolver-*`.

A dependency is a `possible` finding, which the default level leaves out, when only one of these texts names it. deadset cannot tell whether a tool reads them:

- a member of `package.json` that no convention row knows, such as `husky` or `ava`
- a JSON or YAML file whose name, or whose directory's name, starts with a dot

## What to change

- Remove suppressions of `DS1701` for such dependencies. deadset names each one as stale.
- Read contract version 8.16.0 where you compare it.
