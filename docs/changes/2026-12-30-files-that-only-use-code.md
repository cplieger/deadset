# Files that no configuration builds count as users

A test often lies outside every compiler configuration, or its configuration cannot be built before the package is, because the test imports `dist/`. deadset did not read such files. It then reported what only they use as unused: helper functions, methods and development dependencies.

## What is different

- deadset reads such a TypeScript or JavaScript file for what it uses. It still reports nothing about the file itself.
- What a test uses this way counts as used by a test, as before.

## What to change

- Remove suppressions of such findings. deadset names each one as stale.
- Read contract version 8.15.0 where you compare it.
