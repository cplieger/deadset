# A name in a string hides fewer findings

deadset lowered a finding about a Go function, type, variable or constant to `possible` when any string of the program spelled its name, because a code generator could look it up so. `possible` is not shown unless you ask for it, so a dead function `list` stayed silent beside an error text `"list"`.

## What to change

- Expect new findings about Go code. A string counts only in a program that can look a declaration up by its name: one that links `go/ast` or `go/scanner`, one of which whatever reads Go source needs, or `plugin`.
- Read contract version 8.8.0 where you compare it.

Nothing changes for a generator in your module. The names it holds, or a package it imports holds, still lower the declarations they spell.
