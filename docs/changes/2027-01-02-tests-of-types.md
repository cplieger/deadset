# A test of types is a test as it stands

A file such as `options.test-d.ts` is run by the compiler alone. A constant, a type or an `export` in it is a check, whether or not anything names it. deadset reported such declarations as unused.

## What is different

- Nothing at the top level of a test of types is reported as unused, and no `export` there as needless. Its imports and the code inside its functions are still checked.
- A test of types is a test file whose name ends with `.test-d` or `.spec-d` before the extension, as Vitest and tsd name them, or one in a folder `test-d`.

## What to change

- Remove suppressions of such findings. deadset names each one as out of date.
