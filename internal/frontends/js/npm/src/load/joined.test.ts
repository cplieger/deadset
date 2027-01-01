import { rmSync } from "node:fs";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "../node-host.ts";
import { readRunOf } from "../../__test-helpers__/host.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";
import { relativePath } from "../paths.ts";
import { resolve } from "../resolve.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";
import type { Analyzed } from "./classify.ts";
import type { Reading } from "./joined.ts";
import { loadRun } from "./load.ts";

/** The bound on one case, which opens the compiler over a written tree. */
const LOAD_TIMEOUT = 60_000;

/** What `read` answers of each program of a run over the written files, with the tree's root. */
function eachReading<Answer>(
  files: Readonly<Record<string, string>>,
  configured: string,
  read: (reading: Reading<Analyzed>, root: string) => Answer,
): readonly Answer[] {
  const root = writeProject(files);
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  const host = nodeHost();
  const { config } = resolve({ repository: { text: configured, label: "deadset.json" } });
  return loadRun(
    openEngine({ collectTiming: false }),
    host,
    scopeForDir(host, root),
    config,
    (opened) => opened.readings.map((reading) => read(reading, root)),
  ).result;
}

/** The configurations each program of a run over the written files is read for, by path. */
function readings(
  files: Readonly<Record<string, string>>,
  configured = '{ "target": { "kind": "application" } }',
): readonly (readonly string[])[] {
  return eachReading(files, configured, ({ members }, root) =>
    members.map(({ plan }) => relativePath(root, plan.configFile) ?? plan.configFile),
  );
}

/** What a run over the written files finds, and the configurations each of its programs is read for. */
function findings(files: Readonly<Record<string, string>>): {
  readonly configurations: readonly (readonly string[])[];
  readonly names: readonly string[];
} {
  const root = writeProject(files);
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  const { read, report } = readRunOf(root, {
    document: '{ "target": { "kind": "application" } }',
    minConfidence: "possible",
  });
  return {
    configurations: read.configured.map((one) => one.configurations.map(({ id }) => id)),
    names: report.findings.map((one) => one.symbol.name),
  };
}

/** One configuration, with options of its own beside those every one here has. */
const configuration = (
  options: Readonly<Record<string, unknown>> = {},
  include: readonly string[] = ["."],
): string =>
  JSON.stringify({
    compilerOptions: { strict: true, module: "nodenext", target: "es2023", ...options },
    include,
  });

const TREE = {
  "package.json": '{ "name": "@example/target", "private": true, "type": "module" }\n',
  "lib/index.ts":
    "export const used = 1;\nexport const unused = 2;\nexport const byB = 3;\nexport const more = 4;\n",
  "a/main.ts": 'import { used } from "../lib/index.js";\n\nexport const a = used;\n',
  "b/main.ts":
    'import { byB } from "../lib/index.js";\nimport { b } from "./part.js";\n\nexport const main = byB + b;\n',
  "b/part.ts": "export const b = 1;\n",
};

describe("configurations under the same options", () => {
  it(
    "are read as one program, whatever each writes",
    () => {
      expect(
        readings({
          ...TREE,
          "tsconfig.json": configuration({ noImplicitReturns: true }),
          "a/tsconfig.json": configuration({ outDir: "dist" }),
          "b/tsconfig.json": configuration({ noEmit: true }),
        }),
      ).toEqual([["a/tsconfig.json", "b/tsconfig.json"], ["tsconfig.json"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "name one place by the `paths` each writes its own way",
    () => {
      const paths = { "#lib": ["../lib/index.ts"] };
      expect(
        readings({
          ...TREE,
          "c/d/main.ts": 'export { more } from "#lib";\n',
          "tsconfig.json": configuration({
            noImplicitReturns: true,
            paths: { "#lib": ["./lib/index.ts"] },
          }),
          "a/tsconfig.json": configuration({ paths }),
          "b/tsconfig.json": configuration({ paths }),
          "c/d/tsconfig.json": configuration({ paths: { "#lib": ["../../lib/index.ts"] } }),
        }),
      ).toEqual([["a/tsconfig.json", "b/tsconfig.json", "c/d/tsconfig.json"], ["tsconfig.json"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are read apart where `paths` sends what one imports to another place",
    () => {
      const whole = configuration({
        noImplicitReturns: true,
        paths: { "#lib": ["./lib/index.ts"] },
      });
      const shared = { ...TREE, "tsconfig.json": whole };
      const importing = {
        "c/main.ts": 'export { more } from "#lib";\n',
        "c/tsconfig.json": configuration({ paths: { "#lib": ["../lib/index.ts"] } }),
      };
      const elsewhere = configuration({ paths: { "#lib": ["../b/part.ts"] } });

      expect(
        readings({ ...shared, ...importing, "b/tsconfig.json": configuration() }),
        "no file of b imports what c maps",
      ).toContainEqual(["b/tsconfig.json", "c/tsconfig.json"]);
      expect(readings({ ...shared, ...importing, "b/tsconfig.json": elsewhere })).toContainEqual([
        "c/tsconfig.json",
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are read apart where a package import names what each of them writes",
    () => {
      const both = (dir: string): Readonly<Record<string, string>> => ({
        [`${dir}/main.ts`]: 'import { run } from "#impl";\n\nrun();\n',
        [`${dir}/impl.ts`]: "export function run(): void {}\n",
        [`${dir}/tsconfig.json`]: configuration({ rootDir: ".", outDir: "../dist" }),
      });

      expect(
        readings({
          ...TREE,
          "package.json":
            '{ "name": "@example/target", "private": true, "type": "module", "imports": { "#impl": "./dist/impl.js" } }\n',
          "tsconfig.json": configuration({ noImplicitReturns: true }, ["lib", "big"]),
          ...Object.fromEntries(
            ["1", "2", "3", "4"].map((name) => [`big/${name}.ts`, "export {};\n"]),
          ),
          ...both("a"),
          ...both("b"),
        }),
      ).toEqual([["a/tsconfig.json"], ["b/tsconfig.json"], ["tsconfig.json"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are asked with the options each is built with, a workspace's without its output directory",
    () => {
      const manifest = (
        name: string,
        dependencies: Readonly<Record<string, string>> = {},
      ): string =>
        JSON.stringify({
          name,
          version: "1.0.0",
          type: "module",
          exports: "./index.ts",
          dependencies,
        });
      const member = (dir: string): Readonly<Record<string, string>> => ({
        [`${dir}/package.json`]: manifest(`@example/${dir}`, { "@example/shared": "*" }),
        [`${dir}/index.ts`]: 'import { used } from "@example/shared";\n\nconsole.log(used);\n',
        [`${dir}/tsconfig.json`]: configuration({ outDir: "dist" }),
      });
      const built = eachReading(
        {
          "package.json":
            '{ "name": "@example/root", "private": true, "type": "module", "workspaces": ["*"] }\n',
          "tsconfig.json": configuration({ noImplicitReturns: true }),
          "shared/package.json": manifest("@example/shared"),
          "shared/index.ts": "export const used = 1;\n",
          ...member("one"),
          ...member("two"),
        },
        '{ "target": { "kind": "application" } }',
        ({ joined }) => joined?.map(({ options }) => options.outDir),
      );

      expect(built).toContainEqual([undefined, undefined]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "each enter the file they write a manifest's entry from",
    () => {
      const found = findings({
        ...TREE,
        "package.json":
          '{ "name": "@example/target", "private": true, "type": "module", "main": "./dist/start.js" }\n',
        "tsconfig.json": configuration({ noImplicitReturns: true }, ["lib", "b/main.ts"]),
        "a/start.ts": "export const variantA = 1;\n",
        "b/start.ts": "export const variantB = 2;\n",
        "a/tsconfig.json": configuration({ outDir: "../dist" }, ["start.ts"]),
        "b/tsconfig.json": configuration({ outDir: "../dist" }, ["start.ts"]),
      });

      expect(found.configurations).toContainEqual(["a/tsconfig.json", "b/tsconfig.json"]);
      expect(
        found.names.filter((name) => name.includes("start") || name.includes("variant")),
      ).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are each named by the findings in the files they compile, and by no other",
    () => {
      const root = writeProject({
        ...TREE,
        "a/only.ts": "export const alone = 1;\n",
        "tsconfig.json": configuration({ noImplicitReturns: true }),
        "a/tsconfig.json": configuration(),
        "b/tsconfig.json": configuration(),
      });
      onTestFinished(() => {
        rmSync(root, { recursive: true, force: true });
      });
      const { read, report } = readRunOf(root, {
        document: JSON.stringify({
          target: { kind: "application" },
          ts: { entry_files: ["a/main.ts", "b/main.ts"] },
        }),
      });

      expect(read.configured.map((one) => one.configurations.map(({ id }) => id))).toEqual([
        ["a/tsconfig.json", "b/tsconfig.json"],
        ["tsconfig.json"],
      ]);
      expect(
        report.findings.map((one) => `${one.symbol.name}: ${one.configurations.join(" ")}`),
      ).toEqual([
        "a/only.ts: a/tsconfig.json tsconfig.json",
        "alone: a/tsconfig.json tsconfig.json",
        "unused: a/tsconfig.json b/tsconfig.json tsconfig.json",
        "more: a/tsconfig.json b/tsconfig.json tsconfig.json",
      ]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are read apart where one declares something the others would see",
    () => {
      expect(
        readings({
          ...TREE,
          "b/global.d.ts": "declare const TOKEN: string;\n",
          "tsconfig.json": configuration({ noImplicitReturns: true }),
          "a/tsconfig.json": configuration(),
          "b/tsconfig.json": configuration(),
        }),
      ).toEqual([["a/tsconfig.json"], ["b/tsconfig.json"], ["tsconfig.json"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are read apart where one program would hold more than the largest of the run",
    () => {
      expect(
        readings({
          ...TREE,
          "tsconfig.json": configuration({ noImplicitReturns: true }, ["lib"]),
          "a/tsconfig.json": configuration(),
          "b/tsconfig.json": configuration(),
        }),
      ).toEqual([["a/tsconfig.json"], ["b/tsconfig.json"], ["tsconfig.json"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are read apart where the run is told to read them",
    () => {
      expect(
        readings(
          {
            ...TREE,
            "tsconfig.json": configuration({ noImplicitReturns: true }),
            "a/tsconfig.json": configuration(),
            "b/tsconfig.json": configuration(),
          },
          JSON.stringify({
            target: { kind: "application" },
            analysis: {
              configurations: ["tsconfig.json", "a/tsconfig.json", "b/tsconfig.json"].map(
                (project) => ({
                  id: project,
                  project,
                }),
              ),
            },
          }),
        ),
      ).toEqual([["tsconfig.json"], ["a/tsconfig.json"], ["b/tsconfig.json"]]);
    },
    LOAD_TIMEOUT,
  );
});

describe("two type errors on one line", () => {
  it(
    "each keep the function they stand in",
    () => {
      expect(
        findings({
          "package.json": '{ "name": "@example/target", "private": true, "main": "main.ts" }\n',
          "tsconfig.json": configuration(),
          "main.ts": [
            "export {};",
            "function first() {",
            '  const x: number = "bad"; return x; } function second() { const y: number = "bad";',
            "  return y;",
            "}",
            "function third() {}",
            "",
          ].join("\n"),
        }).names,
      ).toEqual(["third"]);
    },
    LOAD_TIMEOUT,
  );
});
