import type { RunGraph } from "../src/analysis.ts";
import type { Finding } from "../src/contract/report.generated.ts";
import type { Exemption } from "../src/exemptions/lifecycle.ts";
import type { InventorySymbol } from "../src/inventory.ts";
import { readRunOf, type ReadBy } from "./host.ts";

/** One declaration the host reports dead, by its id in the run's graph. */
export interface Dead {
  readonly id: string;
  readonly code: string;
  readonly relation: Finding["liveness_relation"];
}

/** What one run's detectors found, and what the host reports dead over it. */
export interface Detected {
  /** The run's merged reference graph. */
  readonly matrix: RunGraph["matrix"];
  /** Every exemption record the detectors found, each once. */
  readonly exempt: readonly Exemption[];
  /**
   * The records that hold something back: those on a declaration the host reports dead or
   * write-only, or inside one it reports dead, from the same graph with no record in it, in
   * the graph's declaration order.
   */
  readonly retained: readonly Exemption[];
  /** What an unanswered question or a guessed reference holds, in the run's site order. */
  readonly held: readonly string[];
  /** The data members the open retention holds back, whose own findings the transfer withholds. */
  readonly opened: ReadonlySet<string>;
  /**
   * The declarations the host reports dead or write-only from the same graph with no record
   * and no open retention in it: what the records and the retention hold back from.
   */
  readonly bare: ReadonlySet<string>;
  /** Each declaration the host reports dead at any confidence, in the report's order. */
  readonly dead: readonly Dead[];
}

/** The codes about a dead declaration. */
const DEAD_CODE = /^DS1[012]\d\d$/u;

/** The codes a record holds back: a dead declaration's, and a write-only one's. */
const HELD_CODE = /^DS1(?:[012]\d\d|301)$/u;

/**
 * The exemption records of `target` read in this process, and the declarations the host
 * reports dead from the same graph at the lowest confidence, under `by`'s configuration
 * document taken as written (serialization-contract stays as the document sets it).
 */
export function detected(target: string, by: ReadBy = {}): Detected {
  const { read, report, bare } = readRunOf(target, {
    serialization: true,
    minConfidence: "possible",
    ...by,
    bare: true,
  });
  const run = read.input.run;
  const union = run.matrix.union;
  const at = new Map(
    union.symbols.map((symbol) => [`${symbol.ref}\u0000${placeOf(symbol)}`, symbol.id] as const),
  );
  const idOf = (finding: Finding): string | undefined =>
    at.get(`${finding.symbol.ref}\u0000${finding.position.path}:${String(finding.position.line)}`);
  const dead = report.findings.flatMap((finding): Dead[] => {
    const id = idOf(finding);
    return id === undefined || !DEAD_CODE.test(finding.code)
      ? []
      : [{ id, code: finding.code, relation: finding.liveness_relation }];
  });
  const held = union.symbols.flatMap((symbol) => (run.held.has(symbol.id) ? [symbol.id] : []));
  let retained: readonly Exemption[] = [];
  let holding = new Set<string>();
  if (bare !== undefined) {
    holding = new Set(
      bare.findings.flatMap((finding) => {
        const id = idOf(finding);
        return id === undefined || !HELD_CODE.test(finding.code) ? [] : [id];
      }),
    );
    const parentOf = new Map(union.symbols.map((symbol) => [symbol.id, symbol.parent] as const));
    // A member of a dead container is dead with it, though the report names the container.
    const holds = (id: string): boolean => {
      for (let at: string | undefined = id; at !== undefined && at !== ""; at = parentOf.get(at)) {
        if (holding.has(at)) {
          return true;
        }
      }
      return false;
    };
    const byId = Map.groupBy(
      run.exempt.filter((record) => holds(record.id)),
      (record) => record.id,
    );
    retained = union.symbols.flatMap((symbol) => byId.get(symbol.id) ?? []);
  }
  return {
    matrix: run.matrix,
    exempt: run.exempt,
    retained,
    held,
    opened: run.opened,
    bare: holding,
    dead,
  };
}

function placeOf(symbol: InventorySymbol): string {
  return `${symbol.position.path}:${String(symbol.position.line)}`;
}

/** The component files among the declarations given, by path, ascending and each once. */
export function componentFilesOf(symbols: readonly InventorySymbol[]): readonly string[] {
  return [
    ...new Set(
      symbols
        .filter(
          (symbol) =>
            symbol.kind === "file" && /\.(?:vue|svelte|astro)$/u.test(symbol.position.path),
        )
        .map((symbol) => symbol.position.path),
    ),
  ].sort();
}
