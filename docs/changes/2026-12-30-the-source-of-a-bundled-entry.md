# The source of an entry a bundler builds is found by its name

A TypeScript package often names a built file as its entry, such as `./dist/index.js`, and a bundler builds it. Until now deadset found the source of that file only when a compiler configuration writes it or a configuration file names it. Otherwise nothing led to the source, so deadset reported the package's whole public interface as unused.

## What is different

- deadset reads such an entry back to the nearest source file with the same name: `dist/index.js` to `src/index.ts`. It skips a directory for a format, as in `dist/esm/index.js`, and an ending such as `.min`. A built file with the name of its package leads to `index`.
- An import of a workspace package that is not built yet finds its source in the same way. Its configuration is checked now, where it was left out before.
- When no file has the name, the findings about files of that package are `possible` at most, so the default level leaves them out. Standard error names the entry.

- A compiler configuration with an option that TypeScript 7 does not know, such as `noStrictGenericChecks`, is read without that option, and standard error names it. Before, deadset left the whole configuration out.
- A project with more than about 120,000 references no longer ends with `Maximum call stack size exceeded`.

## What to change

- Name the source of an entry that standard error names in `ts.entry_files`.
- Expect new findings in workspaces: configurations that were left out before are read now.
- Read contract version 8.14.0 where you compare it.
