import { describe, expect, it } from "vitest";
import { LOAD_TIMEOUT, partsOf } from "../__test-helpers__/intra-function-parts.ts";
import { TSCONFIG } from "../__test-helpers__/projects.ts";

describe("a part two projects hold", () => {
  it(
    "is one finding where both find it unread",
    () => {
      expect(
        partsOf(
          [
            "function scale(value: number, unused: number): number {",
            "  return value;",
            "}",
            "",
            "console.log(scale(1, 2));",
          ],
          { files: { "tsconfig.other.json": TSCONFIG } },
        ),
      ).toEqual(["DS1401 unused src/main.ts:1"]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is no finding where another project that compiles its file finds no such part",
    () => {
      const project = (types: string): string =>
        `${JSON.stringify({ ...JSON.parse(TSCONFIG), include: ["src/**/*.ts", `${types}/**/*.ts`] })}\n`;
      expect(
        partsOf(
          [
            "declare const value: Value;",
            "",
            "function read() {",
            "  return value;",
            "}",
            "",
            "read();",
          ],
          {
            files: {
              "tsconfig.json": project("number"),
              "tsconfig.other.json": project("void"),
              "number/value.d.ts": "type Value = number;\n",
              "void/value.d.ts": "type Value = void;\n",
            },
          },
        ),
      ).toEqual([]);
    },
    LOAD_TIMEOUT,
  );

  it(
    "is a finding where the only other project does not compile its file",
    () => {
      expect(
        partsOf(
          [
            "function stored(): number {",
            "  let value = 1;",
            "  value = 2;",
            "  return value;",
            "}",
            "",
            "console.log(stored());",
          ],
          {
            files: {
              "tsconfig.json": `${JSON.stringify({ ...JSON.parse(TSCONFIG), include: ["src/**/*.ts"] })}\n`,
              "tsconfig.other.json": `${JSON.stringify({ ...JSON.parse(TSCONFIG), include: ["other/**/*.ts"] })}\n`,
              "other/extra.ts": "export const extra = 1;\n",
            },
          },
        ),
      ).toEqual(["DS1404 value src/main.ts:2"]);
    },
    LOAD_TIMEOUT,
  );
});
