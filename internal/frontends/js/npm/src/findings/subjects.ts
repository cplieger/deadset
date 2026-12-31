/**
 * The subject index of one run: the facts about the run's declarations that more than one
 * reader of the graph transfer reads, built once per run, so none of them derives one of
 * these facts again.
 */

import type { InventorySymbol, SymbolKind } from "../inventory.ts";
import { OUTSIDE, type Graph } from "../graph/union.ts";
import { positionKey, type SpanPosition } from "../position.ts";
import { PUBLISHING, type RootKind } from "../roots/root-set.ts";
import type { EmitterInput } from "./emitter.ts";
import { lineKey } from "./expected-errors.ts";

/** How far the references to one declaration reach, from the narrowest. */
type Reach = "file" | "package" | "outside";

/** Whether one of the root kinds publishes the declaration they name. */
export function publishes(kinds: ReadonlySet<RootKind> | undefined): boolean {
  return [...(kinds ?? [])].some((kind) => PUBLISHING.has(kind));
}

/** Where each declaration's references reach, which the narrowing kinds read. */
interface Visibility {
  /** The position of the file that holds each declaration. */
  readonly fileOf: readonly number[];
  /** The root kinds naming each declaration. */
  readonly rootedBy: readonly ReadonlySet<RootKind>[];
  /** Per file, whether a manifest export reaches a declaration it holds. */
  readonly published: readonly boolean[];
  /** Per declaration, how many references name it, and how far they reach. */
  readonly named: readonly number[];
  readonly reach: readonly Reach[];
}

/** How one declaration's counted references divide for the write-only kind. */
interface Uses {
  readonly writes: SpanPosition[];
  reads: number;
  /** The import bindings only the writes use. */
  readonly alone: Set<string>;
}

/** One declaration the write-only kind reports, with its uses. */
export interface WrittenSubject {
  readonly symbol: InventorySymbol;
  readonly held: Uses;
}

/** The facts of one run the graph transfer shares. */
export interface Subjects {
  readonly input: EmitterInput;
  readonly union: Graph;
  /** The declarations the roots name as a library's published API. */
  readonly published: ReadonlySet<string>;
  readonly visibility: () => Visibility;
  /** Per type parameter, the declarations whose references name it. */
  readonly namedBy: () => ReadonlyMap<string, ReadonlySet<string>>;
  /** The members nothing references that are brands of their declaring type. */
  readonly brands: () => ReadonlySet<string>;
}

/** A value computed on its first read. */
function once<T>(compute: () => T): () => T {
  let held: { readonly value: T } | undefined;
  return () => (held ??= { value: compute() }).value;
}

const BUILT = new WeakMap<EmitterInput, Subjects>();

/** The subject index of one run, built on the first read and shared by every later one. */
export function subjectsOf(input: EmitterInput): Subjects {
  const known = BUILT.get(input);
  if (known !== undefined) {
    return known;
  }
  const union = input.run.matrix.union;
  const symbols = new Map(union.symbols.map((symbol) => [symbol.id, symbol]));
  const published = new Set(
    union.rooted
      .filter((root) => root.kind === "published-api")
      .flatMap((root) => union.symbols[root.at]?.id ?? []),
  );
  const namedBy = once(() => typeParameterNamers(input, symbols));
  const built: Subjects = {
    input,
    union,
    published,
    visibility: once(() => visibilityOf(union)),
    namedBy,
    brands: once(() => brandMembers(input, namedBy())),
  };
  BUILT.set(input, built);
  return built;
}

/**
 * Folds the run's references into the reach of each declaration. A reference reaches the
 * file that holds the declaration that makes it. A reference from a declaration the
 * inventory does not hold is made by a consumer, and one from a re-export a manifest export
 * reaches stands for every consumer importing the name it publishes; either reaches outside
 * the package.
 */
function visibilityOf(graph: Graph): Visibility {
  const { symbols, parent } = graph;
  const fileOf = symbols.map((_symbol, at) => {
    let file = at;
    while (file !== OUTSIDE && symbols[file]?.kind !== "file") {
      file = parent[file] ?? OUTSIDE;
    }
    return file;
  });
  const rootedBy = symbols.map(() => new Set<RootKind>());
  for (const root of graph.rooted) {
    rootedBy[root.at]?.add(root.kind);
  }
  const published = symbols.map(() => false);
  symbols.forEach((_symbol, at) => {
    const file = fileOf[at] ?? OUTSIDE;
    if (file !== OUTSIDE && publishes(rootedBy[at])) {
      published[file] = true;
    }
  });

  const order: readonly Reach[] = ["file", "package", "outside"];
  const wider = (a: Reach, b: Reach): Reach => (order.indexOf(a) >= order.indexOf(b) ? a : b);
  const inGraph = symbols.map(() => 0);
  const reach = symbols.map((): Reach => "file");
  graph.out.forEach((edges, from) => {
    const republished = symbols[from]?.kind === "export-alias" && publishes(rootedBy[from]);
    for (const edge of edges) {
      inGraph[edge.to] = (inGraph[edge.to] ?? 0) + 1;
      const scope: Reach = republished
        ? "outside"
        : fileOf[from] === fileOf[edge.to]
          ? "file"
          : "package";
      reach[edge.to] = wider(reach[edge.to] ?? "file", scope);
    }
  });
  const named = graph.made.map((counts) => counts.production + counts.test);
  // A test root's count names the declaration from no file, so it widens no reach.
  for (const one of graph.testRooted) {
    named[one.at] = (named[one.at] ?? 1) - 1;
  }
  named.forEach((count, at) => {
    if (count > (inGraph[at] ?? 0)) {
      reach[at] = "outside";
    }
  });
  return { fileOf, rootedBy, published, named, reach };
}

/**
 * Whether one declaration is a subject of the write-only kind: a module-level variable,
 * a member of an object type, or a class member that is state rather than code. A getter
 * or a setter is code, so a store into one runs it.
 */
function writable(input: EmitterInput, symbol: InventorySymbol): boolean {
  if (symbol.kind === "variable" || symbol.kind === "type-member") {
    return true;
  }
  return symbol.kind === "class-member" && !input.stores.accessors.has(symbol.id);
}

/**
 * Every declaration of the write-only kind's shape, with its uses: one the run's stores
 * write and never read, of a kind the kind judges and no exemption holds, whether or not
 * anything references it.
 */
export function writeShaped(input: EmitterInput): readonly WrittenSubject[] {
  const { stores } = input;
  const uses = new Map<string, Uses>();
  for (const reference of stores.references) {
    let held = uses.get(reference.to);
    if (held === undefined) {
      held = { writes: [], reads: 0, alone: new Set() };
      uses.set(reference.to, held);
    }
    // A consumer's store is written at a position no report of the target can name, so
    // it counts as a use that keeps the declaration from this kind.
    if (reference.use !== "write" || reference.consumer !== undefined) {
      held.reads += 1;
      continue;
    }
    for (const name of reference.alone ?? []) {
      held.alone.add(name);
    }
    const at = reference.position;
    const key = positionKey(at);
    if (!held.writes.some((written) => positionKey(written) === key)) {
      held.writes.push({ path: at.path, line: at.line, column: at.column, endLine: at.line });
    }
  }
  return input.run.matrix.union.symbols.flatMap((symbol): WrittenSubject[] => {
    const held = uses.get(symbol.id);
    return held === undefined ||
      held.writes.length === 0 ||
      held.reads > 0 ||
      !writable(input, symbol) ||
      stores.exempt.has(symbol.id)
      ? []
      : [{ symbol, held }];
  });
}

/** Per type parameter, the declarations whose references name it. */
function typeParameterNamers(
  input: EmitterInput,
  symbols: ReadonlyMap<string, InventorySymbol>,
): ReadonlyMap<string, ReadonlySet<string>> {
  const namedBy = new Map<string, Set<string>>();
  for (const reference of input.stores.references) {
    if (symbols.get(reference.to)?.kind === "type-parameter") {
      namedBy.set(reference.to, (namedBy.get(reference.to) ?? new Set()).add(reference.from));
    }
  }
  return namedBy;
}

/** The kinds of member a brand is: a data member of a type or of a class. */
const BRANDS: ReadonlySet<SymbolKind> = new Set(["type-member", "class-member"]);

/**
 * The members nothing references that are brands: each names a type parameter of its
 * declaring type that no other part of the declaration names, other than another such
 * member. They are what make two instantiations of the type distinct types, so deleting
 * them would let one instantiation stand for another.
 */
function brandMembers(
  input: EmitterInput,
  namedBy: ReadonlyMap<string, ReadonlySet<string>>,
): ReadonlySet<string> {
  const union = input.run.matrix.union;
  const unreferenced = new Set(
    union.symbols.flatMap((symbol, at) => {
      const made = union.made[at];
      return (made?.production ?? 0) + (made?.test ?? 0) === 0 ? [symbol.id] : [];
    }),
  );
  const brands = new Set<string>();
  for (const [parameter, from] of namedBy) {
    const owner = union.symbols[union.at(parameter)]?.parent;
    const members = [...from].map((id) => union.symbols[union.at(id)]);
    if (
      members.every(
        (member) =>
          member !== undefined &&
          member.parent === owner &&
          BRANDS.has(member.kind) &&
          unreferenced.has(member.id),
      )
    ) {
      for (const member of members) {
        if (member !== undefined) {
          brands.add(member.id);
        }
      }
    }
  }
  return brands;
}

/** The member kinds an object property can declare, which an `in` expression tests by name. */
const IN_TESTED: ReadonlySet<SymbolKind> = new Set([
  "class-member",
  "method",
  "type-member",
  "interface-method",
]);

/**
 * The members whose name an `in` expression of a production file tests by a literal: a
 * value narrowed that way is read back by the name, which no type links to the member.
 */
function testedByIn(input: EmitterInput, union: Graph): ReadonlySet<string> {
  const names = input.files.inOperands ?? new Set<string>();
  if (names.size === 0) {
    return names;
  }
  return new Set(
    union.symbols.flatMap((symbol, at) => {
      const parent = union.symbols[union.parent[at] ?? OUTSIDE];
      return IN_TESTED.has(symbol.kind) &&
        parent !== undefined &&
        symbol.name.startsWith(`${parent.name}.`) &&
        names.has(symbol.name.slice(parent.name.length + 1))
        ? [symbol.id]
        : [];
    }),
  );
}

/**
 * What only a bundler's retry of an import Node leaves unresolved names (program.38), what a
 * file named by a path exports (references-ts.46), and each declaration one of them reaches, as confidence.20 reads what only tests reach: each is dead
 * only while no loader the analysis does not see loads the file. A declaration it reaches
 * that something else holds live is reported by nothing, so its row lowers nothing.
 */
function possiblyLoaded(input: EmitterInput, union: Graph): ReadonlySet<string> {
  const { addressed, possiblyLoaded: loaded } = input.boundary;
  const seeds = new Set([
    ...(loaded ?? []),
    ...((addressed?.size ?? 0) === 0
      ? []
      : union.symbols
          .filter((symbol) => symbol.exported && addressed?.has(symbol.parent) === true)
          .map((symbol) => symbol.id)),
  ]);
  if (seeds.size === 0) {
    return seeds;
  }
  const reached = new Set<string>();
  const pending = union.symbols.flatMap((symbol, at) => (seeds.has(symbol.id) ? [at] : []));
  for (let at = pending.pop(); at !== undefined; at = pending.pop()) {
    const symbol = union.symbols[at];
    if (symbol === undefined || reached.has(symbol.id)) {
      continue;
    }
    reached.add(symbol.id);
    for (const edge of union.out[at] ?? []) {
      if (!edge.guessed) {
        pending.push(edge.to);
      }
    }
  }
  return reached;
}

/**
 * The evidence rows of confidence.json that lower each declaration to `possible`, by
 * identifier: a member an `in` operand spells, one only a callee outside the analysis
 * fills, what only a load the analysis does not see may reach, and every file of a package
 * a command may run a file of whose path no word writes, or one of whose entries reads back
 * to no source, a file that a line of some text runs, and a declaration on a line where the
 * types must fail.
 */
export function evidenceRows(input: EmitterInput): ReadonlyMap<string, readonly string[]> {
  const union = input.run.matrix.union;
  const rows = new Map<string, string[]>();
  const add = (ids: Iterable<string>, row: string): void => {
    for (const id of ids) {
      rows.set(id, [...(rows.get(id) ?? []), row]);
    }
  };
  add(testedByIn(input, union), "in-operand");
  add(input.boundary.filledOutside ?? [], "decoded-outside");
  add(possiblyLoaded(input, union), "possibly-loaded");
  // A file a command may run unwritten is possible (confidence.35); its declarations keep
  // their class and fall to the file's confidence through their component.
  const unwritten = [...(input.files.unwrittenRuns ?? [])];
  add(
    union.symbols
      .filter(
        ({ kind, position: { path } }) =>
          kind === "file" &&
          unwritten.some((dir) => dir === "." || path === dir || path.startsWith(`${dir}/`)),
      )
      .map((symbol) => symbol.id),
    "unwritten-run-path",
  );
  add(input.files.erased ?? [], "erased-value");
  const expected = input.files.expectedErrors ?? new Set<string>();
  add(
    union.symbols.filter(({ position }) => expected.has(lineKey(position))).map(({ id }) => id),
    "expected-error",
  );
  const unsourced = input.files.unsourced ?? new Set<string>();
  add(
    union.symbols
      .filter(({ kind, position: { path } }) => kind === "file" && unsourced.has(path))
      .map((symbol) => symbol.id),
    "unmapped-entry",
  );
  const written = input.files.writtenRuns ?? new Set<string>();
  add(
    union.symbols
      .filter(({ kind, position: { path } }) => kind === "file" && written.has(path))
      .map((symbol) => symbol.id),
    "written-run",
  );
  return rows;
}
