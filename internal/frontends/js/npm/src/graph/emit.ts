/**
 * The run's graph as contract/grammar/graph.md's records, which the worker sends the host:
 * one fragment per module file of the union, its declarations as nodes, each reference as
 * edges that pass on the facts it carries, the roots, exemption records, marks and
 * questions that hold declarations, a candidate per subject, then the coverage of each
 * file under each configuration that holds it.
 */

import type { RunAnalysis } from "../analysis.ts";
import { CODE } from "../contract/contract.generated.ts";
import { declarationKey as dependencyKey } from "../dependencies.ts";
import { isSignature, marker, narrowingShapes, unreachable } from "../findings/codes.ts";
import type { EmitterInput } from "../findings/emitter.ts";
import { partMessage, reportedParts } from "../findings/intra-function.ts";
import { neverBuilt } from "../findings/non-code-artifacts.ts";
import { evidenceRows, subjectsOf, writeShaped } from "../findings/subjects.ts";
import { positionKey, type Position } from "../position.ts";
import { renderRef } from "../ref.ts";
import { entersByExports, PUBLISHING, runnerCalls, type RootKind } from "../roots/root-set.ts";
import { insideSkipped } from "../type-errors.ts";
import { isPartKind, type SuppressionRecord } from "../suppression/records.ts";
import { edgeWithheldBy } from "../tests/file-class.ts";
import { bytewise } from "../text/compare.ts";
import { namesACaller, OUTSIDE, type Edge, type Graph } from "./union.ts";
import { encodeRecord, type RecordValue } from "./frame.ts";
import { reportRecords, type StatedTarget } from "./report.ts";
import {
  declarationSpelling,
  dependencySpelling,
  encodeSpelling,
  importSpelling,
  neverBuiltSpelling,
  writeOnlySpelling,
  type Spelled,
} from "./spell.ts";

/** The graph's language key for this front end's fragments. */
const LANGUAGE = "ts";

/** One record of the transfer. */
type GraphRecord = { readonly type: string } & Record<string, RecordValue>;

/** The facts an edge or a root names, as graph.md spells them. */
type Fact =
  | "reached"
  | "test"
  | "evaluated"
  | "escaped"
  | "whole"
  | "test-whole"
  | "passed"
  | "used"
  | "held";

/** What the emitter reads beside the analysis: each file's text, below the target root. */
interface Sources {
  readonly readFile: (path: string) => string;
}

/** The transfer: the payload of each frame, in order. */
interface Transfer {
  readonly payloads: readonly Uint8Array[];
}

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
  /** A generated file, whose findings the report gives no fixability. */
  readonly generated: boolean;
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
  /** The configurations a load by a computed path in this file is compiled under. */
  readonly computed: Set<string>;
  /** The data members the open retention holds back, by union position. */
  readonly opened: Set<number>;
  readonly partMarks: PartMark[];
}

/**
 * Where a node sits and what it is: a declaration of the union, or a node the union holds
 * no declaration for, an import binding, a file no project builds or a dependency.
 */
interface Placed {
  /** The fragment it is sent in, by its package. */
  readonly fragment: string;
  readonly ref: string;
  readonly kind: string;
  readonly path: string;
  readonly line: number;
  readonly column: number;
  readonly endLine: number;
}

/** A position in a file, a site's or a part's. */
interface At {
  readonly path: string;
  readonly line: number;
  readonly column: number;
  readonly endLine?: number;
}

/** One candidate beside a declaration's dead-code ones, before its strings are named. */
interface Spec {
  readonly code: string;
  readonly condition: RecordValue;
  readonly details?: readonly (readonly [string, string])[];
  readonly site: At;
  /** The part the candidate is about, where it is about one. */
  readonly part?: At;
  /** How its finding reads. */
  readonly finding: Spelled;
}

/** A suppression record of a part code, which binds the candidates it names. */
interface PartMark {
  readonly at: number;
  readonly record: SuppressionRecord;
  /** The refs whose candidates a directive naming a file or a dependency binds; one on a declaration binds every part of its code. */
  readonly refs?: ReadonlySet<string>;
}

/** The package of the fragment holding the nodes of no module file: the target root, which no module file is. */
const ARTIFACTS = ".";

/** Every use but a write, any of which reads a variable or a member. */
const READ_USES = ["call", "read", "type", "assert", "discard-result", "other"];

/** One edge's propagation: the facts it waits on and the facts it gives. */
interface Firing {
  readonly when: readonly Fact[];
  readonly gives: readonly Fact[];
}

/**
 * The firings of one reference by what it reads (references-ts.3 to .5): every reference
 * passes on production and test reach and the hold of a question; a whole read also gives
 * `whole`, or `test-whole` from test code, which reaches what the target exports; a re-export that passes a namespace on
 * gives `passed` where its source passes on (`escaped` or `passed`) and `whole` where its
 * source is used by code the analysis does not see.
 */
function firingsOf(reads: Edge["reads"]): readonly Firing[] {
  const held: Firing = { when: ["held"], gives: ["held"] };
  if (reads === "whole") {
    return [
      { when: ["reached"], gives: ["reached", "whole"] },
      { when: ["test"], gives: ["test", "test-whole"] },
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
 * production fact, as the production sweep follows no test reference; a whole read and a
 * re-export's `passed` become `test-whole`, which hands the exports `test` alone.
 */
function testFirings(reads: Edge["reads"]): readonly Firing[] {
  const as = (fact: Fact): Fact =>
    fact === "reached" ? "test" : fact === "whole" || fact === "passed" ? "test-whole" : fact;
  return firingsOf(reads).map((firing) => ({
    when: firing.when,
    gives: [...new Set(firing.gives.map(as))],
  }));
}

/** The firings of a whole read's step from a container to each declaration it exports. */
const EXPORT_FIRINGS: readonly Firing[] = [
  { when: ["whole"], gives: ["whole", "reached"] },
  { when: ["test-whole"], gives: ["test-whole", "test"] },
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

/** The kinds of declaration that are members of a class, an interface, a type or an enum. */
const MEMBER_KINDS: ReadonlySet<string> = new Set([
  "method",
  "class-member",
  "type-member",
  "enum-member",
  "interface-method",
]);

/**
 * The kinds the production sweep judges by their own rule, which a test reference does not
 * hold: a production interface and type parameter only tests name are reported as unused.
 */
const KIND_JUDGED: ReadonlySet<string> = new Set(["interface", "type-parameter"]);

/** Whether a production declaration is of a kind {@link KIND_JUDGED} names. */
function kindJudged(graph: Graph, at: number): boolean {
  return (
    graph.test[at] !== true &&
    graph.support[at] !== true &&
    KIND_JUDGED.has(graph.symbols[at]?.kind ?? "")
  );
}

/** What selects a dead subject's code beside its liveness. */
interface Shapes {
  readonly deprecated: ReadonlySet<string>;
  readonly brands: ReadonlySet<string>;
  readonly marker: (id: string) => boolean;
  /** Whether a top-level export sits in a file nothing outside the target can import. */
  readonly unreachable: (at: number) => boolean;
}

/**
 * The code a dead subject of one shape is reported under, as `findings/codes.ts` selects
 * it, or none: a name any reference spells keeps an interface method, a type parameter
 * or an enum member out of its own kind, a type parameter of no signature and a brand
 * member are never reported, and a declaration no production reference names that
 * carries the deprecation marker is deprecated.
 */
function deadCodeOf(graph: Graph, at: number, shapes: Shapes): string {
  const symbol = graph.symbols[at];
  if (symbol === undefined) {
    return "";
  }
  // A member of test code falls with its container, whose finding stands for it.
  if ((graph.test[at] === true || graph.support[at] === true) && MEMBER_KINDS.has(symbol.kind)) {
    return "";
  }
  const made = graph.made[at];
  const referenced = (made?.production ?? 0) + (made?.test ?? 0) > 0;
  const deprecated = (made?.production ?? 0) === 0 && shapes.deprecated.has(symbol.id);
  switch (symbol.kind) {
    case "interface":
      return "DS1201";
    case "interface-method":
      return referenced || shapes.marker(symbol.id) ? "" : "DS1202";
    case "type-parameter":
      return referenced || !isSignature(graph.symbols[graph.parent[at] ?? OUTSIDE]?.kind)
        ? ""
        : "DS1006";
    case "enum-member":
      return referenced ? "DS1003" : "DS1005";
    case "method":
    case "class-member":
    case "type-member":
      return shapes.brands.has(symbol.id) ? "" : deprecated ? "DS1104" : "DS1003";
    default: {
      // Only a test reference or the deprecation marker keeps an unreachable export's own code.
      const yields = ((made?.test ?? 0) > 0 && (made?.production ?? 0) === 0) || deprecated;
      if (deprecated) {
        return "DS1104";
      }
      return !symbol.exported ? "DS1002" : shapes.unreachable(at) && !yields ? "DS1101" : "DS1001";
    }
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

/**
 * Each declaration file's extension, with the extension of the source module it types when
 * it is written beside one: the compiler resolves an import of `x.mjs` to `x.d.mts` where
 * both exist, while the runtime loads `x.mjs` (references-ts.45).
 */
const SIDECARS: readonly (readonly [declaration: string, source: string])[] = [
  [".d.mts", ".mjs"],
  [".d.cts", ".cjs"],
  [".d.ts", ".js"],
];

/** Each source module a declaration file written beside it types (references-ts.45). */
function typedModules(union: Graph): ReadonlySet<string> {
  const files = new Set(
    union.symbols.filter((symbol) => symbol.kind === "file").map((symbol) => symbol.position.path),
  );
  const typed = new Set<string>();
  for (const path of files) {
    for (const [declaration, source] of SIDECARS) {
      const module = `${path.slice(0, path.length - declaration.length)}${source}`;
      if (path.endsWith(declaration) && files.has(module)) {
        typed.add(module);
      }
    }
  }
  return typed;
}

/** The nodes {@link artifactNodes} adds, and what holds them. */
interface Artifacts {
  /** The nodes a directive binds by its position's key: the import bindings. */
  readonly byKey: ReadonlyMap<string, number>;
  /** The nodes an entry or a row binds by its ref and path. */
  readonly byRef: ReadonlyMap<string, number>;
  /** The nodes the front end holds live, each with its reason. */
  readonly rooted: readonly number[];
  readonly reasons: ReadonlyMap<number, string>;
  /** The declarations or files each a dependency's use is held by, which require it. */
  readonly required: readonly (readonly [number, number])[];
}

/**
 * Adds the nodes the union holds no declaration for, each with its candidate: each import
 * binding, live where its file reads it, and in the fragment of the target root each source
 * file no project of a complete matrix builds and each declared dependency. A dependency a
 * command runs, or one needed where no declaration of the run holds the need, is held
 * live; the declarations and files holding its every other use require it.
 */
function artifactNodes(
  input: EmitterInput,
  graph: Graph,
  fragments: ReadonlyMap<string, Fragment>,
  open: (path: string) => Fragment,
  add: (one: Placed, caps?: readonly string[]) => number,
  spec: (at: number, one: Spec) => void,
): Artifacts {
  const byKey = new Map<string, number>();
  const byRef = new Map<string, number>();
  const rooted: number[] = [];
  const reasons = new Map<number, string>();
  const required: [number, number][] = [];
  const dead: RecordValue = [{ op: "dead" }];
  const generated =
    input.config.analysis.generated_files === "include" ? undefined : input.files.generated;
  for (const binding of input.intraFunction.imports) {
    const { path, line, column, endLine } = binding.position;
    if (!fragments.has(path) || generated?.has(path) === true) {
      continue;
    }
    const at = add({
      fragment: path,
      ref: binding.ref,
      kind: "import",
      path,
      line,
      column,
      endLine,
    });
    byKey.set(positionKey(binding.position), at);
    byRef.set(`${binding.ref}\u0000${path}`, at);
    if (binding.used) {
      rooted.push(at);
      reasons.set(at, "import-read");
    }
    spec(at, {
      code: CODE.unusedImport,
      condition: dead,
      site: { path, line, column },
      finding: importSpelling(binding.name, Math.max(endLine, line)),
    });
  }
  const configuration = [...input.run.matrix.configurations].sort(bytewise)[0];
  const files = neverBuilt(input);
  const { declared, ran, needed, mentioned, heldBy, unbuilt } = input.dependencies;
  if (configuration === undefined || (files.length === 0 && declared.length === 0)) {
    return { byKey, byRef, rooted, reasons, required };
  }
  const artifacts = open(ARTIFACTS);
  artifacts.configurations.push(configuration);
  const unwritten = [...(input.files.unwrittenRuns ?? [])];
  for (const file of files) {
    const below = unwritten.some(
      (dir) => dir === "." || file.path === dir || file.path.startsWith(`${dir}/`),
    );
    const at = add(
      {
        fragment: ARTIFACTS,
        ref: file.ref,
        kind: "file",
        path: file.path,
        line: 1,
        column: 1,
        endLine: file.endLine,
      },
      below ? ["unwritten-run-path"] : [],
    );
    byRef.set(`${file.ref}\u0000${file.path}`, at);
    spec(at, {
      code: CODE.fileNeverBuilt,
      condition: dead,
      site: { path: file.path, line: 1, column: 1 },
      finding: neverBuiltSpelling(file.path, file.endLine, input.run.matrix.configurations),
    });
  }
  const published = subjectsOf(input).published;
  for (const dependency of declared) {
    const key = dependencyKey(dependency);
    const holders = heldBy.get(key);
    const ref = renderRef(dependency.manifest, {
      of: "dependency",
      name: dependency.name,
      section: dependency.section,
    });
    const { path, line, column, endLine } = dependency.position;
    const caps = [
      ...(unbuilt.has(path) ? ["configurations-not-built"] : []),
      ...(mentioned.has(key) ? ["named-dependency"] : []),
      ...(holders?.some((id) => published.has(id)) === true ? ["published-holder"] : []),
    ];
    const at = add(
      { fragment: ARTIFACTS, ref, kind: "dependency", path, line, column, endLine },
      caps,
    );
    byRef.set(`${ref}\u0000${path}`, at);
    spec(at, {
      code: CODE.unusedDependency,
      condition: dead,
      site: { path, line, column },
      finding: dependencySpelling(dependency.name, dependency.section, Math.max(endLine, line)),
    });
    const from = (holders ?? []).map((id) => graph.at(id));
    if (ran.has(key) || (needed.has(key) && (holders === undefined || from.includes(OUTSIDE)))) {
      rooted.push(at);
      reasons.set(at, ran.has(key) ? "command-run" : "dependency-needed");
      continue;
    }
    for (const holder of from) {
      required.push([holder, at]);
    }
  }
  return { byKey, byRef, rooted, reasons, required };
}

/**
 * Adds the candidates a declaration has beside its dead-code ones: a file's never-imported
 * one, each part the inside-functions family reports, the write-only kind's for each
 * declaration of its shape, and the narrowing kinds' for each export of theirs.
 */
function otherCandidates(
  input: EmitterInput,
  graph: Graph,
  spec: (at: number, one: Spec) => void,
): void {
  const siteOf = (at: number): At | undefined => graph.symbols[at]?.position;
  for (const [at, symbol] of graph.symbols.entries()) {
    const finding =
      symbol.kind === "file"
        ? declarationSpelling(input, graph, at, CODE.fileNeverImported)
        : undefined;
    if (finding !== undefined) {
      spec(at, {
        code: CODE.fileNeverImported,
        condition: [{ op: "dead" }],
        site: { path: symbol.position.path, line: 1, column: 1 },
        finding,
      });
    }
  }
  for (const reported of reportedParts(input)) {
    const at = graph.at(reported.declaration.id);
    const { part } = reported;
    const result = part.kind === "result";
    spec(at, {
      code: reported.code,
      condition: result
        ? [{ op: "results-discarded" }, { op: "callers-complete" }]
        : [{ op: "always" }],
      details: [
        ["ref", reported.ref],
        ["name", part.kind === "statement" ? reported.declaration.name : part.name],
        ...(reported.confidence === undefined ? [] : [["class", reported.confidence] as const]),
        ...(result ? [["signature-free", "true"] as const] : []),
      ],
      site: part.position,
      part: part.position,
      finding: {
        kind: part.kind,
        name: part.kind === "statement" ? reported.declaration.name : part.name,
        endLine: Math.max(part.position.endLine, part.position.line),
        message: partMessage(reported),
        ...(part.kind === "store" ? { details: { writePositions: [part.position] } } : {}),
      },
    });
  }
  for (const written of writeShaped(input)) {
    const at = graph.at(written.symbol.id);
    const site = siteOf(at);
    if (site !== undefined) {
      spec(at, {
        code: CODE.writeOnlySymbol,
        condition: [
          { op: "no-use", uses: READ_USES },
          { op: "has-use", uses: ["write"] },
        ],
        site,
        finding: writeOnlySpelling(input, written),
      });
    }
  }
  for (const [id, codes] of narrowingShapes(input)) {
    const at = graph.at(id);
    const site = siteOf(at);
    for (const code of site === undefined ? [] : codes) {
      const finding = declarationSpelling(input, graph, at, code);
      if (finding === undefined) {
        continue;
      }
      spec(at, {
        finding,
        code,
        condition: [
          code === CODE.unnecessaryExport
            ? { op: "no-outside-use", module: true }
            : { op: "no-outside-use" },
        ],
        site: site ?? { path: "", line: 1, column: 1 },
      });
    }
  }
}

/**
 * The npm package a ref's module belongs to, as its ref spells it: a scoped name's two
 * segments, another name's one, or a single dot. A package is the scope of the narrowing
 * kind that reads beyond one file (DS1501).
 */
function moduleOf(ref: string | undefined): string {
  const segments =
    (ref ?? "")
      .replace(/^ts:\/\//u, "")
      .split("#")[0]
      ?.split("/") ?? [];
  const first = segments[0] ?? "";
  return first.startsWith("@") ? `${first}/${segments[1] ?? ""}` : first;
}

/**
 * Whether a root kind holds its declaration without code the analysis does not see naming
 * it: one that runs its file, and the reach of an entry file's exported types, which the
 * code loading the entry may name only through that export.
 */
function runOnly(kind: RootKind): boolean {
  return !entersByExports(kind) && !PUBLISHING.has(kind) && kind !== "test-reach";
}

function sortKeyed<T>(records: Map<string, T>): T[] {
  return [...records.entries()].sort(([a], [b]) => bytewise(a, b)).map(([, record]) => record);
}

/**
 * The run's graph transfer. `sources` reads each module file's text, which the spans'
 * byte offsets are taken from; `target` is what the report names the target by.
 */
export function graphTransfer(
  analysis: RunAnalysis,
  sources: Sources,
  target: StatedTarget,
): Transfer {
  const input = analysis.input;
  const { matrix, mode } = input.run;
  const graph = matrix.union;
  const extras: Placed[] = [];
  const extraCaps = new Map<number, string[]>();
  const placed = (at: number): Placed | undefined => {
    const symbol = graph.symbols[at];
    if (symbol === undefined) {
      return extras[at - graph.symbols.length];
    }
    const { path, line, column } = symbol.position;
    return {
      fragment: path,
      ref: symbol.ref,
      kind: symbol.kind,
      path,
      line,
      column,
      endLine: symbol.endLine,
    };
  };
  const addExtra = (one: Placed, caps: readonly string[] = []): number => {
    extras.push(one);
    const at = graph.symbols.length + extras.length - 1;
    if (caps.length > 0) {
      extraCaps.set(at, [...caps]);
    }
    return at;
  };
  const more = new Map<number, Spec[]>();
  // What a type error skipped is never reported (program.30), nor a top-level binding of a
  // component file, which the file's markup may read (program.20).
  const markup = new Set(
    graph.symbols.flatMap((_symbol, at) => {
      const holder = graph.symbols[graph.parent[at] ?? OUTSIDE];
      return holder?.kind === "file" && input.run.componentFiles.has(holder.position.path)
        ? [at]
        : [];
    }),
  );
  const addSpec = (at: number, spec: Spec): void => {
    if (!markup.has(at) && !insideSkipped(input.run.skipped, spec.part ?? spec.site)) {
      more.set(at, [...(more.get(at) ?? []), spec]);
    }
  };
  const fragments = new Map<string, Fragment>();
  const fileOf = (at: number): Fragment | undefined => fragments.get(placed(at)?.fragment ?? "");
  const openFragment = (path: string): Fragment => {
    let fragment = fragments.get(path);
    if (fragment === undefined) {
      fragment = {
        path,
        generated: input.files.generated?.has(path) === true,
        reading: "",
        configurations: [],
        names: new Names(),
        places: [],
        local: new Map(),
        edges: new Map(),
        roots: new Map(),
        marks: [],
        held: new Set(),
        computed: new Set(),
        opened: new Set(),
        partMarks: [],
      };
      fragments.set(path, fragment);
    }
    return fragment;
  };

  for (const [at, symbol] of graph.symbols.entries()) {
    const fragment = openFragment(symbol.position.path);
    fragment.places.push(at);
    for (const configuration of matrix.heldIn[at] ?? []) {
      if (!fragment.configurations.includes(configuration)) {
        fragment.configurations.push(configuration);
      }
    }
  }
  const writtenAt = new Set(writeShaped(input).map(({ symbol }) => graph.at(symbol.id)));
  const fileAt = new Map(
    graph.symbols.flatMap((symbol, at) =>
      symbol.kind === "file" ? [[symbol.position.path, at] as const] : [],
    ),
  );
  const artifacts = artifactNodes(input, graph, fragments, openFragment, addExtra, addSpec);
  otherCandidates(input, graph, addSpec);
  for (const [at, one] of extras.entries()) {
    const fragment = fragments.get(one.fragment);
    fragment?.places.push(graph.symbols.length + at);
  }
  const offsets = new Map<string, Offsets>();
  const offsetsOf = (path: string): Offsets => {
    let table = offsets.get(path);
    if (table === undefined) {
      table = new Offsets(sources.readFile(path));
      offsets.set(path, table);
    }
    return table;
  };
  const byteSpan = (at: At): { start: number; end: number } => {
    const table = offsetsOf(at.path);
    const start = table.at(at.line, at.column);
    return { start, end: Math.max(start, table.end(at.endLine ?? at.line)) };
  };
  const spans = new Map<number, { start: number; end: number }>();
  for (const fragment of fragments.values()) {
    fragment.configurations.sort(bytewise);
    fragment.reading = fragment.configurations.join(",");
    for (const at of fragment.places) {
      const one = placed(at);
      spans.set(at, one === undefined ? { start: 0, end: 0 } : byteSpan(one));
    }
    fragment.places.sort((a, b) => {
      const x = spans.get(a) ?? { start: 0, end: 0 };
      const y = spans.get(b) ?? { start: 0, end: 0 };
      const pa = placed(a);
      const pb = placed(b);
      return (
        bytewise(pa?.path ?? "", pb?.path ?? "") ||
        x.start - y.start ||
        x.end - y.end ||
        bytewise(pa?.kind ?? "", pb?.kind ?? "") ||
        bytewise(pa?.ref ?? "", pb?.ref ?? "")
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
        ref: names.of(placed(at)?.ref ?? ""),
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
    // The core passes test on no edge from production code, so a declaration a test
    // root holds roots its file under test too: deleting the file breaks that test.
    const symbol = graph.symbols[at];
    const file = symbol === undefined ? undefined : fileAt.get(symbol.position.path);
    if (gives.includes("test") && file !== undefined && file !== at) {
      addRoot(file, tier, ["test"], reason);
    }
  };

  const testNamed = new Set<number>();
  // A guessed reference is held by the question its own answer left, not followed.
  graph.out.forEach((edges, from) => {
    for (const edge of edges) {
      if (edge.guessed) {
        continue;
      }
      if (edge.test && kindJudged(graph, edge.to)) {
        testNamed.add(edge.to);
        continue;
      }
      const reference = graph.references[edge.reference];
      for (const firing of edge.test ? testFirings(edge.reads) : firingsOf(edge.reads)) {
        const use = useOf(reference?.use ?? "read");
        // In a production run a read test code makes is no read of a written declaration.
        if (edge.test && use !== "write" && writtenAt.has(edge.to)) {
          addEdge(from, edge.to, "requires", undefined, firing, edge.test, "test-reference");
          continue;
        }
        addEdge(
          from,
          edge.to,
          "runtime",
          use === "read" && reference !== undefined
            ? (input.intraFunction.calls.get(positionKey(reference.position)) ?? use)
            : use,
          firing,
          edge.test,
          "reference",
          reference?.position,
        );
      }
    }
  });
  // What test code names outside a test file holds test whether or not a test reaches the
  // naming declaration: a reference from test code is a test reference.
  graph.out.forEach((edges, from) => {
    if (graph.test[from] !== true && graph.support[from] !== true) {
      return;
    }
    for (const edge of edges) {
      if (
        !edge.guessed &&
        graph.test[edge.to] !== true &&
        graph.symbols[edge.to]?.kind !== "file" &&
        !kindJudged(graph, edge.to)
      ) {
        addRoot(edge.to, "caller", ["test"], "test-reference");
      }
    }
  });
  // A member of test code is reported under no code of its own, so what it names stays while
  // its container does: deleting that alone would break the container.
  for (const [at, symbol] of graph.symbols.entries()) {
    const container = graph.parent[at] ?? OUTSIDE;
    if (
      container !== OUTSIDE &&
      MEMBER_KINDS.has(symbol.kind) &&
      (graph.test[at] === true || graph.support[at] === true)
    ) {
      for (const firing of firingsOf("none")) {
        addEdge(container, at, "requires", undefined, firing, true, "member-of-test-code");
      }
    }
  }
  graph.exportsOf.forEach((exports, from) => {
    for (const to of exports) {
      for (const firing of EXPORT_FIRINGS) {
        addEdge(from, to, "requires", undefined, firing, false, "exports");
      }
    }
  });
  // A file holding a declaration production code keeps live is kept (DS1602), and so is
  // what its top level needs: the file is evaluated, a fact no reference passes on.
  for (const [at, symbol] of graph.symbols.entries()) {
    const file = symbol.kind === "file" ? undefined : fileAt.get(symbol.position.path);
    for (const fact of file === undefined ? [] : (["reached", "used", "held"] as const)) {
      addEdge(
        at,
        file ?? OUTSIDE,
        "requires",
        undefined,
        { when: [fact], gives: ["evaluated"] },
        false,
        "file-declaration",
      );
    }
  }
  // A reference from another file keeps the file of the declaration it names (DS1602):
  // test code's in the run that counts test references, deleting the file breaking the
  // test. Its use makes a file only dead code references one confidence.25 caps.
  graph.out.forEach((edges, from) => {
    const source = graph.symbols[from];
    const test = graph.test[from] === true || graph.support[from] === true;
    for (const edge of edges) {
      const to = graph.symbols[edge.to];
      const file = to === undefined ? undefined : fileAt.get(to.position.path);
      if (
        edge.guessed ||
        source === undefined ||
        to === undefined ||
        file === undefined ||
        file === edge.to ||
        to.position.path === source.position.path ||
        (test && graph.test[file] === true)
      ) {
        continue;
      }
      const firings: readonly Firing[] = test
        ? [{ when: ["test"], gives: ["test"] }]
        : (["reached", "used", "held"] as const).map((fact) => ({
            when: [fact],
            gives: ["evaluated"],
          }));
      for (const firing of firings) {
        addEdge(from, file, "requires", "other", firing, test, "file-reference");
      }
    }
  });
  for (const at of artifacts.rooted) {
    addRoot(at, "caller", ["reached"], artifacts.reasons.get(at) ?? "");
  }
  // A file a program holds by inclusion acts on every file of the program with no import
  // naming it, so it is evaluated (DS1602); its declarations are judged as any others.
  for (const path of input.files.heldByInclusion) {
    const at = fileAt.get(path);
    if (at !== undefined) {
      addRoot(at, "caller", ["evaluated"], "held-by-inclusion");
    }
  }
  for (const [from, to] of artifacts.required) {
    addEdge(from, to, "requires", "other", { when: [], gives: [] }, false, "dependency-use");
  }
  // A root that runs a file reads no name it exports, so the declarations it holds are
  // reached, never used by code the analysis does not see.
  for (const rooted of graph.rooted) {
    const runs = runOnly(rooted.kind) && graph.symbols[rooted.at]?.kind !== "file";
    addRoot(
      rooted.at,
      "caller",
      namesACaller(rooted.kind)
        ? runs
          ? ["reached", "escaped"]
          : ["reached", "used", "escaped"]
        : [],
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
    const test = edgeWithheldBy(mode, edge);
    if (test && kindJudged(graph, edge.to)) {
      testNamed.add(edge.to);
      continue;
    }
    const gives: Fact[] = test ? ["test"] : ["reached", "used"];
    if (edge.reads === "whole" || edge.reads === "passes") {
      gives.push(test ? "test-whole" : edge.reads === "whole" ? "whole" : "passed");
    }
    addRoot(edge.to, "caller", gives, "consumer");
  }
  const files = new Map(
    graph.symbols.flatMap((symbol, at) =>
      symbol.kind === "file" ? [[symbol.position.path, at] as const] : [],
    ),
  );
  for (const record of input.run.exempt) {
    const at = graph.at(record.id);
    if (at === OUTSIDE) {
      continue;
    }
    if (record.whileLive === undefined) {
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
  for (const id of input.run.opened) {
    const at = graph.at(id);
    if (at !== OUTSIDE) {
      fileOf(at)?.opened.add(at);
    }
  }
  // A source module a declaration file beside it types (references-ts.45) is seen only
  // through that file, so its declarations are held in the marked view alone, as at `allow`.
  const typed = typedModules(graph);
  for (const [at, symbol] of graph.symbols.entries()) {
    if (typed.has(symbol.position.path)) {
      addRoot(at, "mark", ["reached", "used"], "declaration-file");
    }
  }
  for (const id of input.run.uncertain) {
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
  // A directive that binds nothing, or lacks its reason, is a mark binding nothing in its
  // file's fragment (graph.md "mark"): the host reads the first stale and refuses the second.
  const loose = (code: string, symbol: string, site: Position, reason: string): void => {
    const fragment = openFragment(fragments.has(site.path) ? site.path : ARTIFACTS);
    const names = fragment.names;
    fragment.marks.push({
      type: "mark",
      codes: [names.of(code)],
      record: { path: names.of(site.path), line: site.line, column: site.column },
      text: names.of(symbol),
      mechanism: names.of("inline"),
      reason: names.of(reason),
      exact: true,
    });
  };
  for (const refusal of analysis.suppressions.refusals) {
    loose(refusal.code, "", refusal.site, "");
  }
  // The host hands the core the ignore entries and baseline rows itself: the front end
  // marks its inline directives, and the core roots what a declaration mark binds.
  for (const record of analysis.suppressions.records) {
    if (isPartKind(record.code)) {
      const at = record.bound === "" ? OUTSIDE : graph.at(record.bound);
      if (at === OUTSIDE) {
        loose(record.code, record.symbol, record.site, record.reason);
      } else {
        fileOf(at)?.partMarks.push({ at, record });
      }
      continue;
    }
    const at =
      record.bound === ""
        ? (artifacts.byRef.get(`${record.symbol}\u0000${record.path}`) ?? OUTSIDE)
        : (artifacts.byKey.get(record.bound) ?? graph.at(record.bound));
    const fragment = fileOf(at);
    const node = fragment?.local.get(at);
    if (fragment === undefined || node === undefined) {
      if (record.bound === "") {
        loose(record.code, record.symbol, record.site, record.reason);
      }
      continue;
    }
    // A file or a dependency is no declaration: a record naming one binds its candidate.
    if (fragment.path === ARTIFACTS) {
      fragment.partMarks.push({ at, record, refs: new Set([record.symbol]) });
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
      mechanism: names.of("inline"),
      reason: names.of(record.reason),
      exact: true,
    };
    if (!fragment.marks.some((one) => JSON.stringify(one) === JSON.stringify(mark))) {
      fragment.marks.push(mark);
    }
  }

  for (const load of input.files.unseenLoads ?? []) {
    fragments.get(load.position.path)?.computed.add(load.configuration);
  }
  const payloads: Uint8Array[] = [];
  const send = (record: GraphRecord): void => {
    payloads.push(encodeRecord(record));
  };
  const coverage: RecordValue[] = [];
  const ordered = [...fragments.values()].sort((a, b) => bytewise(a.path, b.path));
  const evidence = evidenceRows(input);
  const subjects = subjectsOf(input);
  const shapes: Shapes = {
    deprecated: input.deprecated,
    brands: subjects.brands(),
    marker: (id) => marker(input, id),
    unreachable: (at) => {
      const symbol = graph.symbols[at];
      return symbol !== undefined && unreachable(subjects, at, symbol);
    },
  };
  for (const fragment of ordered) {
    sendFragment(
      {
        graph,
        placed,
        more,
        extraCaps,
        testNamed,
        byteSpan,
        spell: (at, code) => declarationSpelling(input, graph, at, code),
      },
      fragment,
      spans,
      evidence,
      shapes,
      matrix.dependents,
      send,
    );
    for (const configuration of fragment.configurations) {
      coverage.push({ subject: fragment.path, configuration, state: "loaded" });
    }
  }
  // A consumer's uses arrive as roots of target nodes, so its reading is the whole
  // consumer, with no fragment of its own (graph.md, coverage).
  const { declared, loaded } = input.boundary.consumers;
  for (const id of [...new Set(declared)].sort(bytewise)) {
    const state = loaded.includes(id) ? "loaded" : "missing";
    coverage.push({ subject: id, configuration: ".", state, consumer: true });
  }
  send({ type: "coverage", index: 0, total: 1, entries: coverage });
  for (const record of reportRecords(analysis, target)) {
    send(record);
  }
  send({ type: "end" });
  return { payloads };
}

/** What {@link sendFragment} reads of the whole transfer beside the fragment. */
interface Context {
  readonly graph: Graph;
  readonly placed: (at: number) => Placed | undefined;
  /** The candidates of each node beside a declaration's dead-code ones. */
  readonly more: ReadonlyMap<number, readonly Spec[]>;
  /** The evidence rows capping a node the union holds no declaration for. */
  readonly extraCaps: ReadonlyMap<number, readonly string[]>;
  /** What a test file names though that keeps nothing of its kind ({@link kindJudged}). */
  readonly testNamed: ReadonlySet<number>;
  readonly byteSpan: (at: At) => { start: number; end: number };
  /** How a finding of a code about the declaration at a position reads. */
  readonly spell: (at: number, code: string) => Spelled | undefined;
}

/** One candidate of a fragment before its id: its node, its part and site, and its record. */
interface Pending {
  readonly at: number;
  readonly node: number;
  readonly code: string;
  readonly site: At;
  readonly part?: { readonly start: number; readonly end: number };
  readonly record: GraphRecord;
  /** Whether the open retention withholds it. */
  readonly opened: boolean;
}

/** Orders a fragment's candidates as graph.md's canonical order does. */
function comparePending(a: Pending, b: Pending): number {
  return (
    a.node - b.node ||
    Number(a.part !== undefined) - Number(b.part !== undefined) ||
    (a.part?.start ?? 0) - (b.part?.start ?? 0) ||
    (a.part?.end ?? 0) - (b.part?.end ?? 0) ||
    bytewise(a.site.path, b.site.path) ||
    a.site.line - b.site.line ||
    a.site.column - b.site.column ||
    bytewise(a.code, b.code)
  );
}

/** Sends one fragment's records in graph.md's order. */
function sendFragment(
  context: Context,
  fragment: Fragment,
  spans: ReadonlyMap<number, { start: number; end: number }>,
  evidence: ReadonlyMap<string, readonly string[]>,
  shapes: Shapes,
  dependents: ReadonlyMap<string, readonly string[]>,
  send: (record: GraphRecord) => void,
): void {
  const { graph, placed } = context;
  const names = fragment.names;
  const nodes: GraphRecord[] = fragment.places.map((at, id) => {
    const symbol = graph.symbols[at];
    const one = placed(at);
    const span = spans.get(at) ?? { start: 0, end: 0 };
    const owner = fragment.local.get(graph.parent[at] ?? OUTSIDE);
    const rows = [
      ...new Set([...(evidence.get(symbol?.id ?? "") ?? []), ...(context.extraCaps.get(at) ?? [])]),
    ].sort(bytewise);
    const later = [
      ...new Set(
        (dependents.get(symbol?.id ?? "") ?? []).flatMap((dependent) => {
          const local = fragment.local.get(graph.at(dependent));
          return local === undefined ? [] : [local];
        }),
      ),
    ].sort((a, b) => a - b);
    return {
      type: "node",
      id,
      ref: names.of(one?.ref ?? ""),
      kind: names.of(one?.kind ?? ""),
      spans: [
        {
          path: names.of(one?.path ?? fragment.path),
          start: span.start,
          end: span.end,
          line: one?.line ?? 1,
          end_line: Math.max(one?.endLine ?? 1, one?.line ?? 1),
          column: one?.column ?? 1,
        },
      ],
      ...(owner === undefined ? {} : { owner }),
      ...(later.length === 0 ? {} : { dependents: later }),
      ...(rows.length === 0
        ? {}
        : { caps: rows.map((row) => ({ class: names.of("possible"), row: names.of(row) })) }),
      reportable:
        symbol === undefined ||
        (graph.subject[at] === true && deadCodeOf(graph, at, shapes) !== ""),
      generated: fragment.generated,
      test: graph.test[at] === true || graph.support[at] === true,
      ...(context.testNamed.has(at) ? { test_named: true } : {}),
    };
  });
  const pending: Pending[] = [];
  const siteRecord = (at: At): RecordValue => ({
    path: names.of(at.path),
    line: at.line,
    column: at.column,
  });
  for (const at of fragment.places) {
    const node = fragment.local.get(at) ?? 0;
    for (const one of context.more.get(at) ?? []) {
      const part =
        one.part === undefined
          ? undefined
          : { ...context.byteSpan(one.part), line: one.part.line, column: one.part.column };
      pending.push({
        at,
        node,
        code: one.code,
        site: one.site,
        ...(part === undefined ? {} : { part }),
        record: {
          type: "candidate",
          subject: {
            node,
            ...(part === undefined || one.part === undefined
              ? {}
              : {
                  part: {
                    path: names.of(one.part.path),
                    start: part.start,
                    end: part.end,
                    line: one.part.line,
                    end_line: Math.max(one.part.endLine ?? one.part.line, one.part.line),
                    column: one.part.column,
                  },
                }),
          },
          code: names.of(one.code),
          site: siteRecord(one.site),
          ...(one.details === undefined || one.details.length === 0
            ? {}
            : {
                details: one.details.map(([key, value]) => ({
                  key: names.of(key),
                  value: names.of(value),
                })),
              }),
          condition: one.condition,
          finding: encodeSpelling(one.finding, (text) => names.of(text)),
        },
        // The open retention withholds every finding of a data member's own.
        opened: one.part === undefined && fragment.opened.has(at),
      });
    }
    const symbol = graph.symbols[at];
    const code = deadCodeOf(graph, at, shapes);
    if (symbol === undefined || graph.subject[at] !== true || code === "") {
      continue;
    }
    const site = {
      path: fragment.path,
      line: symbol.position.line,
      column: symbol.position.column,
    };
    const codes: [string, RecordValue][] = [[code, [{ op: "dead" }]]];
    const details: RecordValue[] = [];
    if (graph.test[at] !== true && graph.support[at] !== true) {
      codes.push(["DS1102", [{ op: "test-only" }]]);
    } else {
      // A test of dead code names each production declaration it references, and each
      // declaration of test-support code, which a live test sharing it keeps live.
      const targets = new Set<string>();
      const support = new Set<string>();
      for (const edge of graph.out[at] ?? []) {
        const to = graph.symbols[edge.to];
        if (to === undefined || graph.ambient[edge.to] === true) {
          continue;
        }
        if (
          graph.test[edge.to] !== true &&
          graph.support[edge.to] !== true &&
          graph.subject[edge.to] === true
        ) {
          targets.add(to.ref);
        } else if (graph.support[edge.to] === true) {
          support.add(to.ref);
        }
      }
      if (targets.size > 0) {
        for (const ref of [...targets].sort(bytewise)) {
          details.push({ key: names.of("target"), value: names.of(ref) });
        }
        for (const ref of [...support].sort(bytewise)) {
          details.push({ key: names.of("support"), value: names.of(ref) });
        }
        codes.push(["DS1103", [{ op: "test-only" }, { op: "dead" }]]);
      }
    }
    for (const [one, condition] of codes) {
      const finding = context.spell(at, one);
      if (finding === undefined) {
        throw new Error(`the TypeScript front end spells no ${one} finding about ${symbol.ref}`);
      }
      pending.push({
        at,
        node,
        code: one,
        site,
        record: {
          type: "candidate",
          subject: { node },
          code: names.of(one),
          site: siteRecord(site),
          ...(one === "DS1103" ? { details } : {}),
          condition,
          finding: encodeSpelling(finding, (text) => names.of(text)),
        },
        // The open retention (references-ts.41) withholds a data member's own findings in
        // the marked view, as at `allow`, and holds nothing, so what falls with it stays dead.
        opened: fragment.opened.has(at),
      });
    }
  }
  pending.sort(comparePending);
  const candidates: GraphRecord[] = pending.map((one, id) => ({ ...one.record, id }));
  const opened: GraphRecord[] = [];
  const openedAt = new Map<number, number[]>();
  pending.forEach((one, id) => {
    if (one.opened) {
      openedAt.set(one.at, [...(openedAt.get(one.at) ?? []), id]);
    }
  });
  for (const [at, ids] of openedAt) {
    const symbol = graph.symbols[at];
    if (symbol !== undefined) {
      opened.push({
        type: "mark",
        codes: [],
        candidates: ids,
        record: siteRecord({ ...symbol.position, path: fragment.path }),
        text: names.of(symbol.ref),
        mechanism: names.of("open-retention"),
        reason: names.of("serialization-contract"),
        exact: false,
      });
    }
  }
  // A part directive binds every part of its code its declaration holds; an entry or a
  // row, the parts its ref names.
  for (const { at, record, refs } of fragment.partMarks) {
    const ids = pending.flatMap((one, id) => {
      const ref = (one.record["details"] as { key: number; value: number }[] | undefined)?.find(
        (detail) => names.table[detail.key] === "ref",
      );
      const named =
        refs === undefined ||
        refs.has(names.table[ref?.value ?? -1] ?? "") ||
        refs.has(placed(at)?.ref ?? "");
      return one.at === at &&
        (one.part !== undefined || fragment.path === ARTIFACTS) &&
        one.code === record.code &&
        named &&
        (refs === undefined || record.path === one.site.path)
        ? [id]
        : [];
    });
    // The mark names the declaration it is written on even where it binds no part, so a
    // stale one is read beside that declaration's findings.
    const node = fragment.local.get(at);
    opened.push({
      type: "mark",
      codes: [names.of(record.code)],
      ...(node === undefined ? {} : { nodes: [node] }),
      candidates: ids,
      record: siteRecord(record.site),
      text: names.of(record.symbol),
      mechanism: names.of("inline"),
      reason: names.of(record.reason),
      exact: false,
    });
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
  // A load by a computed path lifts no roots cap where it is compiled (confidence.26).
  const notes: GraphRecord[] = [...fragment.computed].sort(bytewise).map((configuration) => ({
    type: "note",
    code: names.of("computed-load"),
    path: names.of(fragment.path),
    text: names.of(configuration),
  }));
  const module = moduleOf(
    fragment.places.map((at) => placed(at)?.ref ?? "").find((ref) => ref !== ""),
  );
  send({
    type: "fragment",
    key: { language: LANGUAGE, package: fragment.path, reading: fragment.reading },
    ...(module === "" || fragment.path === ARTIFACTS ? {} : { module }),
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
    ...opened,
    ...notes,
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
      marks: fragment.marks.length + opened.length,
      notes: notes.length,
    },
  });
}
