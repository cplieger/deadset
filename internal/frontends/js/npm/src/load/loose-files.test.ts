import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "../node-host.ts";
import { resolve } from "../resolve.ts";
import { scopeForDir } from "../scope.ts";
import { openEngine } from "../session.ts";
import { loadRun } from "./load.ts";

/** The bound on one case, which opens the compiler over a written tree. */
const LOAD_TIMEOUT = 60_000;

const LISTS_SRC = JSON.stringify({ compilerOptions: { outDir: "dist" }, include: ["src"] });

/** The own files, below the tree, of each program the run reads for what its files use alone. */
function unjudged(files: Readonly<Record<string, string>>, analysis: object = {}): string[][] {
  const root = mkdtempSync(join(tmpdir(), "deadset-ts-loose-"));
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  for (const [path, text] of Object.entries(files)) {
    mkdirSync(dirname(join(root, path)), { recursive: true });
    writeFileSync(join(root, path), text);
  }
  const host = nodeHost();
  const document = { target: { kind: "application" }, analysis };
  return loadRun(
    openEngine({ collectTiming: false }),
    host,
    scopeForDir(host, root),
    resolve({ repository: { text: JSON.stringify(document), label: "deadset.json" } }).config,
    ({ classified }) =>
      classified.unjudged.map(({ within }) =>
        within((project) =>
          project
            .ownSourceFiles()
            .map((file) => file.fileName.slice(root.length + 1))
            .sort(),
        ),
      ),
  ).result;
}

describe("the loose files of a derived run", () => {
  it(
    "are read beside the nearest configuration, each group in a program of its own",
    () => {
      expect(
        unjudged({
          "tsconfig.json": LISTS_SRC,
          "src/main.ts": "export const main = 1;\n",
          "scripts/tool.ts": "import { main } from '../src/main.ts';\nmain;\n",
          "web/tsconfig.json": LISTS_SRC,
          "web/src/page.ts": "export const page = 1;\n",
          "web/tool.ts": "export {};\n",
        }),
      ).toEqual([["scripts/tool.ts", "src/main.ts"], ["web/tool.ts"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "take the options of a configuration that holds files, not of one that only references it",
    () => {
      expect(
        unjudged({
          "tsconfig.json": JSON.stringify({
            files: [],
            references: [{ path: "./tsconfig.app.json" }],
          }),
          "tsconfig.app.json": JSON.stringify({
            compilerOptions: { composite: true, paths: { "@/*": ["./src/*"] } },
            include: ["src"],
          }),
          "src/format.ts": "export const format = 1;\n",
          "qa/format.case.ts": "import { format } from '@/format';\nformat;\n",
        }),
      ).toEqual([["qa/format.case.ts", "src/format.ts"]]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "leave out what a build writes, git ignores or a test file rule joins to a configuration",
    () => {
      expect(
        unjudged({
          ".gitignore": "/generated\n",
          "tsconfig.json": LISTS_SRC,
          "src/main.ts": "export const main = 1;\n",
          "dist/copy.ts": "export {};\n",
          "generated/api.ts": "export {};\n",
          "test/main.test.ts": "export {};\n",
          "types/globals.d.ts": "declare const VERSION: string;\n",
        }),
      ).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "are none where the configuration document names the projects",
    () => {
      expect(
        unjudged(
          {
            "tsconfig.json": LISTS_SRC,
            "src/main.ts": "export const main = 1;\n",
            "scripts/tool.ts": "export {};\n",
          },
          { configurations: [{ id: "main", project: "tsconfig.json" }] },
        ),
      ).toEqual([]);
    },
    LOAD_TIMEOUT,
  );
});
