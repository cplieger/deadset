# A type that a test needs is no longer reported

A test often declares a type whose members nothing reads, such as `type Outer = { a: Inner }`. deadset reported `Inner` as unused then, although `Outer` does not compile without it.

## What is different

- What a member of a declaration in test code names is in use as long as the declaration is.
- `@types/bun` is in use when the code uses `Bun`. The package only refers to `bun-types`, which declares it, and deadset did not follow that. The same is true of any type package that refers to another one.

## What to change

- Remove suppressions of such findings. deadset names each one as out of date.
