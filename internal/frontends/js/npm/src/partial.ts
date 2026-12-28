import type { NotBuilt } from "./load/discover.ts";
import { bytewise } from "./text/compare.ts";

/**
 * One line per derived configuration the run dropped, so a reader of the error stream sees where
 * the analysis was partial. The lines carry no prefix; the caller writes them as its own
 * diagnostics.
 */
export function partialNotes(notBuilt: readonly NotBuilt[]): readonly string[] {
  return [...notBuilt]
    .sort((a, b) => bytewise(a.id, b.id))
    .map(
      (one) =>
        `the derived configuration ${one.id} was not built and is not analyzed: ${one.error}`,
    );
}
