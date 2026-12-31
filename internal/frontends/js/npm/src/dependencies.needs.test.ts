import { describe, expect, it } from "vitest";
import {
  LOAD_TIMEOUT,
  needsOf as projectNeedsOf,
  type Needs,
} from "../__test-helpers__/project-needs.ts";

/** Installed packages, each exporting `pad` and `join` and, as its default, `pad`. */
const INSTALLED = Object.fromEntries(
  ["polyfill", "left-pad", "pathy", "@types/globals"].flatMap((name) => [
    [`node_modules/${name}/package.json`, JSON.stringify({ name, types: "index.d.ts" })],
    [
      `node_modules/${name}/index.d.ts`,
      "export declare function pad(text: string): string;\nexport declare function join(text: string): string;\nexport default pad;\n",
    ],
  ]),
);

/**
 * The needs of the one project `main` (written as `src/main.ts`) and `files` make, beside
 * the installed packages.
 */
function needsOf(main: string, files: Readonly<Record<string, string>> = {}): Needs {
  return projectNeedsOf({ ...INSTALLED, ...files, "src/main.ts": main });
}

const IMPORTS = [
  'import "polyfill";',
  'import { pad } from "left-pad";',
  'import * as path from "pathy";',
  "",
];

describe("what one project's files need", () => {
  it(
    "holds an import binding's package by each declaration using the binding, and a bare import's where it stands",
    () => {
      const main = [
        ...IMPORTS,
        'export function joined(): string { return path.join("a"); }',
        'export function padded(): string { return pad("a"); }',
        "",
      ].join("\n");

      expect(needsOf(main)).toEqual({
        uses: {
          "src/main.ts:1:1": ["polyfill"],
          "src/main.ts:5:17": ["pathy"],
          "src/main.ts:6:17": ["left-pad"],
        },
        at: { "src/main.ts": ["left-pad", "pathy", "polyfill"] },
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds a binding written as a destructuring default by the declaration writing it",
    () => {
      const main = [
        ...IMPORTS,
        "export function defaulted(): unknown {",
        "  let value: unknown;",
        "  ({ value = path } = {} as { value?: unknown });",
        "  return value;",
        "}",
        "",
      ].join("\n");

      expect(needsOf(main).uses).toEqual({
        "src/main.ts:1:1": ["polyfill"],
        "src/main.ts:5:17": ["pathy"],
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds nothing by a name spelled as a binding that the checker resolves to nothing",
    () => {
      const main = [
        ...IMPORTS,
        "declare const loose: any;",
        "export function spelled(): unknown { return loose.pad; }",
        "",
      ].join("\n");

      expect(needsOf(main).uses).toEqual({ "src/main.ts:1:1": ["polyfill"] });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds the package a types reference directive reads by the file",
    () => {
      const main = ['/// <reference types="globals" />', "export const one = 1;", ""].join("\n");

      expect(needsOf(main)).toEqual({
        uses: { "src/main.ts:1:1": ["@types/globals"] },
        at: { "src/main.ts": ["@types/globals"] },
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds both packages a types reference directive may read where no file of the program is of either, and a type package named as such alone",
    () => {
      const main = [
        '/// <reference types="missing" />',
        '/// <reference types="@types/absent" />',
        "export const one = 1;",
        "",
      ].join("\n");

      expect(needsOf(main)).toEqual({
        uses: { "src/main.ts:1:1": ["@types/absent", "@types/missing", "missing"] },
        at: { "src/main.ts": ["@types/absent", "@types/missing", "missing"] },
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds an import-equals or default import binding's package by the declaration using it",
    () => {
      const main = [
        'import padded = require("left-pad");',
        'import joinDefault from "pathy";',
        "",
        'export function viaRequire(): string { return padded.pad("a"); }',
        'export function viaDefault(): string { return joinDefault("a"); }',
        "",
      ].join("\n");

      expect(needsOf(main)).toEqual({
        uses: { "src/main.ts:4:17": ["left-pad"], "src/main.ts:5:17": ["pathy"] },
        at: { "src/main.ts": ["left-pad", "pathy"] },
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds the type package of an import installed under a name of the manifest's own, wherever the link to it leads",
    () => {
      const store = "node_modules/.store/node_modules/@types/real";
      const needs = projectNeedsOf(
        {
          "package.json": JSON.stringify({
            devDependencies: {
              renamed: "npm:real@1.0.0",
              "@types/renamed": "npm:@types/real@1.2.3",
            },
          }),
          "node_modules/renamed/package.json": JSON.stringify({ name: "real", main: "index.js" }),
          "node_modules/renamed/index.js": "module.exports = 1;\n",
          [`${store}/package.json`]: JSON.stringify({ name: "@types/real", types: "index.d.ts" }),
          [`${store}/index.d.ts`]: "declare const one: number;\nexport default one;\n",
          "src/main.ts": 'import one from "renamed";\nexport const two = one;\n',
        },
        { "node_modules/@types/renamed": store },
      );

      expect(needs.at).toEqual({ "src/main.ts": ["@types/real", "@types/renamed", "renamed"] });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds the type package of a global that a package it hands on declares, and of none a type package it names does",
    () => {
      const typed = (name: string, text: string): Readonly<Record<string, string>> => ({
        [`node_modules/${name}/package.json`]: JSON.stringify({ name, types: "index.d.ts" }),
        [`node_modules/${name}/index.d.ts`]: text,
      });
      const needs = projectNeedsOf({
        "tsconfig.json":
          '{ "compilerOptions": { "module": "nodenext", "target": "es2023", "strict": true, "noEmit": true }, "include": ["src"] }\n',
        ...typed("@types/runtime", '/// <reference types="runtime-types" />\n'),
        ...typed(
          "runtime-types",
          '/// <reference types="host" />\ndeclare const Runtime: { serve(): void };\n',
        ),
        ...typed("@types/host", "declare const Host: { stop(): void };\n"),
        "src/main.ts": "Runtime.serve();\n",
        "src/other.ts": "Host.stop();\n",
      });

      expect(needs.at).toEqual({
        "src/main.ts": ["@types/runtime"],
        "src/other.ts": ["@types/host"],
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds no package for a relative import or a global augmentation",
    () => {
      const main = [
        'import { local } from "./local.js";',
        "declare global {",
        "  interface Shown {",
        "    readonly one: 1;",
        "  }",
        "}",
        "export function used(): string { return local; }",
        "",
      ].join("\n");

      expect(needsOf(main, { "src/local.ts": 'export const local = "a";\n' })).toEqual({
        uses: {},
        at: {},
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds a re-export's package by each name it declares, and one declaring none by the file",
    () => {
      const main = [
        'export { pad, join as joined } from "left-pad";',
        'export * as paths from "pathy";',
        'export {} from "polyfill";',
        "",
      ].join("\n");

      expect(needsOf(main)).toEqual({
        uses: {
          "src/main.ts:1:1": ["polyfill"],
          "src/main.ts:1:10": ["left-pad"],
          "src/main.ts:1:23": ["left-pad"],
          "src/main.ts:2:13": ["pathy"],
        },
        at: { "src/main.ts": ["left-pad", "pathy", "polyfill"] },
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds a binding written as a shorthand property by the declaration writing it",
    () => {
      const main = [...IMPORTS, "export function wrapped(): object { return { pad }; }", ""].join(
        "\n",
      );

      expect(needsOf(main).uses).toEqual({
        "src/main.ts:1:1": ["polyfill"],
        "src/main.ts:5:17": ["left-pad"],
      });
    },
    LOAD_TIMEOUT,
  );
});

/** A type package declaring globals, an ambient module, and in a module file one more global. */
const AUTOMATIC = {
  "node_modules/@types/runner/package.json": '{ "name": "@types/runner", "types": "main.d.ts" }',
  "node_modules/@types/runner/main.d.ts": '/// <reference path="more.d.ts" />\n',
  "node_modules/@types/runner/more.d.ts": [
    "declare function suite(name: string): void;",
    "declare namespace Runner { interface Options {} }",
    'declare module "runner:io" { export const io: number; }',
    "",
  ].join("\n"),
  "node_modules/@types/augment/index.d.ts":
    "export {};\ndeclare global { var augmented: number; }\n",
  "node_modules/@types/modular/index.d.ts": "export declare const modular: number;\n",
};

describe("what the type packages a compiler includes automatically declare", () => {
  it(
    "holds a type package by each use of its globals and ambient modules that resolves to nothing",
    () => {
      const main = [
        'import { io } from "runner:io";',
        "export function tested(options: Runner.Options): number {",
        '  suite("a");',
        "  return io + augmented + Number(options);",
        "}",
        "declare const loose: any;",
        "export const named = loose.suite + { suite: 1 }.suite;",
        "",
      ].join("\n");

      expect(needsOf(main, AUTOMATIC)).toEqual({
        uses: { "src/main.ts:2:17": ["@types/augment", "@types/runner"] },
        at: { "src/main.ts": ["@types/augment", "@types/runner"] },
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds none where the configuration lists its types",
    () => {
      const main = 'export function tested(): void { suite("a"); }\n';
      const tsconfig = {
        compilerOptions: { strict: true, module: "NodeNext", noEmit: true, types: [] },
        include: ["src"],
      };

      expect(needsOf(main, { ...AUTOMATIC, "tsconfig.json": JSON.stringify(tsconfig) })).toEqual({
        uses: {},
        at: {},
      });
    },
    LOAD_TIMEOUT,
  );
});

describe("what a require through another name needs", () => {
  it(
    "holds the package a createRequire'd require loads or resolves, a parenthesized require loads, and require.resolve names whatever require is",
    () => {
      const main = [
        "declare function createRequire(url: string): (id: string) => unknown;",
        "declare const require: (id: string) => unknown;",
        "const r = createRequire(import.meta.url) as ((id: string) => unknown) & { resolve(id: string): string };",
        'export const where = r.resolve("left-pad");',
        'export const loaded = r("pathy");',
        'export const wrapped = (require)("polyfill");',
        "export function own(): unknown {",
        "  function require(id: string): string {",
        "    return id;",
        "  }",
        '  return require.resolve("@types/globals");',
        "}",
        "const load = (id: string): string => id;",
        'export const named = load("own-only");',
        "",
      ].join("\n");

      expect(needsOf(main).at).toEqual({
        "src/main.ts": ["@types/globals", "left-pad", "pathy", "polyfill"],
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds the package a require another file creates loads or resolves, and one a createRequire imported under another name loads",
    () => {
      const files = {
        "src/node.d.ts": [
          'declare module "node:module" {',
          "  export function createRequire(url: string): ((id: string) => unknown) & { resolve(id: string): string };",
          "}",
          "",
        ].join("\n"),
        "src/req.ts": [
          'import { createRequire } from "node:module";',
          "export const load = createRequire(import.meta.url);",
          "",
        ].join("\n"),
      };
      const main = [
        'import { createRequire as make } from "node:module";',
        'import { load } from "./req";',
        'export const loaded = load("left-pad");',
        'export const where = load.resolve("pathy");',
        "const r = make(import.meta.url);",
        'export const made = r("polyfill");',
        "",
      ].join("\n");

      expect(needsOf(main, files).at).toEqual({
        "src/main.ts": ["left-pad", "pathy", "polyfill"],
      });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds the package a require loads that a createRequire re-exported under another name from a module the program does not resolve returns",
    () => {
      const files = { "src/re.ts": 'export { createRequire as make } from "node:module";\n' };
      const main = [
        'import { make } from "./re";',
        "const r = make(import.meta.url);",
        'export const loaded = r("left-pad");',
        "",
      ].join("\n");

      expect(needsOf(main, files).at).toEqual({ "src/main.ts": ["left-pad"] });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds the package module.require loads or resolves where nothing declares module",
    () => {
      const main = [
        'export const loaded = module.require("left-pad");',
        'export const where = module.require.resolve("pathy");',
        "",
      ].join("\n");

      expect(needsOf(main).at).toEqual({ "src/main.ts": ["left-pad", "pathy"] });
    },
    LOAD_TIMEOUT,
  );

  it(
    "holds no package a require the target's own createRequire returns loads, imported under another name or written in the file",
    () => {
      const own = [
        "export function createRequire(url: string): (id: string) => unknown {",
        "  return (id) => id + url;",
        "}",
        "",
      ].join("\n");
      const main = [
        'import { createRequire as make } from "./own";',
        "const r = make(import.meta.url);",
        'export const imported = r("left-pad");',
        own.replace("export ", ""),
        "const s = createRequire(import.meta.url);",
        'export const written = s("pathy");',
        "",
      ].join("\n");

      expect(needsOf(main, { "src/own.ts": own }).at).toEqual({});
    },
    LOAD_TIMEOUT,
  );
});

describe("what a script runs outside the program needs", () => {
  it(
    "reads the JavaScript file a script or a workflow step runs, and each file it loads, against the manifest",
    () => {
      const files = {
        "package.json": JSON.stringify({
          name: "app",
          private: true,
          scripts: { build: "node ./scripts/build.mjs --fast", glob: "node scripts/*.js" },
          devDependencies: { bundler: "1", ci: "1", unused: "1" },
        }),
        "scripts/build.mjs": 'import { make } from "./base.cjs";\nmake();\n',
        "scripts/base.cjs": 'module.exports = { make: () => require("bundler") };\n',
        "scripts/ci.js": 'require("ci");\n',
        ".github/workflows/ci.yml": "jobs:\n  a:\n    steps:\n      - run: node scripts/ci.js\n",
      };

      expect(needsOf("export const one = 1;\n", files).at).toEqual({
        "package.json": ["bundler", "ci"],
      });
    },
    LOAD_TIMEOUT,
  );
});
