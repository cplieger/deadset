# The list of analyzers is gone from the settings

`providers.analyzers` named the programs deadset ran for each language. deadset now reads Go itself and starts one worker for TypeScript and JavaScript, so the setting changed nothing.

## What to change

- Remove `providers` from `deadset.json` and from a central configuration. A run that finds it ends with exit code 2 and names the key.
- Read `languages` in the output of `deadset print-languages`. The list `analyzers` is gone: a target needs the `deadset-ts` worker when an entry of `languages` has the `language` `ts`, and nothing else is installed beside deadset. Install the worker of the same tag as deadset, as [Installing a dev tag](../install-dev.md) shows. A worker of another tag ends the run with exit code 3.
- To leave a language out, name the others in `analysis.languages`.
- Read contract version 8.7.0 where you compare it.
