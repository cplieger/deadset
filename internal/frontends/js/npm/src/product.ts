import { LANGUAGE_ROWS } from "./contract/contract.generated.ts";

/** The language this analyzer reads. */
export const LANGUAGE = "ts";

/** The analyzer's name: the one its language's row names, which every output spells it with. */
export const PRODUCT = LANGUAGE_ROWS[LANGUAGE].analyzer;

/** The text one thrown value carries. */
export function message(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/** The version in this tree, which names no release. */
export const UNNUMBERED = "0.0.0-devel";
