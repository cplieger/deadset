/**
 * Declared cross-language edges: the sides of the target's edges document that name a
 * symbol of this language. This front end never resolves the paired symbol: the core
 * links the two sides of each entry across languages.
 */

import { EDGES_SCHEMA } from "./contract/config.generated.ts";
import type { EdgeSide, EdgeSideName } from "./findings/boundary.ts";
import { readTargetDocument } from "./fs/document.ts";
import type { Host } from "./host.ts";
import { dotted, placeIn, positionAt, readStrict, StrictJSONError } from "./json-document.ts";
import { positionKey } from "./position.ts";
import { firstRefusal } from "./schema.ts";
import { UsageError } from "./usage.ts";

/** The name and the location the Contract fixes for the edges document. */
export const EDGES_FILE = "deadset-edges.json";

/** The language prefix of every reference this analyzer evaluates. */
const OWN_PREFIX = "ts://";

/** An edges document the Contract refuses: a malformed input, answered with the usage code. */
class EdgesError extends UsageError {
  constructor(at: string, reason: string) {
    super(`${at}: ${reason}`);
    this.name = "EdgesError";
  }
}

/** The sides of one edge, in the order a reader yields them. */
const SIDE_NAMES: readonly EdgeSideName[] = ["provides", "used_by"];

/**
 * Every side of a declared edge that names a symbol of this language, in document order,
 * `provides` before `used_by` within an edge. An absent document declares no edge. The
 * document is strict JSON held to the Contract's edges schema, and a defect in it is an
 * {@link EdgesError} at the line and column of the edge it is in, where it is in one.
 */
export function readEdgeSides(host: Host, targetRoot: string): readonly EdgeSide[] {
  const text = readTargetDocument(host, targetRoot, EDGES_FILE);
  if (text === undefined) {
    return [];
  }
  let read;
  try {
    read = readStrict(text, "edges");
  } catch (error: unknown) {
    if (!(error instanceof StrictJSONError)) {
      throw error;
    }
    throw new EdgesError(positionKey(positionAt(text, EDGES_FILE, error.offset)), error.message);
  }
  const value = read.value;
  const refused = firstRefusal(EDGES_SCHEMA, value);
  if (refused !== undefined) {
    const place = placeIn(value, refused.pointer, refused.member);
    const offset = place.length > 1 ? read.starts.get(place[1] ?? "") : undefined;
    const at =
      offset === undefined ? EDGES_FILE : positionKey(positionAt(text, EDGES_FILE, offset));
    const where = dotted(place);
    throw new EdgesError(at, where === "" ? refused.reason : `${where}: ${refused.reason}`);
  }
  const edges = (
    value as { readonly edges: Readonly<Record<string, Record<EdgeSideName, string>>> }
  ).edges;

  const sides: EdgeSide[] = [];
  for (const id of read.starts.keys()) {
    const edge = String(id);
    for (const side of SIDE_NAMES) {
      const symbol = edges[edge]?.[side];
      if (symbol?.startsWith(OWN_PREFIX) === true) {
        sides.push({ edge, side, symbol });
      }
    }
  }
  return sides;
}
