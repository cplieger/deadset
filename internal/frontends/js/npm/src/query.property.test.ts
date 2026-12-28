import { rmSync } from "node:fs";
import * as fc from "fast-check";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { writeProject } from "../__test-helpers__/projects.ts";
import { readRunOf, type ReadRun } from "../__test-helpers__/host.ts";
import type { ResolvedConfig } from "./config.ts";
import { FailureExit } from "./failure.ts";
import { openEngine, type Engine } from "./session.ts";

type Cascade = ResolvedConfig["reporters"]["cascade"];

/**
 * A library whose findings depend on every kind of answer the analysis asks for:
 * renamed, star and default re-exports from its published module, a renamed and a
 * namespace import, a member read through a property access, a type parameter, a
 * destructured quoted key, a dependency named only by its declaration path, a deprecated
 * declaration, a dead function that calls itself, a test of nothing but dead code, and
 * an interface whose members fall with it.
 */
const LIBRARY: Readonly<Record<string, string>> = {
  "package.json": `${JSON.stringify({
    name: "@example/partial",
    private: true,
    version: "1.0.0",
    type: "module",
    exports: { ".": "./src/index.ts" },
    dependencies: { "left-pad": "1.0.0" },
    devDependencies: { "@types/foo": "1.0.0" },
  })}\n`,
  "tsconfig.json": `${JSON.stringify({
    compilerOptions: {
      strict: true,
      target: "ESNext",
      lib: ["ESNext"],
      types: [],
      module: "NodeNext",
      moduleResolution: "nodenext",
      noEmit: true,
      allowImportingTsExtensions: true,
    },
    include: ["src/**/*.ts"],
  })}\n`,
  "node_modules/left-pad/package.json":
    '{ "name": "left-pad", "version": "1.0.0", "type": "module", "types": "index.d.ts" }\n',
  "node_modules/left-pad/index.d.ts": "export default function pad(text: string): string;\n",
  "node_modules/@types/foo/package.json":
    '{ "name": "@types/foo", "version": "1.0.0", "type": "module", "types": "index.d.ts" }\n',
  "node_modules/@types/foo/index.d.ts": "export declare const foo: number;\n",
  "src/index.ts": [
    'export { original as renamed } from "./relay.ts";',
    'export * from "./starred.ts";',
    'export { default as run } from "./main.ts";',
    "",
  ].join("\n"),
  "src/internal.test.ts": [
    'import { recurse } from "./internal.ts";',
    "",
    "export const checksRecurse = recurse(1);",
    "",
  ].join("\n"),
  "src/relay.ts": "export function original(): number {\n  return 1;\n}\n",
  "src/starred.ts": "export const starred = 2;\nexport const doubled = starred * 2;\n",
  "src/space.ts": "export const inner = 8;\nexport const outer = 9;\n",
  "src/main.ts": [
    'import pad from "left-pad";',
    'import { foo } from "foo";',
    'import { counted as tally, Counter, identity, read, type Invocation } from "./internal.ts";',
    'import * as space from "./space.ts";',
    "",
    "export default function main(invocation: Invocation): string {",
    "  const counter = new Counter();",
    "  return pad(String(tally() + counter.used() + identity(foo) + space.inner + read(invocation)));",
    "}",
    "",
  ].join("\n"),
  "src/internal.ts": [
    "export function counted(): number {",
    "  return 3;",
    "}",
    "",
    "export class Counter {",
    "  used(): number {",
    "    return 4;",
    "  }",
    "",
    "  unused(): number {",
    "    return 5;",
    "  }",
    "}",
    "",
    "export function identity<T>(value: T): T {",
    "  return value;",
    "}",
    "",
    "export interface Invocation {",
    '  readonly "quoted-key": number;',
    "  readonly other: number;",
    "}",
    "",
    "export function read(invocation: Invocation): number {",
    '  const { "quoted-key": quoted } = invocation;',
    "  return quoted;",
    "}",
    "",
    "export function deadExported(): number {",
    "  return 6;",
    "}",
    "",
    "function deadLocal(): number {",
    "  return 7;",
    "}",
    "",
    "/** @deprecated Replaced by counted. */",
    "export function retired(): number {",
    "  return deadLocal();",
    "}",
    "",
    "export function recurse(depth: number): number {",
    "  return depth <= 0 ? 0 : recurse(depth - 1);",
    "}",
    "",
    "export interface Shape {",
    "  readonly size: number;",
    "  readonly unit?: string;",
    "}",
    "",
  ].join("\n"),
};

/** One reported finding: its subject's reference, where it is written, its code and severity. */
interface Reported {
  readonly ref: string;
  readonly at: string;
  readonly code: string;
  readonly severity: string;
}

/** The text the compiler server answers a question with when the question panicked. */
const PANIC = "panic: interface conversion: checker.TypeData is *checker.TypeReference";

let root = "";
let client: Engine | undefined;

beforeAll(() => {
  root = writeProject(LIBRARY);
  client = openEngine({ collectTiming: false });
});

afterAll(() => {
  client?.close();
  rmSync(root, { recursive: true, force: true });
});

/** Whether one question fails, by its accessor and the locations it asks about. */
type Fails = (accessor: string, locations: readonly string[]) => boolean;

/**
 * The library's analysis under one cascade, with every question for which `fails` answers
 * true failing as a server panic. Every accessor and location asked is recorded in `asked`.
 */
function analysisUnder(cascade: Cascade, fails: Fails, asked?: Set<string>): ReadRun {
  if (client === undefined) {
    throw new Error("the client is opened before any case runs");
  }
  const real = client;
  // A run closes the client it is handed, so it is handed one whose close is left to
  // this file, and whose questions fail where the case says.
  const engine: Engine = {
    ...real,
    close: () => undefined,
    ask: (accessor, locations, question) => {
      const at = locations();
      for (const location of at) {
        asked?.add(`${accessor}\u0000${location}`);
      }
      if (fails(accessor, at)) {
        throw new Error(PANIC);
      }
      return real.ask(accessor, locations, question);
    },
  };
  return readRunOf(root, {
    document: JSON.stringify({ target: { kind: "library" }, reporters: { cascade } }),
    serialization: true,
    engine,
  });
}

/** The findings of {@link analysisUnder}. */
function analyzed(cascade: Cascade, fails: Fails, asked?: Set<string>): readonly Reported[] {
  return analysisUnder(cascade, fails, asked).report.findings.map((finding) => ({
    ref: finding.symbol.ref,
    at: `${finding.position.path}:${String(finding.position.line)}`,
    code: finding.code,
    severity: finding.severity,
  }));
}

/** What one run ends as: its findings, or the class of the failure it ends with. */
function outcome(cascade: Cascade, fails: Fails): readonly Reported[] | string {
  try {
    return analyzed(cascade, fails);
  } catch (error: unknown) {
    if (error instanceof FailureExit) {
      return error.failures[0].failureClass;
    }
    throw error;
  }
}

/** A string hash, so a property's draw picks the same questions on every run. */
function hashOf(text: string): number {
  let hash = 2166136261;
  for (let at = 0; at < text.length; at += 1) {
    hash = Math.imul(hash ^ text.charCodeAt(at), 16777619) >>> 0;
  }
  return hash;
}

const ANSWERED: Fails = () => false;

describe("a question the checker does not answer", () => {
  const asked = new Set<string>();
  let full: readonly Reported[] = [];

  beforeAll(() => {
    full = analyzed("full", ANSWERED, asked);
  });

  it("leaves the answered library reporting what it reports", () => {
    expect(full.map((one) => `${one.code} ${one.ref}`)).toEqual([
      "DS1103 ts://@example/partial/src/internal.test.ts#checksRecurse",
      "DS1003 ts://@example/partial/src/internal.ts#Counter.unused",
      "DS1101 ts://@example/partial/src/internal.ts#deadExported",
      "DS1002 ts://@example/partial/src/internal.ts#deadLocal",
      "DS1104 ts://@example/partial/src/internal.ts#retired",
      // Its one reference is the test of dead code beside it, deleted in its component.
      "DS1102 ts://@example/partial/src/internal.ts#recurse",
      "DS1201 ts://@example/partial/src/internal.ts#Shape",
      "DS1101 ts://@example/partial/src/space.ts#outer",
    ]);
  });

  it("ends the run, for every question failing alone", () => {
    expect(asked.size).toBeGreaterThan(0);
    const others = [...asked].sort().flatMap((question) => {
      const [accessor, location] = question.split("\u0000");
      const ended = outcome("full", (one, at) => one === accessor && at.includes(location ?? ""));
      return ended === "unanswered-question" ? [] : [question];
    });
    expect(others).toEqual([]);
  }, 120_000);

  /**
   * For any set of questions the checker fails, the run ends with the failure, or gives the
   * findings of the answered run where it asked none of them.
   */
  it("ends the run or changes nothing, for any set of failing questions", async () => {
    await fc.assert(
      fc.property(
        fc.integer({ min: 0, max: 2 ** 31 - 1 }),
        fc.integer({ min: 1, max: 5 }),
        (salt, perMille) => {
          let failed = false;
          const ended = outcome("full", (accessor, at) => {
            const one = at.some(
              (location) => hashOf(`${String(salt)} ${accessor} ${location}`) % 1000 < perMille,
            );
            failed ||= one;
            return one;
          });
          expect(ended).toEqual(failed ? "unanswered-question" : full);
        },
      ),
      // Every run analyzes the library, so the analysis, not the draw, sets the time.
      { numRuns: 100, plugins: [fc.interruptAfterTimeLimit(90_000, { failOnInterrupt: true })] },
    );
  }, 120_000);
});
