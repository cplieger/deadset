import { rmSync } from "node:fs";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "../node-host.ts";
import { readRunOf } from "../../__test-helpers__/host.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";
import { relativePath } from "../paths.ts";
import { resolve } from "../resolve.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";
import { loadRun } from "./load.ts";

/** The bound on one case, which opens the compiler over a written tree. */
const LOAD_TIMEOUT = 60_000;

/** The configurations each program of a run over the written files is read for, by path. */
function readings(
  files: Readonly<Record<string, string>>,
  configured = '{ "target": { "kind": "application" } }',
): readonly (readonly string[])[] {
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
    (opened) =>
      opened.readings.map(({ members }) =>
        members.map(({ plan }) => relativePath(root, plan.configFile) ?? plan.configFile),
      ),
  ).result;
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
