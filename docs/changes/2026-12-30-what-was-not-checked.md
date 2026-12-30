# A variant that does not build is named again

deadset checks a Go project once for each system and build tag its files name, and a TypeScript project once for each of its compiler configurations. A variant that does not build is left out. Now standard error names it with the first line of its error, as it did before v2.0.0-dev.75. The JSON report lists it in `configurations_not_built`, as before.

Nothing has to be changed.
