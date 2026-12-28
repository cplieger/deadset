import { elementAccess } from "../element-access.ts";
import { indexedAccess } from "../indexed-access.ts";
import { keyofComparisons } from "../keyof-comparisons.ts";
import { moduleDeclarations } from "../module-declarations.ts";
import { overrides } from "../overrides.ts";
import { iteration } from "../symbol-keys.ts";
import { typeParameterReads } from "../type-parameter-reads.ts";
import { unimplementedCallees } from "../unimplemented-callees.ts";
import type { ReadRule } from "./read-rule.ts";

/**
 * Every read rule, each run over every side's walked files with the reference sources:
 * a consumer's read of a target member is a reference as the target's own is.
 */
export const READ_RULES: readonly ReadRule[] = [
  overrides,
  indexedAccess,
  elementAccess,
  keyofComparisons,
  iteration,
  typeParameterReads,
  unimplementedCallees,
  moduleDeclarations,
];
