import { rmSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { readRunOf } from "../../__test-helpers__/host.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";
import { treeFindings } from "../../__test-helpers__/tree-findings.ts";

const TSCONFIG = JSON.stringify({
  compilerOptions: {
    strict: true,
    target: "ESNext",
    module: "preserve",
    moduleResolution: "bundler",
    allowJs: true,
    resolveJsonModule: true,
    jsx: "preserve",
    noEmit: true,
  },
  include: ["**/*"],
});

/** The files of `held` no load of a program reads that loads by `written`, where `id` is a parameter. */
function unloaded(written: string, held: readonly string[]): readonly string[] {
  const found = treeFindings({
    "tsconfig.json": TSCONFIG,
    "src/main.ts": [
      "declare const require: (path: string) => unknown;",
      "export async function load(id: string): Promise<void> {",
      `  console.log(await ${written});`,
      "}",
      "",
    ].join("\n"),
    "main.ts": 'import { load } from "./src/main.ts";\n\nawait load("a");\n',
    ...Object.fromEntries(
      held.map((path) => [`src/${path}`, path.endsWith(".json") ? "{}\n" : "export default 1;\n"]),
    ),
  });
  return held.filter((path) => found.includes(`DS1602 src/${path}`));
}

describe("a load by a path with an open part", () => {
  it.each([
    [
      "import(`./plug-${id}.ts`)",
      ["plug-a.ts", "sub/plug-a.ts", "plugged.ts"],
      ["sub/plug-a.ts", "plugged.ts"],
    ],
    [
      'import("./views/" + id + "/panel.js")',
      ["views/a/panel.ts", "views/a/notes.ts"],
      ["views/a/notes.ts"],
    ],
    ["import(`./views/${id}.jsx`)", ["views/a.tsx", "views/b.ts"], ["views/b.ts"]],
    ["import(`./views/${id}.mjs`)", ["views/a.mts", "views/b.ts"], ["views/b.ts"]],
    ["require(`./pages/${id}/`)", ["pages/a/index.js", "pages/a/other.js"], ["pages/a/other.js"]],
    ["require(`./plug-${id}/re`)", ["plug-a/re.js", "plug-a/reindex.js"], ["plug-a/reindex.js"]],
    ["import(`./plug-a.mjs?label=/item-${id}`)", ["plug-a.mjs", "item-a.mjs"], ["item-a.mjs"]],
    [
      "require(`./plugins/#plug-${id}.cjs`)",
      ["plugins/#plug-a.cjs", "plugins/plug-a.cjs"],
      ["plugins/plug-a.cjs"],
    ],
  ])("reads what fits its written texts: %s", (written, held, left) => {
    expect(unloaded(written, held)).toEqual(left);
  });

  it("is one the analysis cannot resolve where a step up may undo the open part", () => {
    const root = writeProject({
      "tsconfig.json": TSCONFIG,
      "package.json": '{ "name": "@example/tree", "private": true, "main": "main.ts" }\n',
      "main.ts": "declare const id: string;\nawait import(`./views/${id}/../panel.ts`);\n",
      "views/panel.ts": "export default 1;\n",
    });
    try {
      const { report } = readRunOf(root, { document: '{ "target": { "kind": "application" } }' });

      expect(report.notes.map((note) => note.kind)).toEqual(["computed-load"]);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });
});
