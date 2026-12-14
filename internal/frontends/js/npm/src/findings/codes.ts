/**
 * The shapes that select a declaration's code beside its fate: which container's type
 * parameters a code reads, whether an interface method is a marker, whether an export is
 * one nothing outside can import, and which narrowing codes each export may take. The
 * core decides each candidate the graph transfer sends from them.
 */

import { CODE } from "../contract/contract.generated.ts";
import type { InventorySymbol, SymbolKind } from "../inventory.ts";
import { OUTSIDE } from "../graph/union.ts";
import { entersByExports, runnerCalls, type RootKind } from "../roots/root-set.ts";
import { exposedTypes, exposes } from "../exposure.ts";
import { declarationKey } from "../ref.ts";
import type { EmitterInput } from "./emitter.ts";
import { publishes, subjectsOf, writeShaped, type Subjects } from "./subjects.ts";

/** The containers whose type parameters `DS1006` reports: a function, a class method and a type alias. */
const SIGNATURES: ReadonlySet<SymbolKind> = new Set(["function", "method", "type"]);

export function isSignature(kind: SymbolKind | undefined): boolean {
  return kind !== undefined && SIGNATURES.has(kind);
}

/**
 * The root kinds whose root of a file enters no export by name: a document's import roots
 * each export it imports, so an export it does not import is judged as in any file.
 */
const PER_NAME: ReadonlySet<RootKind> = new Set<RootKind>(["document-import"]);

/** Whether a root makes its file an entry file, or its declaration an entry, which a tool may read by name. */
function entersByName(kinds: ReadonlySet<RootKind> | undefined): boolean {
  return [...(kinds ?? [])].some(entersByExports);
}

/**
 * Whether the roots of a declaration's file enter it by name: a test runner's root
 * enters only an export the runner calls, so another export of a test file is judged.
 */
function fileEntersByName(
  kinds: ReadonlySet<RootKind> | undefined,
  symbol: InventorySymbol,
): boolean {
  const entering = [...(kinds ?? [])].filter(
    (kind) => entersByExports(kind) && !PER_NAME.has(kind),
  );
  return (
    entering.some((kind) => kind !== "test-runner") || (entering.length > 0 && runnerCalls(symbol))
  );
}

/** Whether one declaration is a declaration its file's export table names. */
function topLevelExport(s: Subjects, at: number, symbol: InventorySymbol): boolean {
  const parent = s.union.parent[at] ?? OUTSIDE;
  return symbol.exported && parent !== OUTSIDE && s.union.symbols[parent]?.kind === "file";
}

/**
 * Whether an interface method has implementations and every one has an empty body, or is
 * one whose implementations the run could not read in full.
 */
export function marker(input: EmitterInput, method: string): boolean {
  if (input.implementations.unknown.has(method)) {
    return true;
  }
  const bodies = [...(input.implementations.bodies.get(method)?.values() ?? [])];
  return bodies.length > 0 && bodies.every((empty) => empty);
}

/**
 * Whether one dead declaration is an unused export no code outside the target can import:
 * the manifest declares `exports` and no root reaches it.
 */
export function unreachable(s: Subjects, at: number, symbol: InventorySymbol): boolean {
  return (
    s.input.boundary.encapsulated &&
    topLevelExport(s, at, symbol) &&
    (s.visibility().rootedBy[at]?.size ?? 0) === 0
  );
}

/** What the narrowing kinds read about the run's consumers. */
interface World {
  readonly closed: boolean;
  readonly exposed: ReadonlySet<string> | "every";
}

function worldOf(s: Subjects): World {
  const { input } = s;
  const { declared, loaded } = input.boundary.consumers;
  const closed = input.config.consumers.complete && declared.every((id) => loaded.includes(id));
  const facts = s.visibility();
  return {
    closed,
    exposed: closed
      ? exposedTypes(
          s.union,
          facts.reach.map((reach) => reach === "outside"),
          input.boundary.carriers,
        )
      : new Set<string>(),
  };
}

/**
 * The narrowing codes each declaration has the shape of, by declaration id, before any
 * reference is judged: an export of a file, no re-export and none of the write-only
 * kind's shape, that a reference names and nothing enters by name. It may be a redundant
 * export keyword where no manifest export reaches its file or the world is closed, and an
 * unnecessary export where the world is closed, a root publishes it and no outside
 * program's type exposes it. A declaration of a generated file is narrowed only where
 * generated files are included, and each where the reach of its references names it.
 */
export function narrowingShapes(input: EmitterInput): ReadonlyMap<string, readonly string[]> {
  const s = subjectsOf(input);
  const facts = s.visibility();
  const world = worldOf(s);
  const writes = new Set(
    writeShaped(input).map(({ symbol }) => declarationKey(symbol.ref, symbol.position.path)),
  );
  const generated =
    input.config.analysis.generated_files === "include" ? undefined : input.files.generated;
  const out = new Map<string, readonly string[]>();
  s.union.symbols.forEach((symbol, at) => {
    const file = facts.fileOf[at] ?? OUTSIDE;
    if (
      generated?.has(symbol.position.path) === true ||
      !topLevelExport(s, at, symbol) ||
      writes.has(declarationKey(symbol.ref, symbol.position.path)) ||
      symbol.kind === "export-alias" ||
      entersByName(facts.rootedBy[at]) ||
      fileEntersByName(facts.rootedBy[file], symbol) ||
      (facts.named[at] ?? 0) === 0
    ) {
      return;
    }
    // The reach the run's references give is the front end's reading of where it may be
    // named, test code included; the core still decides each use it reads.
    const reach = facts.reach[at];
    const codes = [
      ...(reach !== "file" || (facts.published[file] === true && !world.closed)
        ? []
        : [CODE.redundantExportKeyword]),
      ...(reach === "package" &&
      world.closed &&
      publishes(facts.rootedBy[at]) &&
      !exposes(world.exposed, symbol)
        ? [CODE.unnecessaryExport]
        : []),
    ];
    if (codes.length > 0) {
      out.set(symbol.id, codes);
    }
  });
  return out;
}
