import type { ResolvedConfig } from "../config.ts";
import type { EmitterInput } from "./emitter.ts";

/** The symbol kind of a source file. */
const FILE_SUBJECT = "file";

/**
 * Whether the configuration declares the run's matrix complete. The declaration is
 * about the projects the configuration lists, so a configuration declaring
 * completeness and listing no project declares it of a matrix the run derived, and a
 * derived matrix is never complete.
 */
function completeMatrix(config: ResolvedConfig): boolean {
  return (
    config.analysis.matrix.complete &&
    config.analysis.configurations.some((entry) => "project" in entry)
  );
}

/**
 * Every source file below the target root that no project of the matrix includes,
 * under a matrix the configuration declares complete: that declaration says the listed
 * projects are every one the target builds, so a file none of them includes is built
 * by nothing. Under a derived matrix there is none, because a project the derivation did
 * not find is no evidence that nothing builds the file.
 */
export function neverBuilt({ config, run, files }: EmitterInput): readonly TreeFile[] {
  if (!completeMatrix(config)) {
    return [];
  }
  const built = new Set(
    run.matrix.union.symbols
      .filter((symbol) => symbol.kind === FILE_SUBJECT)
      .map((symbol) => symbol.position.path),
  );
  return files.tree.filter((file) => !built.has(file.path));
}

/** One source file of the tree. */
type TreeFile = EmitterInput["files"]["tree"][number];
