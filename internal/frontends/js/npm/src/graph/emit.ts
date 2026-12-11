/**
 * The run's graph as contract/grammar/graph.md's records, written beside the report for the
 * host's shadow comparison: one fragment per module file of the union, its declarations as
 * nodes, each reference as edges that pass on the facts the sweep's levels stand for, the
 * roots, records, marks and questions the sweep seeds, a candidate per subject, then the
 * coverage of each file under each configuration that holds it.
 */

import type { RunAnalysis } from "../analysis.ts";
import { isPartKind } from "../suppression/records.ts";
import { edgeWithheldBy } from "../tests/file-class.ts";
import { bytewise } from "../text/compare.ts";
import { namesACaller, OUTSIDE, type Edge, type Graph } from "../liveness/graph.ts";
import { runnerCalls } from "../liveness/sweep.ts";
import { encodeRecord, type RecordValue } from "./frame.ts";

/** The graph's language key for this front end's fragments. */
const LANGUAGE = "ts";

/** One record of the transfer. */
type GraphRecord = { readonly type: string } & Record<string, RecordValue>;

/** The facts an edge or a root names, as graph.md spells them. */
type Fact = "reached" | "test" | "escaped" | "whole" | "passed" | "used" | "held";

/** One reading the plan expects: a module file under one configuration. */
export interface Expectation {
  readonly Subject: string;
  readonly Configuration: string;
  readonly Consumer: boolean;
}

/** What the emitter reads beside the analysis: each file's text, below the target root. */
export interface Sources {
  readonly readFile: (path: string) => string;
}

/** The transfer: one record per line, each the payload a frame would carry, and the plan. */
export interface Transfer {
  readonly lines: readonly string[];
  readonly expected: readonly Expectation[];
}

const decoder = new TextDecoder();

/** Byte offsets of each line start of a text, and of each (line, UTF-16 column) within it. */
class Offsets {
  readonly #lines: readonly string[];
  readonly #starts: readonly number[];

  constructor(text: string) {
    this.#lines = text.split("\n");
    const starts: number[] = [];
    let at = 0;
    for (const line of this.#lines) {
      starts.push(at);
      at += Buffer.byteLength(line, "utf8") + 1;
    }
    this.#starts = starts;
  }

  /** The byte offset of a line from 1 and a UTF-16 column from 1, clamped to the line. */
  at(line: number, column: number): number {
    const text = this.#lines[line - 1] ?? "";
    return (
      (this.#starts[line - 1] ?? 0) + Buffer.byteLength(text.slice(0, Math.max(0, column - 1)))
    );
  }

  /** The byte offset just past a line's last character. */
  end(line: number): number {
    return (this.#starts[line - 1] ?? 0) + Buffer.byteLength(this.#lines[line - 1] ?? "", "utf8");
  }
}

/** One fragment's string table. */
class Names {
  readonly table: string[] = [];
  readonly #at = new Map<string, number>();

  of(text: string): number {
    const known = this.#at.get(text);
    if (known !== undefined) {
      return known;
    }
    this.table.push(text);
    this.#at.set(text, this.table.length - 1);
    return this.table.length - 1;
  }
}

/** One fragment's records before they are sent. */
interface Fragment {
  readonly path: string;
  reading: string;
  readonly configurations: string[];
  readonly names: Names;
  /** Union positions in local id order. */
  readonly places: number[];
  readonly local: Map<number, number>;
  readonly edges: Map<string, GraphRecord>;
  readonly roots: Map<string, GraphRecord>;
  readonly marks: GraphRecord[];
  readonly held: Set<number>;
}

/** One edge's propagation: the facts it waits on and the facts it gives. */
interface Firing {
  readonly when: readonly Fact[];
  readonly gives: readonly Fact[];
}

/**
 * The firings of one reference by what it reads (references-ts.3 to .5): every reference
 * passes on production and test reach and the hold of a question; a whole read also gives
 * `whole`, which reaches what the target exports; a re-export that passes a namespace on
 * gives `passed` where its source passes on (`escaped` or `passed`) and `whole` where its
 * source is used by code the analysis does not see.
 */
function firingsOf(reads: Edge["reads"]): readonly Firing[] {
  const held: Firing = { when: ["held"], gives: ["held"] };
  if (reads === "whole") {
    return [
      { when: ["reached"], gives: ["reached", "whole"] },
      { when: ["test"], gives: ["test", "whole"] },
      held,
    ];
  }
  const plain: readonly Firing[] = [
    { when: ["reached"], gives: ["reached"] },
    { when: ["test"], gives: ["test"] },
    held,
  ];
  if (reads === "none") {
    return plain;
  }
  return [
    ...plain,
    { when: ["escaped"], gives: ["reached", "passed"] },
    { when: ["passed"], gives: ["reached", "passed"] },
    { when: ["used"], gives: ["reached", "whole"] },
  ];
}

/**
 * The firings of a test file's reference: what test code reaches holds `test`, never a
 * production fact, as the production sweep follows no test reference; a whole read keeps
 * `whole`, so the exports a test reads whole hold `test` too, and a re-export's `passed`
 * becomes `whole`, since `passed` hands its exports `reached`.
 */
function testFirings(reads: Edge["reads"]): readonly Firing[] {
  const as = (fact: Fact): Fact =>
    fact === "reached" ? "test" : fact === "passed" ? "whole" : fact;
  return firingsOf(reads).map((firing) => ({
    when: firing.when,
    gives: [...new Set(firing.gives.map(as))],
  }));
}

/** The firings of a whole read's step from a container to each declaration it exports. */
const EXPORT_FIRINGS: readonly Firing[] = [
  { when: ["whole", "reached"], gives: ["whole", "reached"] },
  { when: ["whole", "test"], gives: ["whole", "test"] },
  { when: ["passed"], gives: ["passed", "reached"] },
];

/** The use graph.md names for a reference's use. */
function useOf(use: string): string {
  switch (use) {
    case "write":
      return "write";
    case "evaluation":
      return "other";
    default:
      return "read";
  }
}

/** The code a dead subject of one shape is reported under, before the sweep's own rules. */
function deadCodeOf(graph: Graph, at: number): string {
  const symbol = graph.symbols[at];
  switch (symbol?.kind) {
    case "interface":
      return "DS1201";
    case "interface-method":
      return "DS1202";
    case "type-parameter":
      return "DS1006";
    case "enum-member":
      return "DS1005";
    case "method":
    case "class-member":
    case "type-member":
      return "DS1003";
    default:
      return symbol?.exported === true ? "DS1001" : "DS1002";
  }
}

/**
 * The roots a test runner holds in a run that counts test references (`sweep.ts`
 * `reachedWithTheTests`): each test file that is no test-support file, and every export of
 * one the runner calls.
 */
function runnerRoots(graph: Graph): readonly { readonly at: number; readonly kind: string }[] {
  return graph.symbols.flatMap((symbol, at) => {
    const exported = symbol.exported && graph.symbols[graph.parent[at] ?? OUTSIDE]?.kind === "file";
    return graph.test[at] === true &&
      graph.support[at] !== true &&
      (symbol.kind === "file" || (exported && runnerCalls(symbol)))
      ? [{ at, kind: "test-runner" }]
      : [];
  });
}

function sortKeyed<T>(records: Map<string, T>): T[] {
  return [...records.entries()].sort(([a], [b]) => bytewise(a, b)).map(([, record]) => record);
}

/**
 * The run's graph transfer. `sources` reads each module file's text, which the spans'
 * byte offsets are taken from.
 */
export function graphTransfer(analysis: RunAnalysis, sources: Sources): Transfer {
  const { matrix, policy } = analysis.swept;
  const graph = matrix.union;
  const fragments = new Map<string, Fragment>();
  const fileOf = (at: number): Fragment | undefined =>
    fragments.get(graph.symbols[at]?.position.path ?? "");

  for (const [at, symbol] of graph.symbols.entries()) {
    const path = symbol.position.path;
    let fragment = fragments.get(path);
    if (fragment === undefined) {
      fragment = {
        path,
        reading: "",
        configurations: [],
        names: new Names(),
        places: [],
        local: new Map(),
        edges: new Map(),
        roots: new Map(),
        marks: [],
        held: new Set(),
      };
      fragments.set(path, fragment);
    }
    fragment.places.push(at);
    for (const configuration of matrix.heldIn[at] ?? []) {
      if (!fragment.configurations.includes(configuration)) {
        fragment.configurations.push(configuration);
      }
    }
  }
  const offsets = new Map<string, Offsets>();
  const spanOf = (at: number): { start: number; end: number } => {
    const symbol = graph.symbols[at];
    if (symbol === undefined) {
      return { start: 0, end: 0 };
    }
    const path = symbol.position.path;
    let table = offsets.get(path);
    if (table === undefined) {
      table = new Offsets(sources.readFile(path));
      offsets.set(path, table);
    }
    const start = table.at(symbol.position.line, symbol.position.column);
    return { start, end: Math.max(start, table.end(symbol.endLine)) };
  };
  const spans = new Map<number, { start: number; end: number }>();
  for (const fragment of fragments.values()) {
    fragment.configurations.sort(bytewise);
    fragment.reading = fragment.configurations.join(",");
    for (const at of fragment.places) {
      spans.set(at, spanOf(at));
    }
    fragment.places.sort((a, b) => {
      const x = spans.get(a) ?? { start: 0, end: 0 };
      const y = spans.get(b) ?? { start: 0, end: 0 };
      return (
        x.start - y.start ||
        x.end - y.end ||
        bytewise(graph.symbols[a]?.kind ?? "", graph.symbols[b]?.kind ?? "") ||
        bytewise(graph.symbols[a]?.ref ?? "", graph.symbols[b]?.ref ?? "")
      );
    });
    fragment.places.forEach((at, id) => fragment.local.set(at, id));
  }

  const endpoint = (from: Fragment, at: number): RecordValue => {
    const to = fileOf(at);
    const local = from === to ? from.local.get(at) : undefined;
    if (local !== undefined) {
      return { node: local };
    }
    const names = from.names;
    return {
      remote: {
        language: names.of(LANGUAGE),
        package: names.of(to?.path ?? ""),
        reading: names.of(to?.reading ?? ""),
        ref: names.of(graph.symbols[at]?.ref ?? ""),
      },
    };
  };
  const addEdge = (
    fromAt: number,
    toAt: number,
    kind: "runtime" | "requires",
    use: string | undefined,
    firing: Firing,
    test: boolean,
    reason: string,
    site?: { path: string; line: number; column: number },
  ): void => {
    const from = fileOf(fromAt);
    const source = from?.local.get(fromAt);
    if (from === undefined || source === undefined) {
      return;
    }
    const names = from.names;
    const record: GraphRecord = {
      type: "edge",
      from: { node: source },
      to: endpoint(from, toAt),
      kind,
      ...(use === undefined ? {} : { use }),
      tier: "caller",
      when: [...firing.when],
      gives: [...firing.gives],
      reason: names.of(reason),
      test,
      ...(site === undefined
        ? {}
        : { site: { path: names.of(site.path), line: site.line, column: site.column } }),
    };
    from.edges.set(JSON.stringify(record), record);
  };
  const addRoot = (
    at: number,
    tier: "caller" | "exemption" | "mark",
    gives: readonly Fact[],
    reason: string,
  ): void => {
    const fragment = fileOf(at);
    const node = fragment?.local.get(at);
    if (fragment === undefined || node === undefined) {
      return;
    }
    const record: GraphRecord = {
      type: "root",
      node,
      tier,
      caller: gives.length === 0 ? "hypothetical" : "observed",
      ...(gives.length === 0 ? {} : { gives: [...gives] }),
      reason: fragment.names.of(reason),
    };
    fragment.roots.set(JSON.stringify(record), record);
  };

  // A guessed reference is held by the question its own answer left, not followed.
  graph.out.forEach((edges, from) => {
    for (const edge of edges) {
      if (edge.guessed) {
        continue;
      }
      const reference = graph.references[edge.reference];
      for (const firing of edge.test ? testFirings(edge.reads) : firingsOf(edge.reads)) {
        addEdge(
          from,
          edge.to,
          "runtime",
          useOf(reference?.use ?? "read"),
          firing,
          edge.test,
          "reference",
          reference?.position,
        );
      }
    }
  });
  graph.exportsOf.forEach((exports, from) => {
    for (const to of exports) {
      for (const firing of EXPORT_FIRINGS) {
        addEdge(from, to, "requires", undefined, firing, false, "exports");
      }
    }
  });
  for (const rooted of graph.rooted) {
    addRoot(
      rooted.at,
      "caller",
      namesACaller(rooted.kind) ? ["reached", "used", "escaped"] : [],
      rooted.kind,
    );
  }
  for (const rooted of [...graph.testRooted, ...runnerRoots(graph)]) {
    addRoot(rooted.at, "caller", ["test"], rooted.kind);
  }
  for (const edge of graph.consumed) {
    if (edge.guessed) {
      continue;
    }
    const test = edgeWithheldBy(policy.mode, edge);
    const gives: Fact[] = test ? ["test"] : ["reached", "used"];
    if (!test && edge.reads === "whole") {
      gives.push("whole");
    } else if (!test && edge.reads === "passes") {
      gives.push("passed");
    }
    addRoot(edge.to, "caller", gives, "consumer");
  }
  const files = new Map(
    graph.symbols.flatMap((symbol, at) =>
      symbol.kind === "file" ? [[symbol.position.path, at] as const] : [],
    ),
  );
  const unanswered = new Set(policy.unanswered);
  for (const record of policy.exempt) {
    const at = graph.at(record.id);
    if (at === OUTSIDE) {
      continue;
    }
    if (record.unanswered === true) {
      unanswered.add(record.id);
    } else if (record.whileLive === undefined) {
      addRoot(at, "exemption", ["reached", "used"], record.class);
    } else {
      const file = files.get(record.whileLive);
      if (file !== undefined) {
        // The record holds once its component file is live: an edge from the file.
        for (const fact of ["reached", "test"] as const) {
          const from = fileOf(file);
          const source = from?.local.get(file);
          if (from === undefined || source === undefined) {
            continue;
          }
          const edgeRecord: GraphRecord = {
            type: "edge",
            from: { node: source },
            to: endpoint(from, at),
            kind: "runtime",
            use: "other",
            tier: "exemption",
            when: [fact],
            gives: [fact, "used"],
            reason: from.names.of(record.class),
            test: false,
          };
          from.edges.set(JSON.stringify(edgeRecord), edgeRecord);
        }
      }
    }
  }
  for (const id of unanswered) {
    const at = graph.at(id);
    if (at !== OUTSIDE) {
      fileOf(at)?.held.add(at);
    }
  }
  for (const reference of graph.references) {
    if (reference.guessed === true) {
      for (const id of [reference.from, reference.to]) {
        const at = graph.at(id);
        if (at !== OUTSIDE) {
          fileOf(at)?.held.add(at);
        }
      }
    }
  }
  for (const record of analysis.suppressions.records) {
    if (isPartKind(record.code) || record.bound === "") {
      continue;
    }
    const at = graph.at(record.bound);
    const fragment = fileOf(at);
    const node = fragment?.local.get(at);
    if (fragment === undefined || node === undefined) {
      continue;
    }
    const names = fragment.names;
    const mark: GraphRecord = {
      type: "mark",
      codes: [names.of(record.code)],
      nodes: [node],
      record: {
        path: names.of(record.site.path),
        line: record.site.line,
        column: record.site.column,
      },
      text: names.of(record.symbol),
      mechanism: names.of(record.mechanism),
      reason: names.of(record.reason),
      exact: true,
    };
    if (!fragment.marks.some((one) => JSON.stringify(one) === JSON.stringify(mark))) {
      fragment.marks.push(mark);
    }
  }

  const lines: string[] = [];
  const send = (record: GraphRecord): void => {
    lines.push(decoder.decode(encodeRecord(record)));
  };
  const coverage: RecordValue[] = [];
  const expected: Expectation[] = [];
  const ordered = [...fragments.values()].sort((a, b) => bytewise(a.path, b.path));
  for (const fragment of ordered) {
    sendFragment(graph, fragment, spans, send);
    for (const configuration of fragment.configurations) {
      coverage.push({ subject: fragment.path, configuration, state: "loaded" });
      expected.push({ Subject: fragment.path, Configuration: configuration, Consumer: false });
    }
  }
  send({ type: "coverage", index: 0, total: 1, entries: coverage });
  send({ type: "end" });
  return { lines, expected };
}

/** Sends one fragment's records in graph.md's order. */
function sendFragment(
  graph: Graph,
  fragment: Fragment,
  spans: ReadonlyMap<number, { start: number; end: number }>,
  send: (record: GraphRecord) => void,
): void {
  const names = fragment.names;
  const nodes: GraphRecord[] = fragment.places.map((at, id) => {
    const symbol = graph.symbols[at];
    const span = spans.get(at) ?? { start: 0, end: 0 };
    const owner = fragment.local.get(graph.parent[at] ?? OUTSIDE);
    return {
      type: "node",
      id,
      ref: names.of(symbol?.ref ?? ""),
      kind: names.of(symbol?.kind ?? ""),
      spans: [
        {
          path: names.of(fragment.path),
          start: span.start,
          end: span.end,
          line: symbol?.position.line ?? 1,
          end_line: Math.max(symbol?.endLine ?? 1, symbol?.position.line ?? 1),
          column: symbol?.position.column ?? 1,
        },
      ],
      ...(owner === undefined ? {} : { owner }),
      reportable: graph.subject[at] === true && graph.ambient[at] !== true,
      generated: false,
      test: graph.test[at] === true || graph.support[at] === true,
    };
  });
  const candidates: GraphRecord[] = [];
  for (const at of fragment.places) {
    const symbol = graph.symbols[at];
    if (symbol === undefined || graph.subject[at] !== true || graph.ambient[at] === true) {
      continue;
    }
    const node = fragment.local.get(at) ?? 0;
    const site = {
      path: names.of(fragment.path),
      line: symbol.position.line,
      column: symbol.position.column,
    };
    const codes: [string, RecordValue][] = [[deadCodeOf(graph, at), [{ op: "dead" }]]];
    if (graph.test[at] !== true && graph.support[at] !== true) {
      codes.push(["DS1102", [{ op: "test-only" }]]);
    }
    codes.sort(([a], [b]) => bytewise(a, b));
    for (const [code, condition] of codes) {
      candidates.push({
        type: "candidate",
        id: candidates.length,
        subject: { node },
        code: names.of(code),
        site,
        condition,
      });
    }
  }
  const held = [...fragment.held].flatMap((at) => {
    const node = fragment.local.get(at);
    return node === undefined ? [] : [node];
  });
  held.sort((a, b) => a - b);
  const questions: GraphRecord[] = [];
  const first = held[0];
  const firstAt = first === undefined ? undefined : fragment.places[first];
  const firstSymbol = firstAt === undefined ? undefined : graph.symbols[firstAt];
  if (firstSymbol !== undefined) {
    questions.push({
      type: "question",
      scope: "nodes",
      nodes: held,
      site: {
        path: names.of(fragment.path),
        line: firstSymbol.position.line,
        column: firstSymbol.position.column,
      },
      reason: names.of("unanswered"),
    });
  }
  const edges = sortKeyed(fragment.edges);
  const roots = sortKeyed(fragment.roots);
  send({
    type: "fragment",
    key: { language: LANGUAGE, package: fragment.path, reading: fragment.reading },
    configurations: [...fragment.configurations],
    inputs: {
      front_end: "deadset-ts",
      conventions: "",
      rows: [],
      files: [],
      settings: [],
      dependencies: [],
      lookups: [],
      reusable: false,
    },
  });
  send({ type: "names", first: 0, strings: [...names.table] });
  for (const record of [
    ...nodes,
    ...edges,
    ...roots,
    ...candidates,
    ...questions,
    ...fragment.marks,
  ]) {
    send(record);
  }
  send({
    type: "complete",
    counts: {
      names: 1,
      inputs_parts: 0,
      nodes: nodes.length,
      edges: edges.length,
      roots: roots.length,
      candidates: candidates.length,
      questions: questions.length,
      unread: 0,
      marks: fragment.marks.length,
      notes: 0,
    },
  });
}
