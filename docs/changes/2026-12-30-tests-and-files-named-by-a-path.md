# Tests of any runner and files named by a path are in use

deadset knows how some test runners find their tests. A test of another runner, or of an older version, was reported as a file that nothing imports, and with it all that only the test uses. A file that code names by a path, such as `join(__dirname, "lib", "worker.js")`, was reported as well, unless the path went to `new Worker`.

## What is different

- A file is a test when nothing imports it, its top level runs, and it imports a test library such as `chai` or registers tests with `describe`, `it`, `suite` or `test`.
- A path made of the file's own directory and fixed text counts as a use of the file it names. deadset knows `__dirname`, `import.meta.dirname` and the usual `dirname(fileURLToPath(import.meta.url))`, with `join`, `resolve`, a template or `+`.
- A name that a module exports again stays in use when a test extends it with `declare module "../src/index.ts"`.
- A type whose calls return new versions of the type no longer ends the run with `Maximum call stack size exceeded`.
- What a file named by a path exports is `possible` at most, because the code that loads it may read the exports.

## What to change

- Remove suppressions of such findings. deadset names each one as stale.
- Read contract version 8.17.0 where you compare it.
