import { spawnSync } from "node:child_process";
import { rmSync } from "node:fs";
import * as fc from "fast-check";
import { describe, expect, it } from "vitest";
import { fatesOf } from "../../__test-helpers__/conversions.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";

/** How one value is typed where it stands. */
type Typed = "class" | "named" | "object" | "unknown";

/** One way a value is carried on: the types it takes, the type it leaves, and how it is written. */
interface Step {
  readonly from: readonly Typed[];
  readonly to?: Typed;
  readonly write: (value: string) => string;
}

const ALL: readonly Typed[] = ["class", "named", "object", "unknown"];

const STEPS: Readonly<Record<string, Step>> = {
  same: { from: ALL, write: (v) => `same(${v})` },
  "same, its type written": {
    from: ALL,
    to: "object",
    write: (v) => `same<object>(${v} as object)`,
  },
  "an element": { from: ALL, write: (v) => `[${v}].map((one) => one)[0]!` },
  "a value of a map": { from: ALL, write: (v) => `new Map([["k", ${v}]]).get("k")!` },
  "a member": { from: ALL, write: (v) => `({ held: ${v} }).held` },
  "a member of a generic class": { from: ALL, write: (v) => `new Box(${v}).get()` },
  "a result": { from: ALL, write: (v) => `(() => ${v})()` },
  "one of two": { from: ALL, write: (v) => `(out.length > 99 ? ${v} : ${v})` },
  "an interface": { from: ["class", "named"], to: "named", write: (v) => `asNamed(${v})` },
  object: { from: ["class", "named", "object"], to: "object", write: (v) => `(${v} as object)` },
  unknown: { from: ALL, to: "unknown", write: (v) => `(${v} as unknown)` },
  "a parameter typed object": {
    from: ["class", "named", "object"],
    to: "object",
    write: (v) => `asObject(${v})`,
  },
};

/** One thing done with a value, by the types it may be done to. */
interface Sink {
  readonly on: readonly Typed[];
  readonly write: (value: string) => string;
  /** The only method it calls, or that it calls none; absent where nobody can say. */
  readonly calls?: "toString" | "toJSON" | "none";
}

const SINKS: Readonly<Record<string, Sink>> = {
  template: { on: ALL, write: (v) => `out.push(\`\${${v}}\`);`, calls: "toString" },
  sum: {
    on: ["class", "named", "object"],
    write: (v) => `out.push("x" + ${v});`,
    calls: "toString",
  },
  String: { on: ALL, write: (v) => `out.push(String(${v}));`, calls: "toString" },
  join: { on: ALL, write: (v) => `out.push([${v}].join());`, calls: "toString" },
  sort: { on: ALL, write: (v) => `out.push([${v}, ${v}].sort().length);`, calls: "toString" },
  serializer: { on: ALL, write: (v) => `out.push(JSON.stringify(${v}));`, calls: "toJSON" },
  "serializer, deep": {
    on: ALL,
    write: (v) => `out.push(JSON.stringify({ a: [${v}] }));`,
    calls: "toJSON",
  },
  "a function that serializes": {
    on: ALL,
    write: (v) => `out.push(serialize(${v}));`,
    calls: "toJSON",
  },
  "a generic that serializes": {
    on: ALL,
    write: (v) => `out.push(serializeAny(${v}));`,
    calls: "toJSON",
  },
  "a function that makes a text": {
    on: ALL,
    write: (v) => `out.push(text(${v}));`,
    calls: "toString",
  },
  "an array of any": {
    on: ALL,
    write: (v) => `{ const bag: any[] = []; bag.push(${v}); out.push(JSON.stringify(bag)); }`,
  },
  "a record of unknown": {
    on: ALL,
    write: (v) =>
      `{ const all: Record<string, unknown> = { a: ${v} }; for (const k in all) out.push(\`\${all[k]}\`); }`,
  },
  throw: { on: ALL, write: (v) => `try { throw ${v}; } catch (e) { out.push(\`\${e}\`); }` },
  tag: { on: ALL, write: (v) => `out.push(tag\`\${${v}}\`);` },
  typeof: { on: ALL, write: (v) => `out.push(typeof ${v});`, calls: "none" },
  "a test": { on: ALL, write: (v) => `out.push(isText(${v}));`, calls: "none" },
};

/** The steps that keep every name a value goes by. */
const KEEPING: ReadonlySet<string> = new Set([
  "same",
  "an element",
  "a value of a map",
  "a member",
  "a member of a generic class",
  "a result",
  "one of two",
]);

interface Row {
  readonly steps: readonly string[];
  readonly sink: string;
}

const row: fc.Arbitrary<Row> = fc.record({
  steps: fc.array(fc.constantFrom(...Object.keys(STEPS)), { maxLength: 4 }),
  sink: fc.constantFrom(...Object.keys(SINKS)),
});

/** The steps and the sink of one row that fit the type the value has where each stands. */
function fitted({ steps, sink }: Row): { readonly used: readonly string[]; readonly sink: string } {
  let typed: Typed = "class";
  const used = steps.filter((name) => {
    const step = STEPS[name];
    if (
      step?.from.includes(typed) !== true ||
      (name === "same, its type written" && typed === "unknown")
    ) {
      return false;
    }
    typed = step.to ?? typed;
    return true;
  });
  return { used, sink: SINKS[sink]?.on.includes(typed) === true ? sink : "template" };
}

const SHARED = [
  "const ran = new Set<string>();",
  "const out: unknown[] = [];",
  "interface Named { toString(): string; toJSON(): unknown }",
  "function same<T>(x: T): T { return x; }",
  "class Box<T> { held: T; constructor(x: T) { this.held = x; } get(): T { return this.held; } }",
  "function asNamed(x: Named): Named { return x; }",
  "function asObject(x: object): object { return x; }",
  'function serialize(x: unknown): string { return JSON.stringify(x) ?? ""; }',
  'function serializeAny<T>(x: T): string { return JSON.stringify([x]) ?? ""; }',
  "function text(x: unknown): string { return `${x}`; }",
  'function tag(_s: TemplateStringsArray, ...all: unknown[]): string { return all.join(""); }',
  'function isText(x: unknown): boolean { return typeof x === "string"; }',
];

/** One program: a class per row, each of whose conversion methods says that it ran. */
function programOf(rows: readonly Row[]): string {
  return [
    ...SHARED,
    ...rows.flatMap((one, at) => {
      const { used, sink } = fitted(one);
      const value = used.reduce((v, name) => STEPS[name]?.write(v) ?? v, `new C${String(at)}()`);
      return [
        `class C${String(at)} { toString(): string { ran.add("C${String(at)}.toString"); return "c"; } toJSON(): unknown { ran.add("C${String(at)}.toJSON"); return 0; } }`,
        SINKS[sink]?.write(value) ?? "",
      ];
    }),
    "process.stdout.write(JSON.stringify([...ran]));",
    "",
  ].join("\n");
}

/** The draws and the seed CI runs; the weekly job raises the one and varies the other. */
const RUNS = Number(process.env["DEADSET_ORACLE_RUNS"] ?? "20");
const SEED = Number(process.env["DEADSET_ORACLE_SEED"] ?? "20261231");
/** Milliseconds for the whole property, ten times what a draw takes. */
const BUDGET = RUNS * 20_000;

/**
 * Property: a conversion method the program calls when it runs is never called dead, and
 * one of a class whose values keep their type and are only tested is.
 */
describe("a conversion method of a drawn program", () => {
  it(
    "is dead only where no run of the program calls it",
    () => {
      fc.assert(
        fc.property(fc.array(row, { minLength: 4, maxLength: 8 }), (rows) => {
          const main = programOf(rows);
          const root = writeProject({ "package.json": '{ "type": "module" }', "main.ts": main });
          let ran: readonly string[];
          try {
            const { stdout, stderr, status } = spawnSync(process.execPath, ["main.ts"], {
              cwd: root,
              encoding: "utf8",
            });
            expect(status, stderr).toBe(0);
            ran = JSON.parse(stdout) as string[];
          } finally {
            rmSync(root, { recursive: true, force: true });
          }
          const fates = fatesOf({ "main.ts": main });
          expect(ran.filter((name) => fates[name] === "dead")).toEqual([]);
          const quiet = rows.flatMap((one, at) => {
            const { used, sink } = fitted(one);
            const calls = SINKS[sink]?.calls;
            return calls !== undefined && used.every((name) => KEEPING.has(name))
              ? ["toJSON", "toString"]
                  .filter((name) => name !== calls)
                  .map((name) => `C${String(at)}.${name}`)
              : [];
          });
          expect(quiet.filter((name) => fates[name] !== "dead")).toEqual([]);
        }),
        {
          numRuns: RUNS,
          seed: SEED,
          plugins: [fc.interruptAfterTimeLimit(BUDGET, { failOnInterrupt: true })],
        },
      );
    },
    BUDGET + 60_000,
  );
});
