import { EXIT_CLEAN, EXIT_FAILURE, EXIT_FINDINGS } from "../contract/contract.generated.ts";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "../../bin/node-host.ts";
import { TSCONFIG } from "../../__test-helpers__/projects.ts";
import type { Host } from "../host.ts";
import { run, type Writer } from "../run.ts";
import { isolatedFiles } from "../../__test-helpers__/isolated.ts";

/** The bound on one case, each of which loads a target and its consumers. */
const LOAD_TIMEOUT = 60_000;

class MemoryWriter implements Writer {
  text = "";
  write(text: string): void {
    this.text += text;
  }
}

/** A manifest naming one package, which is the name a report gives its module. */
function manifest(name: string, main?: string): string {
  return `${JSON.stringify({
    name,
    private: true,
    version: "0.0.0",
    type: "module",
    ...(main === undefined ? {} : { main }),
  })}\n`;
}

/** A target library at `target/` and the files beside it, written below a fresh directory. */
function workspace(files: Readonly<Record<string, string>>): string {
  const root = mkdtempSync(join(tmpdir(), "deadset-ts-consumers-"));
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  const written: Record<string, string> = {
    "target/tsconfig.json": TSCONFIG,
    "target/package.json": manifest("@example/target", "./lib.ts"),
    "target/deadset.json": '{ "target": { "kind": "library" } }\n',
    "consumer/tsconfig.json": TSCONFIG,
    "consumer/package.json": manifest("@example/consumer"),
    ...files,
  };
  Object.assign(written, isolatedFiles(written));
  for (const [path, text] of Object.entries(written)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), text);
  }
  return root;
}

/** One finished run: its exit code, its error stream, and the report it wrote, if any. */
interface Analyzed {
  readonly code: number;
  readonly err: string;
  readonly report: Record<string, unknown> | undefined;
}

/**
 * Runs `analyze` from the workspace root over the scope naming `target` and its consumers,
 * each a directory or a scope entry.
 */
function analyze(
  root: string,
  consumers: readonly (string | { readonly path: string; readonly id: string })[] = ["consumer"],
): Analyzed {
  writeFileSync(
    join(root, "scope.json"),
    JSON.stringify({
      target: { path: "target" },
      consumers: consumers.map((one) => (typeof one === "string" ? { path: one } : one)),
    }),
  );
  const host: Host = {
    ...nodeHost(),
    workingDirectory: () => root,
    analyzerVersion: () => "0.0.0",
  };
  const err = new MemoryWriter();
  const reportPath = join(root, "report.json");
  const code = run(
    ["analyze", "--target=target", "--scope=scope.json", `--report=${reportPath}`],
    new MemoryWriter(),
    err,
    host,
  );
  const report = existsSync(reportPath)
    ? (JSON.parse(readFileSync(reportPath, "utf8")) as Record<string, unknown>)
    : undefined;
  return { code, err: err.text, report };
}

/** What `explain` writes, run from the workspace root over the target and `consumers`. */
function explain(root: string, consumers: readonly string[], ...args: readonly string[]): string {
  writeFileSync(
    join(root, "scope.json"),
    JSON.stringify({ target: { path: "target" }, consumers: consumers.map((path) => ({ path })) }),
  );
  const out = new MemoryWriter();
  run(["explain", "--target=target", "--scope=scope.json", ...args], out, new MemoryWriter(), {
    ...nodeHost(),
    workingDirectory: () => root,
  });
  return out.text;
}

/** Each finding as its code, its subject's name and its confidence. */
function claims(report: Record<string, unknown> | undefined): string[] {
  const findings = (report?.["findings"] ?? []) as {
    readonly code: string;
    readonly symbol: { readonly name: string };
    readonly confidence: string;
  }[];
  return findings.map((one) => `${one.code} ${one.symbol.name} ${one.confidence}`);
}

/** A library member the target writes, a consumer's test file writes, and nothing reads. */
const WRITTEN_IN_A_CONSUMER_TEST: Readonly<Record<string, string>> = {
  "target/lib.ts":
    "export class Settings {\n  level = 0;\n}\n\nexport function make(): Settings {\n  const made = new Settings();\n  made.level = 1;\n  return made;\n}\n",
  "consumer/main.ts": 'import { make } from "../target/lib.js";\n\nconsole.log(make());\n',
  "consumer/lib.test.ts": 'import { make } from "../target/lib.js";\n\nmake().level = 3;\n',
};

describe("a consumer the scope declares", () => {
  it(
    "is named by the identifier the scope gives it over its package name",
    () => {
      const root = workspace({
        "target/lib.ts": "export function dead(): number {\n  return 1;\n}\n",
        "consumer/main.ts": 'import "../target/lib.js";\n',
      });

      const { report } = analyze(root, [{ path: "consumer", id: "@example/declared" }]);
      const findings = (report?.["findings"] ?? []) as { readonly consumers_loaded: string[] }[];

      expect(findings.map((one) => one.consumers_loaded)).toEqual([["@example/declared"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads a configuration a later consumer's directory also holds as the earlier consumer's",
    () => {
      const root = workspace({
        "tsconfig.json": TSCONFIG.replace('"**/*.ts"', '"main.ts"'),
        "package.json": manifest("@example/workspace"),
        "target/lib.ts": "export const version = 1;\n",
        "target/extra.ts": "export function entry(): number {\n  return 1;\n}\n",
        "main.ts": "export const unrelated = 1;\n",
        "consumer/main.ts": 'import { entry } from "../target/extra.js";\n\nentry();\n',
      });

      expect(explain(root, ["consumer", "."], "--why-live=entry")).toContain(
        "  reached from: consumer @example/consumer\n",
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "keeps the export it references live and classes the one nothing references certain",
    () => {
      const root = workspace({
        "target/lib.ts":
          "export function dead(): number {\n  return 1;\n}\n\nexport function used(): number {\n  return 2;\n}\n",
        "consumer/main.ts": 'import { used } from "../target/lib.js";\n\nused();\n',
      });

      const analyzed = analyze(root);

      expect(analyzed.code).toBe(EXIT_FINDINGS);
      expect(claims(analyzed.report)).toEqual(["DS1001 dead certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is named in every finding and in the report's consumer set, by its package name and directory",
    () => {
      const root = workspace({
        "target/lib.ts": "export function dead(): number {\n  return 1;\n}\n",
        "consumer/main.ts": 'import "../target/lib.js";\n',
      });

      const { report } = analyze(root);
      const findings = (report?.["findings"] ?? []) as { readonly consumers_loaded: string[] }[];

      expect(findings.map((one) => one.consumers_loaded)).toEqual([["@example/consumer"]]);
      expect(report?.["consumers"]).toEqual({
        declared: 1,
        loaded: [{ id: "@example/consumer", role: "consumer", path: "consumer" }],
        unavailable: [],
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "reaches on from what it references, through a file no manifest export reaches",
    () => {
      const root = workspace({
        "target/lib.ts": "export const version = 1;\n",
        "target/extra.ts":
          "export function entry(): number {\n  return helper();\n}\n\nfunction helper(): number {\n  return 1;\n}\n",
        "consumer/main.ts":
          'import { version } from "../target/lib.js";\nimport { entry } from "../target/extra.js";\n\nentry();\nconsole.log(version);\n',
      });

      const analyzed = analyze(root);

      expect(claims(analyzed.report)).toEqual([]);
      expect(analyzed.code).toBe(EXIT_CLEAN);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads every export of a module whose namespace it hands on, and reaches on through them",
    () => {
      const root = workspace({
        "target/lib.ts": "export const version = 1;\n",
        "target/extra.ts":
          "export function entry(): number {\n  return helper();\n}\n\nfunction helper(): number {\n  return 1;\n}\n",
        "consumer/main.ts":
          'import { version } from "../target/lib.js";\nimport * as extra from "../target/extra.js";\n\nconsole.log(version, extra);\n',
      });

      expect(claims(analyze(root).report)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads only the export a namespace it holds is read for",
    () => {
      const root = workspace({
        "target/lib.ts": "export const version = 1;\n",
        "target/extra.ts": "export const read = 1;\n\nexport const unread = 2;\n",
        "consumer/main.ts":
          'import { version } from "../target/lib.js";\nimport * as extra from "../target/extra.js";\n\nconsole.log(version, extra.read);\n',
      });

      expect(claims(analyze(root).report)).toEqual(["DS1001 unread certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts none of the target's own files as its own when its directory holds the target",
    () => {
      const root = workspace({
        "tsconfig.json": TSCONFIG,
        "package.json": manifest("@example/workspace"),
        "target/lib.ts": "export const version = 1;\n",
        "target/extra.ts":
          "export function dead(): number {\n  return deadCaller();\n}\n\nfunction deadCaller(): number {\n  return 1;\n}\n",
        "main.ts":
          'import { version } from "./target/lib.js";\nimport "./target/extra.js";\n\nconsole.log(version);\n',
        "consumer/main.ts": "export const unrelated = 1;\n",
      });

      expect(claims(analyze(root, ["."]).report)).toEqual([
        "DS1001 dead certain",
        "DS1002 deadCaller probable",
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts a reference from its test file as a test reference, which holds nothing it calls live",
    () => {
      const root = workspace({
        "target/lib.ts": "export const version = 1;\n",
        "target/extra.ts":
          "export function onlyTested(): number {\n  return helper();\n}\n\nfunction helper(): number {\n  return 1;\n}\n",
        "consumer/main.ts":
          'import { version } from "../target/lib.js";\n\nconsole.log(version);\n',
        "consumer/extra.test.ts":
          'import { onlyTested } from "../target/extra.js";\n\nonlyTested();\n',
      });

      expect(claims(analyze(root).report)).toEqual([
        "DS1102 onlyTested certain",
        "DS1002 helper probable",
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts a reference from its test file as a production one where the configuration says so",
    () => {
      const root = workspace({
        "target/deadset.json":
          '{ "target": { "kind": "library" }, "analysis": { "consumer_tests": "production" } }\n',
        "target/lib.ts": "export function onlyTested(): number {\n  return 1;\n}\n",
        "consumer/lib.test.ts": 'import { onlyTested } from "../target/lib.js";\n\nonlyTested();\n',
      });

      expect(claims(analyze(root).report)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "keeps its test file's reference a test reference where the configuration counts its tests as production",
    () => {
      const root = workspace({
        "target/deadset.json":
          '{ "target": { "kind": "library" }, "analysis": { "consumer_tests": "production" } }\n',
        "target/lib.ts": "export const version = 1;\n",
        "target/extra.ts": "export function onlyTested(): number {\n  return 1;\n}\n",
        "consumer/extra.test.ts":
          'import { onlyTested } from "../target/extra.js";\n\nonlyTested();\n',
      });

      const text = explain(root, ["consumer"], "--why-live=onlyTested");

      expect(text).toContain("  reached from: consumer @example/consumer\n");
      expect(text).toMatch(/\tfrom a test file\n/u);
    },
    LOAD_TIMEOUT,
  );

  it(
    "keeps a member it writes from the write-only kind, whose write positions a report names in the target alone",
    () => {
      const root = workspace({
        "target/lib.ts": "export class Settings {\n  level?: number;\n}\n",
        "consumer/main.ts":
          'import { Settings } from "../target/lib.js";\n\nnew Settings().level = 3;\n',
      });

      expect(claims(analyze(root).report)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts no write from its test file in a production sweep, so a member only the target also writes is write-only",
    () => {
      const root = workspace(WRITTEN_IN_A_CONSUMER_TEST);

      expect(claims(analyze(root).report)).toEqual(["DS1301 Settings.level certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts a write from its test file as a read where the configuration counts its tests as production",
    () => {
      const root = workspace({
        ...WRITTEN_IN_A_CONSUMER_TEST,
        "target/deadset.json":
          '{ "target": { "kind": "library" }, "analysis": { "consumer_tests": "production" } }\n',
      });

      expect(claims(analyze(root).report)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});

describe("a consumer the run cannot load", () => {
  it(
    "ends the run with the failure code naming a path that does not exist, and writes no report",
    () => {
      const root = workspace({ "target/lib.ts": "export const used = 1;\n" });

      const analyzed = analyze(root, ["missing"]);

      expect(analyzed.code).toBe(EXIT_FAILURE);
      expect(analyzed.err).toMatch(
        new RegExp(`^setup failure: missing-consumer: .*${join(root, "missing")}`, "mu"),
      );
      expect(analyzed.report).toBeUndefined();
    },
    LOAD_TIMEOUT,
  );

  it(
    "ends the run with the failure code when the consumer holds no compiler configuration",
    () => {
      const root = workspace({ "target/lib.ts": "export const used = 1;\n" });
      rmSync(join(root, "consumer", "tsconfig.json"));

      const analyzed = analyze(root);

      expect(analyzed.code).toBe(EXIT_FAILURE);
      expect(analyzed.err).toContain("holds no compiler configuration");
      expect(analyzed.report).toBeUndefined();
    },
    LOAD_TIMEOUT,
  );

  it(
    "ends the run with the failure code naming the consumer whose dependencies are not installed",
    () => {
      const root = workspace({
        "target/lib.ts": "export const used = 1;\n",
        "consumer/package.json": `${JSON.stringify({
          name: "@example/consumer",
          private: true,
          type: "module",
          dependencies: { "@example/absent": "1.0.0" },
        })}\n`,
        "consumer/main.ts":
          'import { used } from "../target/lib.js";\nimport { pad } from "@example/absent";\n\nconsole.log(pad(used));\n',
      });

      const analyzed = analyze(root);

      expect(analyzed.code).toBe(EXIT_FAILURE);
      expect(analyzed.err).toMatch(
        new RegExp(
          `^setup failure: missing-consumer: .*${join(root, "consumer")}.*@example/absent`,
          "mu",
        ),
      );
      expect(analyzed.report).toBeUndefined();
    },
    LOAD_TIMEOUT,
  );

  it(
    "ends the run naming the consumer whose own workspace member declares a dependency not installed",
    () => {
      const root = workspace({
        "target/lib.ts": "export const used = 1;\n",
        "consumer/package.json": `${JSON.stringify({
          name: "@example/consumer",
          private: true,
          workspaces: ["packages/*"],
        })}\n`,
        "consumer/packages/a/package.json": `${JSON.stringify({
          name: "@example/a",
          private: true,
          type: "module",
          dependencies: { "@example/absent": "1.0.0" },
        })}\n`,
        "consumer/packages/a/tsconfig.json": TSCONFIG,
        "consumer/packages/a/main.ts":
          'import { used } from "../../../target/lib.js";\nimport { pad } from "@example/absent";\n\nconsole.log(pad(used));\n',
      });
      rmSync(join(root, "consumer", "tsconfig.json"));

      const analyzed = analyze(root);

      expect(analyzed.code, analyzed.err).toBe(EXIT_FAILURE);
      expect(analyzed.err.trimEnd().split("\n")).toEqual([
        `setup failure: missing-consumer: the consumer ${join(root, "consumer")} does not build, its dependencies not installed: packages/a/main.ts:2: packages/a/main.ts imports "@example/absent", a dependency packages/a/package.json declares that is not installed: run the package manager's install`,
      ]);
      expect(analyzed.report).toBeUndefined();
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads the references of a consumer whose workspace declaration cannot be read where no import asks it",
    () => {
      const root = workspace({
        "target/lib.ts": "export const used = 1;\n",
        "consumer/package.json": `${JSON.stringify({
          name: "@example/consumer",
          private: true,
          workspaces: "packages/*",
        })}\n`,
        "consumer/main.ts": 'import { used } from "../target/lib.js";\n\nconsole.log(used);\n',
      });

      const analyzed = analyze(root);

      expect(analyzed.code, analyzed.err).toBe(EXIT_CLEAN);
      expect(claims(analyzed.report)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "ends the run naming the consumer whose workspace declaration cannot be read where an import asks it",
    () => {
      const root = workspace({
        "target/lib.ts": "export const used = 1;\n",
        "consumer/package.json": `${JSON.stringify({
          name: "@example/consumer",
          private: true,
          workspaces: "packages/*",
        })}\n`,
        "consumer/sub/package.json": `${JSON.stringify({
          name: "@example/sub",
          private: true,
          type: "module",
          dependencies: { "@example/absent": "1.0.0" },
        })}\n`,
        "consumer/sub/main.ts":
          'import { used } from "../../target/lib.js";\nimport { pad } from "@example/absent";\n\nconsole.log(pad(used));\n',
      });

      const analyzed = analyze(root);

      expect(analyzed.code, analyzed.err).toBe(EXIT_FAILURE);
      expect(analyzed.err.trimEnd().split("\n")).toEqual([
        `setup failure: missing-consumer: the consumer ${join(root, "consumer")} imports a dependency a package below it declares, and its workspace declaration cannot be read to tell whether that package is a member: ${join(root, "consumer", "package.json")}: workspaces is neither an array of strings nor an object whose packages is one: correct the declaration`,
      ]);
      expect(analyzed.report).toBeUndefined();
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts the references of a consumer whose program carries a type error",
    () => {
      const root = workspace({
        "target/lib.ts": "export const used = 1;\n",
        "consumer/main.ts": 'import { used } from "../target/lib.js";\n\nconst n: string = used;\n',
      });

      const analyzed = analyze(root);

      expect(analyzed.code).toBe(EXIT_CLEAN);
      expect(claims(analyzed.report)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});

/** A target library exporting `Box` and a function returning one, and a consumer whose `main.ts` is `main`. */
function boxedWith(main: string): Readonly<Record<string, string>> {
  return {
    "target/lib.ts":
      "export interface Box {\n  a: number;\n  b: number;\n}\n\nexport function box(): Box {\n  return { a: 1, b: 2 };\n}\n",
    "consumer/main.ts": `import { box, type Box } from "../target/lib.js";\n\n${main}`,
  };
}

describe("a consumer reading a target member no name node of its own names", () => {
  it(
    "reads the member its element access's literal-typed index names",
    () => {
      const root = workspace(
        boxedWith('const key: "a" = "a";\nconst held: Box = box();\nconsole.log(held[key]);\n'),
      );

      expect(claims(analyze(root).report)).toEqual(["DS1301 Box.b certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads the member its indexed-access type names",
    () => {
      const root = workspace(boxedWith('const value: Box["a"] = 1;\nconsole.log(value, box());\n'));

      expect(claims(analyze(root).report)).toEqual(["DS1301 Box.b certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads the member its key comparison's literal names",
    () => {
      const root = workspace(
        boxedWith(
          'function pick(key: keyof Box): boolean {\n  return key === "a";\n}\n\nconsole.log(pick, box());\n',
        ),
      );

      expect(claims(analyze(root).report)).toEqual(["DS1301 Box.b certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads the member its read through a type parameter reaches on the type it passes",
    () => {
      const root = workspace(
        boxedWith(
          "function first<T extends { a: number }>(value: T): number {\n  return value.a;\n}\n\nconsole.log(first(box()));\n",
        ),
      );

      expect(claims(analyze(root).report)).toEqual(["DS1301 Box.b certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads the iteration member of the target class it iterates",
    () => {
      const root = workspace({
        "target/lib.ts":
          "export class Bag {\n  *[Symbol.iterator](): Generator<number> {\n    yield 1;\n  }\n\n  spare(): number {\n    return 1;\n  }\n}\n",
        "consumer/main.ts":
          'import { Bag } from "../target/lib.js";\n\nfor (const one of new Bag()) {\n  console.log(one);\n}\n',
      });

      expect(claims(analyze(root).report)).toEqual(["DS1003 Bag.spare certain"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads every member of the target type it hands an outside value over as",
    () => {
      const root = workspace({
        "target/lib.ts":
          "export interface Scope {\n  onconnect: (() => void) | null;\n  spare: number;\n}\n",
        "consumer/main.ts":
          'import type { Scope } from "../target/lib.js";\n\n(globalThis as unknown as Scope).onconnect = () => {\n  console.log("connected");\n};\n',
      });

      expect(claims(analyze(root).report)).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "reads the member of a target ambient module its program holds and it imports by the module's name",
    () => {
      const root = workspace({
        "target/lib.ts": "export const version = 1;\n",
        "target/env.d.ts":
          'declare module "virtual:settings" {\n  export const read: number;\n  export const unread: number;\n}\n',
        "consumer/main.ts":
          '/// <reference path="../target/env.d.ts" />\nimport { version } from "../target/lib.js";\nimport { read } from "virtual:settings";\n\nconsole.log(version, read);\n',
      });

      expect(claims(analyze(root).report)).toEqual(["DS1001 'virtual:settings'.unread certain"]);
    },
    LOAD_TIMEOUT,
  );
});
