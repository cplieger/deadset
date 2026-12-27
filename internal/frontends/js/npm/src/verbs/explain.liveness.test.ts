import { rmSync } from "node:fs";
import { describe, expect, it, onTestFinished } from "vitest";
import { nodeHost } from "../../bin/node-host.ts";
import { TSCONFIG, writeProject } from "../../__test-helpers__/projects.ts";
import { run, type Writer } from "../run.ts";

const LOAD_TIMEOUT = 60_000;

class MemoryWriter implements Writer {
  text = "";
  write(text: string): void {
    this.text += text;
  }
}

function explain(
  files: Readonly<Record<string, string>>,
  ...args: readonly string[]
): { code: number; out: string } {
  const root = writeProject(files);
  onTestFinished(() => {
    rmSync(root, { recursive: true, force: true });
  });
  const out = new MemoryWriter();
  const code = run(["explain", ...args], out, new MemoryWriter(), {
    ...nodeHost(),
    workingDirectory: () => root,
  });
  return { code, out: out.text };
}

const APP_TSCONFIG =
  '{ "compilerOptions": { "strict": true, "target": "ESNext", "module": "NodeNext", "moduleResolution": "nodenext", "noEmit": true, "allowImportingTsExtensions": true }, "include": ["src/*.ts"] }\n';

const APPLICATION = {
  "tsconfig.json": APP_TSCONFIG,
  "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
  "deadset.json":
    '{ "target": { "kind": "application" }, "severity": { "DS1001": "allow", "DS1002": "allow", "DS1102": "allow" }, "ts": { "entry_files": ["src/main.ts"] } }\n',
  "src/main.ts":
    'import { far, parity } from "./chain.ts";\n\nexport function start(): number {\n  return far();\n}\n\nfunction scaled(value: number, factor: number): number {\n  return value * 2;\n}\n\nconsole.log(start(), scaled(1, 2), parity(2));\n',
  "src/chain.ts":
    "export function far(): number {\n  return middle();\n}\n\nfunction middle(): number {\n  return shared();\n}\n\nexport function shared(): number {\n  return 1;\n}\n\nexport function onlyTested(): number {\n  return 2;\n}\n\nfunction isEven(n: number): boolean {\n  return n === 0 ? true : isOdd(n - 1);\n}\n\nfunction isOdd(n: number): boolean {\n  return n === 0 ? false : isEven(n - 1);\n}\n\nexport function parity(n: number): boolean {\n  return isEven(n);\n}\n\nfunction untouched(): number {\n  return 3;\n}\n\nexport function deadOne(): number {\n  return deadTwo();\n}\n\nfunction deadTwo(): number {\n  return 4;\n}\n",
  "src/chain.test.ts":
    'import { onlyTested, shared } from "./chain.ts";\n\nconsole.log(onlyTested(), shared());\n',
  "src/orphan.ts": "export const orphaned = 1;\n",
};

const LIBRARY = {
  "tsconfig.json": TSCONFIG,
  "tsconfig.test.json": TSCONFIG,
  "package.json":
    '{ "name": "@example/lib", "private": true, "type": "module", "main": "./lib.ts" }\n',
  "deadset.json":
    '{ "target": { "kind": "library" }, "severity": { "DS1002": "allow" }, "ts": { "entry_files": ["lib.ts"] } }\n',
  "lib.ts":
    "export const version = 1;\n\nfunction deadOne(): number {\n  return deadTwo();\n}\n\nfunction deadTwo(): number {\n  return 2;\n}\n",
};

function withConsumer(files: Readonly<Record<string, string>>): Readonly<Record<string, string>> {
  return {
    "target/tsconfig.json": TSCONFIG,
    "target/package.json":
      '{ "name": "@example/target", "private": true, "type": "module", "main": "./lib.ts" }\n',
    "target/deadset.json": '{ "target": { "kind": "library" } }\n',
    "consumer/tsconfig.json": TSCONFIG,
    "consumer/package.json": '{ "name": "@example/consumer", "private": true, "type": "module" }\n',
    "scope.json": '{ "target": { "path": "target" }, "consumers": [{ "path": "consumer" }] }\n',
    ...files,
  };
}

describe("explain's answer for a declaration no finding names", () => {
  it(
    "follows production references where they reach it, though a test reaches it sooner",
    () => {
      expect(explain(APPLICATION, "--target=.", "--why-live=shared").out).toContain(
        [
          "answer: live",
          "  live under: reference-counting reachability",
          "  reached from: root entry-file src/main.ts:3:17",
          "  reference: src/main.ts:4:10\tread\tsrc/main.ts:3:17 -> src/chain.ts:1:17",
          "  reference: src/chain.ts:2:10\tread\tsrc/chain.ts:1:17 -> src/chain.ts:5:10",
          "  reference: src/chain.ts:6:10\tread\tsrc/chain.ts:5:10 -> src/chain.ts:9:17",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "follows a test file's references where nothing else reaches it",
    () => {
      expect(explain(APPLICATION, "--target=.", "--why-not=onlyTested").out).toContain(
        [
          "answer: dead",
          "  live under: none",
          "  reached from: root test-runner src/chain.test.ts:1:1",
          "  reference: src/chain.test.ts:3:13\tread\tsrc/chain.test.ts:1:1 -> src/chain.ts:13:17\tfrom a test file",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "marks a reference a test-support file makes as a test file's",
    () => {
      const supported = {
        ...APPLICATION,
        "package.json":
          '{ "name": "@example/app", "private": true, "type": "module", "devDependencies": { "vitest": "5.0.0" } }\n',
        "node_modules/vitest/package.json":
          '{ "name": "vitest", "version": "5.0.0", "types": "./index.d.ts" }\n',
        "node_modules/vitest/index.d.ts": "export {};\n",
        "src/helper.ts":
          'import "vitest";\nimport { onlyTested } from "./chain.ts";\n\nexport function help(): number {\n  return onlyTested();\n}\n',
        "src/chain.test.ts": 'import { help } from "./helper.ts";\n\nconsole.log(help());\n',
      };

      expect(explain(supported, "--target=.", "--why-not=onlyTested").out).toContain(
        "  reference: src/helper.ts:5:10\tread\tsrc/helper.ts:4:17 -> src/chain.ts:13:17\tfrom a test file\n",
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "follows a reference a test file no project holds makes",
    () => {
      const outside = {
        ...APPLICATION,
        "scripts/outside.test.ts":
          'import { onlyTested } from "../src/chain.ts";\n\nconsole.log(onlyTested());\n',
        "src/chain.test.ts": "console.log(1);\n",
        "deadset.json":
          '{ "target": { "kind": "application" }, "severity": { "DS1001": "allow", "DS1002": "allow", "DS1102": "allow" }, "analysis": { "configurations": [{ "id": "app", "project": "tsconfig.json" }] }, "ts": { "entry_files": ["src/main.ts"] } }\n',
      };

      expect(explain(outside, "--target=.", "--why-not=onlyTested").out).toContain(
        [
          "answer: dead",
          "  live under: none",
          "  reached from: test file no project holds scripts/outside.test.ts",
          "  reference: scripts/outside.test.ts:1:28\tread\tscripts/outside.test.ts# -> src/chain.ts:13:17\tfrom a test file",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "finds no path to a declaration nothing references, whatever cycle the live code holds",
    () => {
      expect(explain(APPLICATION, "--target=.", "--why-not=untouched").out).toContain(
        [
          "answer: dead",
          "  live under: none",
          "  unreachable: no path of references reaches it from a root, a loaded consumer or a test file no project holds",
          "  references: 0",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "lists every member of its component at the full cascade",
    () => {
      expect(
        explain(APPLICATION, "--target=.", "--why-not=deadTwo", "--cascade=full").out,
      ).toContain(
        [
          "  component: deadset-ts/c-0003, 2 symbols and 6 deletable lines fall with it, listed at cascade full",
          "  component root: src/chain.ts:33:17",
          "  component member: src/chain.ts:33:17",
          "  component member: src/chain.ts:37:10",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "answers a file no finding names as unjudged",
    () => {
      expect(explain(APPLICATION, "--target=.", "--why=ts://@example/app/src/main.ts#").out).toBe(
        [
          "symbol: ts://@example/app/src/main.ts#",
          "declaration: file src/main.ts",
          "position: src/main.ts:1:1",
          "configurations: tsconfig.json",
          "answer: unjudged",
          "  unjudged: neither liveness relation judges a file",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "names a root's every reason once, and no path, however many configurations hold it",
    () => {
      expect(explain(LIBRARY, "--target=.", "--why=version").out).toBe(
        [
          "symbol: ts://@example/lib/lib.ts#version",
          "declaration: variable version",
          "position: lib.ts:1:14",
          "configurations: tsconfig.json tsconfig.test.json",
          "answer: live",
          "  live under: reference-counting reachability",
          "  root: entry-file\tnamed by lib.ts",
          "  root: published-api",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "names the entry reach of a member a value an entry file exports holds",
    () => {
      const got = explain(
        {
          "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
          "deadset.json":
            '{ "target": { "kind": "application" }, "ts": { "entry_files": ["main.ts"] } }\n',
          "main.ts":
            "class Held {\n  run(): void {}\n}\n\nexport const plugins = [{ held: Held }];\n",
        },
        "--target=.",
        "--why=Held.run",
      ).out;

      expect(got).toContain("answer: live\n");
      expect(got).toContain("  root: entry-reach\n");
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts a reference two configurations make once",
    () => {
      expect(explain(LIBRARY, "--target=.", "--why-not=deadTwo").out).toContain(
        "  references: 1\n  reference: lib.ts:4:10\tread\tfrom lib.ts:3:10\n  component:",
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "counts the test reach of a test file two configurations hold once",
    () => {
      const got = explain(
        {
          "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
          "deadset.json":
            '{ "target": { "kind": "application" }, "ts": { "entry_files": ["src/main.ts"], "test_files": ["tests/run.test.ts"] } }\n',
          "tsconfig.json":
            '{ "files": [], "references": [{ "path": "./tsconfig.a.json" }, { "path": "./tsconfig.b.json" }] }\n',
          "tsconfig.a.json":
            '{ "compilerOptions": { "strict": true, "module": "nodenext", "moduleResolution": "nodenext", "noEmit": true, "allowImportingTsExtensions": true, "composite": true }, "include": ["src/**/*.ts", "tests/**/*.ts"] }\n',
          "tsconfig.b.json":
            '{ "compilerOptions": { "strict": true, "module": "nodenext", "moduleResolution": "nodenext", "noEmit": true, "allowImportingTsExtensions": true, "composite": true }, "include": ["src/**/*.ts", "tests/**/*.ts"] }\n',
          "src/main.ts": "console.log(1);\n",
          "tests/support.ts":
            "export class Fx {\n  go(): void {}\n}\nexport function fixture() {\n  return { fx: Fx };\n}\n",
          "tests/run.test.ts":
            'import { fixture } from "./support.ts";\nexport function load() {\n  return fixture();\n}\n',
        },
        "--target=.",
        "--why=Fx.go",
      ).out;

      expect(got).toContain("with 0 production and 1 test references");
    },
    LOAD_TIMEOUT,
  );

  it(
    "takes a root's path over a loaded consumer's of the same length",
    () => {
      const got = explain(
        withConsumer({
          "target/lib.ts":
            'import { helper } from "./helper.ts";\n\nexport const value = helper();\n',
          "target/helper.ts": "export function helper(): number {\n  return 1;\n}\n",
          "consumer/main.ts": 'import { helper } from "../target/helper.js";\n\nhelper();\n',
        }),
        "--target=target",
        "--scope=scope.json",
        "--why-live=helper",
      );

      expect(got.out).toContain(
        "  reached from: root published-api lib.ts:3:14\n  reference: lib.ts:3:22\tread\tlib.ts:3:14 -> helper.ts:1:17\n",
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "starts a loaded consumer's path at its own reference where the target has one root",
    () => {
      const got = explain(
        withConsumer({
          "target/lib.ts": "const local = 1;\n\nvoid local;\n",
          "target/extra.ts":
            "export function entry(): number {\n  return helper();\n}\n\nfunction helper(): number {\n  return 1;\n}\n",
          "consumer/main.ts": 'import { entry } from "../target/extra.js";\n\nentry();\n',
        }),
        "--target=target",
        "--scope=scope.json",
        "--why-live=helper",
      );

      expect(got.out).toContain(
        [
          "  live under: reference-counting reachability",
          "  reached from: consumer @example/consumer",
          "  reference: main.ts:3:1\tread\tconsumer @example/consumer -> extra.ts:1:17",
          "  reference: extra.ts:2:10\tread\textra.ts:1:17 -> extra.ts:5:10",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "starts the path at the exemption that holds its caller live where no root reaches it",
    () => {
      const got = explain(
        {
          "tsconfig.json": APP_TSCONFIG,
          "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
          "deadset.json":
            '{ "target": { "kind": "application" }, "ts": { "entry_files": ["src/main.ts"] } }\n',
          "src/register.ts":
            "export function register<T>(value: T, _context: ClassMethodDecoratorContext): T {\n  return value;\n}\n",
          "src/main.ts":
            'import { register } from "./register.ts";\n\nclass Handlers {\n  @register\n  onStart(): number {\n    return helper();\n  }\n}\n\nfunction helper(): number {\n  return 1;\n}\n\nconsole.log(new Handlers());\n',
        },
        "--target=.",
        "--why-live=helper",
      );

      expect(got.out).toContain(
        [
          "answer: live",
          "  live under: reference-counting reachability",
          "  reached from: exemption decorator src/main.ts:4:3",
          "  reference: src/main.ts:6:12\tread\tsrc/main.ts:5:3 -> src/main.ts:10:10",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "names the configurations that make a reference of the path where they are not every one",
    () => {
      const project = (file: string): string =>
        `{ "compilerOptions": { "strict": true, "module": "NodeNext", "noEmit": true, "allowImportingTsExtensions": true }, "files": ["src/${file}", "src/lib.ts"] }\n`;
      const got = explain(
        {
          "tsconfig.app.json": project("main.ts"),
          "tsconfig.tool.json": project("tool.ts"),
          "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
          "deadset.json":
            '{ "target": { "kind": "application" }, "analysis": { "configurations": [{ "id": "app", "project": "tsconfig.app.json" }, { "id": "tool", "project": "tsconfig.tool.json" }] }, "ts": { "entry_files": ["src/main.ts", "src/tool.ts"] } }\n',
          "src/lib.ts":
            "export function shared(): number {\n  return 1;\n}\n\nexport function toolOnly(): number {\n  return 2;\n}\n",
          "src/main.ts": 'import { shared } from "./lib.ts";\n\nconsole.log(shared());\n',
          "src/tool.ts":
            'import { shared, toolOnly } from "./lib.ts";\n\nconsole.log(shared(), toolOnly());\n',
        },
        "--target=.",
        "--why-live=toolOnly",
      );

      expect(got.out).toContain(
        [
          "  reached from: root entry-file src/tool.ts:1:1",
          "  reference: src/tool.ts:3:23\tread\tsrc/tool.ts:1:1 -> src/lib.ts:5:17\tmade in tool",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );
});

describe("explain's answer for a reported declaration", () => {
  it(
    "names no liveness relation for a finding that carries none",
    () => {
      expect(
        explain(APPLICATION, "--target=.", "--why=ts://@example/app/src/orphan.ts#").out,
      ).toContain(
        [
          "answer: reported",
          "  code: DS1602 file-never-imported",
          "  message: no import reaches file src/orphan.ts and no root names it or a declaration in it",
          "  class: certain",
          "  confidence: certain",
          "  configurations: tsconfig.json",
          "  loaded consumers: none",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );

  it(
    "names each finding about a part of the declaration at its own position",
    () => {
      expect(explain(APPLICATION, "--target=.", "--why-live=scaled").out).toMatch(
        /\n {2}reference: [^\n]+\nalso reported: DS1401 unused-parameter\tsrc\/main\.ts:7:32\tparameter factor\n$/u,
      );
    },
    LOAD_TIMEOUT,
  );
});

/**
 * An application whose `tools` file only a git hook runs: the hook holds the file and its
 * exports, a read by name in it holds what it may be, and the rest only the hold reaches.
 */
const HELD = {
  "tsconfig.json":
    '{ "compilerOptions": { "strict": true, "target": "ESNext", "module": "NodeNext", "moduleResolution": "nodenext", "noEmit": true }, "include": ["src/*.ts", "tools/*.ts"] }\n',
  "package.json": '{ "name": "@example/app", "private": true, "type": "module" }\n',
  "deadset.json":
    '{ "target": { "kind": "application" }, "ts": { "entry_files": ["src/main.ts"] } }\n',
  ".husky/pre-commit": 'node "$PWD/tools/check.ts"\n',
  "src/main.ts": "console.log(1);\n",
  "tools/check.ts": [
    "export function checkTool(): number {",
    "  return helper();",
    "}",
    "",
    "function helper(): number {",
    "  return 1;",
    "}",
    "",
    "interface Line {",
    "  key: string;",
    "}",
    "",
    "interface Last {",
    "  key: string;",
    "}",
    "",
    "function* lines(): Generator<Line, Last> {",
    '  yield { key: "a" };',
    '  return { key: "b" };',
    "}",
    "",
    "export function checkLines(): string {",
    '  let key = "";',
    "  for ({ key } of lines()) {",
    "  }",
    "  return key;",
    "}",
    "",
  ].join("\n"),
};

describe("explain's answer for a declaration a hold keeps out of the findings", () => {
  it(
    "names each hold by what it is, in a fixed order where several hold one declaration",
    () => {
      const held = (named: string): string => {
        const got = explain(HELD, "--target=.", `--why=${named}`);
        const at = got.out.indexOf("answer: ");
        return at < 0 ? got.out : got.out.slice(at);
      };

      expect(held("checkTool"), "an export of the file the hook runs").toBe(
        "answer: held\n  held by: a command string, which may run or read it\n",
      );
      expect(held("Line.key"), "a member a read through two iteration answers may be").toBe(
        "answer: held\n  held by: a read only a name answered, which may be a use of it\n",
      );
      expect(held("helper"), "what only the hook's hold reaches").toBe(
        "answer: held\n  held by: reached through a hold, and dead without the holds\n",
      );
      expect(held("checkLines"), "an export of that file making the read by name").toBe(
        [
          "answer: held",
          "  held by: a command string, which may run or read it",
          "  held by: its read only a name answered, at tools/check.ts:24:10",
          "",
        ].join("\n"),
      );
    },
    LOAD_TIMEOUT,
  );
});
