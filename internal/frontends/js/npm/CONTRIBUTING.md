# Contributing to deadset-ts

The [shared rules](https://github.com/cplieger/.github/blob/main/CONTRIBUTING.md) for commits, releases, synced files and checks apply here.

## Rules

- The suite reads the Contract, the corpus and the vectors from the repository's `contract/`, `corpus/` and `internal/contract/testdata/`. A change to the issue kinds, schemas, exit codes or corpus edits them there, in the same change as the code it needs, and `npm run gen` rewrites the generated modules under `src/contract/`.
