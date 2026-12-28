/**
 * The records the inline directives resolve to, in grammar/suppression.md's vocabulary.
 * `inline.ts` reads them; the graph transfer sends each record as a mark, and the host,
 * which reads the ignore file and the baseline itself, decides what every record does.
 */

import { KIND_ROWS, type Subject } from "../contract/contract.generated.ts";
import { positionKey, type Position } from "../position.ts";
import { UsageError } from "../usage.ts";

/**
 * One suppression record: one code bound to one site. A directive naming two codes is two
 * records with one reason, and a directive above a line that declares two symbols is one
 * record per declaration.
 */
export interface SuppressionRecord {
  readonly code: string;
  /** The stable symbol reference named or bound, empty for a directive that bound nothing. */
  readonly symbol: string;
  /** The directive's own file. */
  readonly path: string;
  /** Never blank: a suppression carrying no reason is a {@link Refusal}. */
  readonly reason: string;
  /** The declaration the record binds, empty where it bound none. */
  readonly bound: string;
  /** Where the directive is written. */
  readonly site: Position;
}

/**
 * One code of a directive that lacks its reason, which the grammar refuses with a finding
 * (`DS9001`) rather than with an exit: it binds nothing, and the host reports it.
 */
export interface Refusal {
  readonly code: string;
  readonly site: Position;
}

/** The inline directives of one run, in reading order. */
export interface Suppressions {
  /** By position. */
  readonly records: readonly SuppressionRecord[];
  readonly refusals: readonly Refusal[];
}

/**
 * A directive the grammar refuses before any finding exists: an instruction the analysis
 * cannot carry out. It is a malformed input, so the run answers it with the usage code.
 */
export class SuppressionError extends UsageError {
  constructor(site: Position, text: string, want: string) {
    super(`inline ${siteText(site)}: ${text}: want ${want}`);
    this.name = "SuppressionError";
  }
}

/** Where a position is written, as an error names it: the file alone where it has no line. */
function siteText(site: Position): string {
  return site.line > 0 ? positionKey(site) : site.path;
}

/** The subject of the kind each live code names. */
const SUBJECT_OF_CODE: ReadonlyMap<string, Subject> = new Map(
  KIND_ROWS.map((row): [string, Subject] => [row.code, row.subject]),
);

/**
 * Whether a code is a part kind, whose record withholds its finding and marks nothing:
 * the record says the part is wanted, not that the declaration holding it is.
 */
export function isPartKind(code: string): boolean {
  return SUBJECT_OF_CODE.get(code) === "part";
}
