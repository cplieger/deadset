import { rmSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { emitterInputOf, findingsOf } from "../__test-helpers__/emitter-input.ts";
import { writeProject } from "../__test-helpers__/projects.ts";
import { resolve } from "./resolve.ts";

/** A source module and the declaration file beside it that types it, as their extensions. */
interface Pair {
  readonly source: ".mjs" | ".js" | ".cjs";
  readonly declaration: ".d.mts" | ".d.ts" | ".d.cts";
}

const PAIRS: readonly Pair[] = [
  { source: ".mjs", declaration: ".d.mts" },
  { source: ".js", declaration: ".d.ts" },
  { source: ".cjs", declaration: ".d.cts" },
];

/** A configuration that checks TypeScript only, as a project typing its JavaScript does. */
const TYPESCRIPT_ONLY = `${JSON.stringify({
  compilerOptions: {
    strict: true,
    target: "ESNext",
    module: "NodeNext",
    moduleResolution: "nodenext",
    noEmit: true,
  },
  include: ["**/*.ts", "**/*.mts", "**/*.cts"],
})}\n`;

/**
 * Each finding of an application tree written from `files`, entered at `entries`, as
 * `<code> <path> <subject name>`, at the lowest minimum confidence.
 */
function findings(
  files: Readonly<Record<string, string>>,
  entries: readonly string[],
): readonly string[] {
  const root = writeProject({
    "tsconfig.json": TYPESCRIPT_ONLY,
    "package.json": JSON.stringify({ name: "@example/sidecars", private: true, type: "module" }),
    ...files,
  });
  try {
    const { config } = resolve({
      repository: {
        text: JSON.stringify({
          target: { kind: "application" },
          analysis: { min_confidence: "possible" },
          ts: { entry_files: entries },
        }),
        label: "deadset.json",
      },
    });
    return findingsOf(emitterInputOf(root, config)).map(
      (finding) => `${finding.code} ${finding.position.path} ${finding.symbol.name}`,
    );
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

/** A module exporting `view`, in the module system its extension names, and `spare` where asked. */
function sourceModule(source: Pair["source"], spare: boolean): string {
  if (source === ".cjs") {
    return `exports.view = function view() {\n  return 1;\n};\n${
      spare ? "exports.spare = function spare() {\n  return 2;\n};\n" : ""
    }`;
  }
  return `export function view() {\n  return 1;\n}\n${
    spare ? "export function spare() {\n  return 2;\n}\n" : ""
  }`;
}

/** The declaration file typing {@link sourceModule}, the same for every module system. */
function declarationOf(spare: boolean): string {
  return `export declare function view(): number;\n${
    spare ? "export declare function spare(): number;\n" : ""
  }`;
}

/** An import of `view` from `specifier`, in TypeScript or JavaScript, in the pair's module system. */
function importer(pair: Pair, specifier: string, typescript: boolean): string {
  if (pair.source !== ".cjs") {
    return `import { view } from "${specifier}";\nconsole.log(view());\n`;
  }
  return typescript
    ? `import views = require("${specifier}");\nconsole.log(views.view());\n`
    : `const { view } = require("${specifier}");\nconsole.log(view());\n`;
}

describe.each(PAIRS)("a $source module typed by a $declaration file beside it", (pair) => {
  const views = `views${pair.source}`;
  const sidecar = `views${pair.declaration}`;
  const specifier = `./${views}`;
  const main = pair.source === ".cjs" ? "main.cts" : "main.ts";

  it("gets no finding when a TypeScript import the compiler resolves to the declaration file uses it", () => {
    const files = {
      [views]: sourceModule(pair.source, false),
      [sidecar]: declarationOf(false),
      [main]: importer(pair, specifier, true),
    };
    expect(findings(files, [main])).toEqual([]);
  });

  it("gets no finding when a JavaScript entry imports it beside a TypeScript test that types it", () => {
    const entry = `view${pair.source}`;
    const testFile = pair.source === ".cjs" ? "views.test.cts" : "views.test.ts";
    const files = {
      [views]: sourceModule(pair.source, false),
      [sidecar]: declarationOf(false),
      [entry]: importer(pair, specifier, false),
      [testFile]: importer(pair, specifier, true),
    };
    expect(findings(files, [entry])).toEqual([]);
  });

  it("gets no finding on an export nothing uses, while the declaration file is judged as the run judges it", () => {
    const files = {
      [views]: sourceModule(pair.source, true),
      [sidecar]: declarationOf(true),
      [main]: importer(pair, specifier, true),
    };
    expect(findings(files, [main]).filter((line) => line.includes(` ${views} `))).toEqual([]);
    const typesOnly = {
      [sidecar]: declarationOf(true),
      [main]: importer(pair, specifier, true),
    };
    expect(findings(files, [main]).filter((line) => line.includes(` ${sidecar} `))).toEqual(
      findings(typesOnly, [main]).filter((line) => line.includes(` ${sidecar} `)),
    );
  });
});

describe("a declaration file that types no source module beside it", () => {
  it("leaves a module beside nothing judged", () => {
    const files = {
      "views.mjs":
        "export function view() {\n  return 1;\n}\nexport function spare() {\n  return 2;\n}\n",
      "main.ts": 'import { view } from "./views.mjs";\nconsole.log(view());\n',
    };
    expect(findings(files, ["main.ts"])).toContain("DS1001 views.mjs spare");
  });

  it("is judged in its own right when nothing is written beside it", () => {
    const files = {
      "types.d.ts":
        "export interface Used {\n  readonly a: number;\n}\nexport interface Spare {}\n",
      "main.ts":
        'import type { Used } from "./types.js";\nconst used: Used = { a: 1 };\nconsole.log(used.a);\n',
    };
    expect(findings(files, ["main.ts"])).toEqual(["DS1201 types.d.ts Spare"]);
  });

  it("leaves a module of another module system beside it judged", () => {
    const files = {
      "views.mjs": "export function view() {\n  return 1;\n}\n",
      "views.d.ts":
        "export interface Used {\n  readonly a: number;\n}\nexport interface Spare {}\n",
      "main.ts":
        'import type { Used } from "./views.js";\nconst used: Used = { a: 1 };\nconsole.log(used.a);\n',
    };
    expect(findings(files, ["main.ts"])).toEqual(
      expect.arrayContaining(["DS1201 views.d.ts Spare", "DS1602 views.mjs views.mjs"]),
    );
  });
});

describe("a declaration file that exports a declaration under another name than it declares", () => {
  it("leaves no finding on the source module's default export behind `export default`", () => {
    const files = {
      "views.mjs": "export default function view() {\n  return 1;\n}\n",
      "views.d.mts": "declare function shown(): number;\nexport default shown;\n",
      "main.ts": 'import view from "./views.mjs";\nconsole.log(view());\n',
    };
    expect(findings(files, ["main.ts"])).toEqual([]);
  });

  it("leaves no finding on the source module's export behind `export { local as name }`", () => {
    const files = {
      "views.mjs": "export function render() {\n  return 1;\n}\n",
      "views.d.mts": "declare function draw(): number;\nexport { draw as render };\n",
      "main.ts": 'import { render } from "./views.mjs";\nconsole.log(render());\n',
    };
    expect(findings(files, ["main.ts"])).toEqual([]);
  });

  it("leaves no finding on the class a CommonJS module assigns behind `export =` of another name", () => {
    const files = {
      "views.cjs": "class Views {\n  show() {\n    return 1;\n  }\n}\nmodule.exports = Views;\n",
      "views.d.cts": "declare class Typed {\n  show(): number;\n}\nexport = Typed;\n",
      "main.cts": 'import Views = require("./views.cjs");\nconsole.log(new Views().show());\n',
    };
    expect(findings(files, ["main.cts"])).toEqual([]);
  });
});
