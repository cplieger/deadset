# Contributing to deadset-ts

The [shared rules](https://github.com/cplieger/.github/blob/main/CONTRIBUTING.md) for commits, releases, synced files and checks apply here.

## Rules

- The suite reads the Contract, the corpus and the vectors from the repository's `contract/`, `corpus/` and `internal/contract/testdata/`. A change to the issue kinds, schemas, exit codes or corpus edits them there, in the same change as the code it needs, and `npm run gen` rewrites the generated modules under `src/contract/`.
- A change to a pin in `starters/package.json` records the rows on that pin again, in the same change: `DEADSET_STARTERS=record npm run test:starters -- -t '<row>: <generator>@<version>'` for each of them, which rewrites its file under `starters/records/`. `scripts/record-starters.sh`, run on Node 26, records every row whose record was made at other pins. The pinned run fails on a row whose record was made at other pins.
