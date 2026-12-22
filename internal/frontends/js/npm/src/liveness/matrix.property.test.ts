import * as fc from "fast-check";
import { describe, expect, it } from "vitest";
import type { InventorySymbol } from "../inventory.ts";
import { matrixOf, type Configured } from "./matrix.ts";
import { sweep } from "./sweep.ts";
import { policyOf } from "../../__test-helpers__/sweep.ts";
import type { Reference } from "../references.ts";

const PATH = "src/a.ts";

/** One declaration of the drawn file at one line, as the inventory spells it. */
function declaration(
  line: number,
  name: string,
  kind: InventorySymbol["kind"] = "function",
): InventorySymbol {
  return {
    id: `${PATH}:${String(line)}:1`,
    ref: `ts://@example/drawn/${PATH}#${name}`,
    name,
    kind,
    position: { path: PATH, line, column: 1 },
    endLine: line,
    parent: kind === "file" ? "" : `${PATH}:1:1`,
    exported: false,
    visibility: "public",
    static: false,
  };
}

const FILE = declaration(1, PATH, "file");
/** The one declaration every configuration holds and roots: a caller the configuration names. */
const MAIN = declaration(2, "main");
const FUNCTIONS = Array.from({ length: 6 }, (_, at) => declaration(10 + at, `f${String(at)}`));

/** One call from a function to a function. */
interface Call {
  readonly from: number;
  readonly to: number;
}

/** One configuration of a drawn matrix: what it holds, and who calls what in it. */
interface DrawnConfiguration {
  /** The functions the configuration's project holds. */
  readonly held: readonly number[];
  /** The held functions `main` calls. */
  readonly fromMain: readonly number[];
  /** The calls between held functions. */
  readonly calls: readonly Call[];
  /** Whether the configuration holds the file only for the references it makes. */
  readonly referenceOnly: boolean;
}

/** The calls of a configuration holding no function. */
const NO_CALLS: readonly Call[] = [];

const configuration: fc.Arbitrary<DrawnConfiguration> = fc
  .subarray(FUNCTIONS.map((_, at) => at))
  .chain((held) => {
    const calls =
      held.length === 0
        ? fc.constant(NO_CALLS)
        : fc.uniqueArray(
            fc.record({ from: fc.constantFrom(...held), to: fc.constantFrom(...held) }),
            { maxLength: 4, selector: (call) => `${String(call.from)}>${String(call.to)}` },
          );
    return fc.record({
      held: fc.constant(held),
      fromMain: fc.subarray(held),
      calls,
      referenceOnly: fc.boolean(),
    });
  });

const matrix = fc.array(configuration, { minLength: 1, maxLength: 5 });

function reference(from: InventorySymbol, to: InventorySymbol, at: number): Reference {
  return {
    from: from.id,
    to: to.id,
    position: { path: PATH, line: from.position.line, column: 2 + at },
    use: "read",
    resolution: "batch",
    test: false,
  };
}

/** What the passes would answer for one drawn configuration. */
function configured(drawn: DrawnConfiguration, index: number): Configured {
  const fn = (at: number): InventorySymbol => FUNCTIONS[at] ?? MAIN;
  return {
    configuration: `c${String(index)}`,
    symbols: [FILE, MAIN, ...drawn.held.map(fn)],
    references: [
      ...drawn.fromMain.map((to, at) => reference(MAIN, fn(to), at)),
      ...drawn.calls.map((call, at) => reference(fn(call.from), fn(call.to), at)),
    ],
    roots: [{ id: MAIN.id, kind: "configured", source: "main" }],
    testFiles: [],
    referenceOnly: drawn.referenceOnly ? [PATH] : [],
  };
}

/**
 * The functions one configuration holds dead: those no reference names, or those `main`
 * reaches no path of calls to. Every reference counts, a dead caller's included.
 */
function deadIn(drawn: DrawnConfiguration): Set<number> {
  const named = new Set([...drawn.fromMain, ...drawn.calls.map((call) => call.to)]);
  const reached = new Set<number>();
  const queue = [...drawn.fromMain];
  for (let next = queue.pop(); next !== undefined; next = queue.pop()) {
    if (reached.has(next)) {
      continue;
    }
    reached.add(next);
    queue.push(...drawn.calls.filter((call) => call.from === next).map((call) => call.to));
  }
  return new Set(drawn.held.filter((at) => !named.has(at) || !reached.has(at)));
}

/**
 * The functions of `reportable` some configuration calls from a function outside it, or
 * one already kept, until none joins: deleting one would break that compile.
 */
function compiledReferences(
  drawn: readonly DrawnConfiguration[],
  reportable: ReadonlySet<number>,
): ReadonlySet<number> {
  const kept = new Set<number>();
  for (let changed = true; changed;) {
    changed = false;
    for (const one of drawn) {
      for (const call of one.calls) {
        const live = !reportable.has(call.from) || kept.has(call.from);
        if (live && reportable.has(call.to) && !kept.has(call.to)) {
          kept.add(call.to);
          changed = true;
        }
      }
    }
  }
  return kept;
}

describe("the matrix intersection", () => {
  /**
   * Property dead-code-suite/P11: for any matrix of configurations, each holding its own
   * declarations and making its own references, a declaration is reported exactly when it
   * is dead in every configuration that holds it and no configuration calls it from a
   * declaration the matrix does not report, a declaration no configuration holds is not
   * reported at all, and each reported one names the configurations that hold it. A
   * configuration holding the file only for its references still keeps what it uses
   * live, and a declaration no other configuration holds is not reported.
   */
  it("reports only what is dead in every configuration that holds it", async () => {
    await fc.assert(
      fc.property(matrix, (drawn) => {
        const swept = sweep(
          matrixOf(drawn.map(configured)),
          policyOf({
            marked: [],
            mode: { production: true },
          }),
        );
        const dead = drawn.map(deadIn);
        const reportable = new Set(
          FUNCTIONS.flatMap((_symbol, at) =>
            drawn.some((one) => one.held.includes(at) && !one.referenceOnly) &&
            drawn.every((one, index) => !one.held.includes(at) || dead[index]?.has(at))
              ? [at]
              : [],
          ),
        );
        const compiled = compiledReferences(drawn, reportable);
        const expected = FUNCTIONS.flatMap((symbol, at) => {
          const holders = drawn.flatMap((one, index) =>
            one.held.includes(at) ? [`c${String(index)}`] : [],
          );
          return reportable.has(at) && !compiled.has(at)
            ? [`${symbol.name} ${holders.join(",")}`]
            : [];
        });

        expect(
          swept.candidates.map(
            (candidate) =>
              `${FUNCTIONS.find((one) => one.id === candidate.id)?.name ?? candidate.id} ${candidate.configurations.join(",")}`,
          ),
        ).toEqual(expected);
      }),
    );
  });
});
