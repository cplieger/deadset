import { rmSync } from "node:fs";
import { afterAll, describe, expect, it } from "vitest";
import { hostFindings } from "../../__test-helpers__/host.ts";
import { writeProject } from "../../__test-helpers__/projects.ts";

const roots: string[] = [];
afterAll(() => {
  for (const root of roots) {
    rmSync(root, { recursive: true, force: true });
  }
});

/** Each finding of an application at `possible`, as its code, subject, line and confidence. */
function findings(files: Readonly<Record<string, string>>): string[] {
  const root = writeProject({
    "package.json": '{ "name": "@example/app", "type": "module", "main": "./src/main.ts" }\n',
    ...files,
  });
  roots.push(root);
  return hostFindings(root, {
    document:
      '{ "target": { "kind": "application" }, "analysis": { "min_confidence": "possible" } }',
  }).map(
    ({ code, symbol, position, confidence }) =>
      `${code} ${symbol.name} ${String(position.line)} ${confidence}`,
  );
}

const MAIN = 'import "./checks.js";\n';

describe("a declaration on the line an @ts-expect-error comment covers", () => {
  it("is reported at possible, and the declaration below it as before", () => {
    expect(
      findings({
        "src/main.ts": MAIN,
        "src/checks.ts":
          '// @ts-expect-error a string is no number\nexport const wrong: number = "a";\nexport const dead = 1;\n',
      }),
    ).toEqual(["DS1001 wrong 2 possible", "DS1001 dead 3 certain"]);
  });

  it("is found past blank lines and line comments, and below the last line of a block comment", () => {
    expect(
      findings({
        "src/main.ts": MAIN,
        "src/checks.ts":
          '// @ts-expect-error a string is no number\n\n// The second line.\nexport const wrong: number = "a";\n/*\n * @ts-expect-error a string is no number */\nexport const other: number = "b";\n',
      }),
    ).toEqual(["DS1001 wrong 4 possible", "DS1001 other 7 possible"]);
  });

  it("keeps its class where it is an import binding", () => {
    expect(
      findings({
        "src/main.ts":
          '// @ts-expect-error the module has no such name\nimport { missing } from "./checks.js";\nimport "./checks.js";\n',
        "src/checks.ts": "console.log(1);\nexport {};\n",
      }),
    ).toEqual(["DS1004 missing 2 certain"]);
  });
});

describe("a store on the line an @ts-expect-error comment covers", () => {
  const CHECK =
    "function get(): number {\n  return 1;\n}\nfunction check(): void {\n  // @ts-expect-error a number is no string\n  const text: string = get();\n  const unread = get();\n}\ncheck();\n";

  it("is not reported in test code", () => {
    expect(
      findings({ "src/main.ts": "console.log(1);\nexport {};\n", "src/checks.test.ts": CHECK }),
    ).toEqual(["DS1404 unread 7 certain"]);
  });

  it("is reported in production code", () => {
    expect(findings({ "src/main.ts": MAIN, "src/checks.ts": CHECK })).toEqual([
      "DS1404 text 6 certain",
      "DS1404 unread 7 certain",
    ]);
  });
});
