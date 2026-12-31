import { rmSync } from "node:fs";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "../node-host.ts";
import { TSCONFIG, writeProject } from "../../__test-helpers__/projects.ts";
import { relativePath } from "../paths.ts";
import { resolve } from "../resolve.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";
import { loadRun } from "./load.ts";

/** The bound on one case, which opens the compiler over a written tree. */
const LOAD_TIMEOUT = 60_000;

/** The configurations a run over the written files analyzes, and those it drops, by path. */
function readOf(files: Readonly<Record<string, string>>): {
  readonly analyzed: readonly string[];
  readonly dropped: readonly string[];
} {
  const root = writeProject(files);
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  const host = nodeHost();
  const { config } = resolve({
    repository: { text: '{ "target": { "kind": "application" } }', label: "deadset.json" },
  });
  const below = (path: string): string => relativePath(root, path) ?? path;
  return loadRun(
    openEngine({ collectTiming: false }),
    host,
    scopeForDir(host, root),
    config,
    ({ classified }) => ({
      analyzed: classified.analyzed.map(({ plan }) => below(plan.configFile)),
      dropped: classified.notBuilt.map((one) => below(one.configFile)),
    }),
  ).result;
}

const SOURCES = {
  "src/main.ts": "export const main = 1;\n",
  "test/main.ts": 'import { main } from "../src/main.js";\n\nconsole.log(main);\n',
};

/** A configuration that extends the one beside it, with members of its own. */
const extending = (members: Readonly<Record<string, unknown>>): string =>
  JSON.stringify({ extends: "./tsconfig.json", ...members });

const BOTH = JSON.stringify({ ...(JSON.parse(TSCONFIG) as object), include: ["src", "test"] });

describe("a configuration that repeats another", () => {
  it(
    "is not read where the other is, whatever it writes and wherever",
    () => {
      expect(
        readOf({
          ...SOURCES,
          "tsconfig.json": BOTH,
          "tsconfig.build.json": extending({
            compilerOptions: { noEmit: false, outDir: "dist", rootDir: "src", declaration: true },
            include: ["src"],
          }),
        }),
      ).toEqual({ analyzed: ["tsconfig.json"], dropped: [] });
    },
    LOAD_TIMEOUT,
  );

  it(
    "is read under an option of its own that decides what the compiler finds",
    () => {
      expect(
        readOf({
          ...SOURCES,
          "tsconfig.json": BOTH,
          "tsconfig.build.json": extending({
            compilerOptions: { customConditions: ["build"] },
            include: ["src"],
          }),
        }).analyzed,
      ).toEqual(["tsconfig.build.json", "tsconfig.json"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is the later of two that list the same files",
    () => {
      expect(
        readOf({ ...SOURCES, "tsconfig.json": BOTH, "tsconfig.lint.json": extending({}) }).analyzed,
      ).toHaveLength(1);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is read where the other cannot be built",
    () => {
      expect(
        readOf({
          ...SOURCES,
          "package.json": '{ "name": "app", "devDependencies": { "absent": "1.0.0" } }\n',
          "test/main.ts": 'import { absent } from "absent";\n\nconsole.log(absent);\n',
          "tsconfig.json": BOTH,
          "tsconfig.build.json": extending({ include: ["src"] }),
        }),
      ).toEqual({ analyzed: ["tsconfig.build.json"], dropped: ["tsconfig.json"] });
    },
    LOAD_TIMEOUT,
  );
});
